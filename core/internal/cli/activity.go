package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/schedule"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/exitcode"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

const activityHelp = `rimokon [-t =TV] activity NAME [--plan]
rimokon [-t =TV] activity status
rimokon [-t =TV] activity stop [--keep]
rimokon [-t =TV] activity forget ID

Use a saved scene on one named LG TV and its linked audio output.
Supported lines: on first (wakes the TV), wait-tv, app NAME, input ID,
vol N, mute, unmute, sound-mode NAME, wait SECONDS and off last. Use
tv vol or tv mute to choose the TV instead of its linked speaker. Give
each property once.
Use --plan to see the steps without changing anything.
activity stop puts back settings that still match. Power stays as it is.
Use stop --keep to leave the room as it is. If a step got no reply, check
activity status. Use forget ID to clear that record without changing anything.
`

var (
	errActivityRuns  = errors.New("an activity is using this TV or speaker")
	errActivityWords = exitcode.Wrong("see: rimokon activity --help")
)

func (b *beam) activity(ctx context.Context, r *request) int {
	b.logAs = "-"
	if err := b.runActivity(ctx, r); err != nil {
		say(b.stderr, "activity: "+strings.TrimPrefix(err.Error(), "activity: "))
		return exitcode.Of(err)
	}
	return 0
}

// runActivity resolves both endpoints once. Status and forget must remain
// available without opening a device or accepting any new pairing.
func (b *beam) runActivity(ctx context.Context, r *request) error {
	if r.tv == nil || r.tv.Value("name") == "" || r.tv.Value("host") == "" {
		return exitcode.Wrong("pick one saved TV with -t =NAME")
	}
	if b.wantSp != "" {
		return exitcode.Wrong("use the TV's linked speaker; omit -s")
	}
	args := r.words[1:]
	if len(args) < 1 || len(args) > 2 {
		return errActivityWords
	}
	verb := args[0]
	flag := ""
	if len(args) == 2 {
		flag = args[1]
	}
	var status, stop, forget bool
	switch verb {
	case "status":
		status = len(args) == 1
	case "stop":
		stop = len(args) == 1 || flag == "--keep"
	case "forget":
		forget = flag != ""
	default:
		if len(args) == 1 || flag == "--plan" {
			break
		}
		return errActivityWords
	}
	if (verb == "status" || verb == "stop" || verb == "forget") && !status && !stop && !forget {
		return errActivityWords
	}
	name := r.tv.Value("name")
	store := activityStore(name)
	if forget || status || stop && flag == "--keep" {
		return b.localActivity(ctx, name, store, flag, stop)
	}
	var (
		plan []activityStep
		err  error
	)
	if !stop {
		plan, err = b.selectedActivity(verb)
		if err != nil {
			return err
		}
	}
	if !device.About(r.kind).Activities {
		return exitcode.Wrong("this driver cannot yet read and confirm activity settings")
	}
	if config.OtherAddress(r.kind) != "" {
		return errors.New("use the saved TV address without an override")
	}
	b.exportFor(r)
	var linked *config.Dict
	if config.LinkedSpeaker(r.tv) != "" {
		linked, err = config.ResolveSpeaker(config.LinkedSpeaker(r.tv), r.tv, r.snapshot.Values, false)
	}
	if err != nil {
		return err
	}

	sp, ok := speakerOf(linked)
	if config.LinkedSpeaker(r.tv) != "" && (!ok || sp.Name != config.LinkedSpeaker(r.tv)) {
		return errors.New("select a named linked speaker")
	}
	if ok && !device.AboutSpeaker(sp.Kind).ActivityAudio && (!canMode(sp.Kind, "") || slices.ContainsFunc(plan, func(p activityStep) bool {
		return p.Field == "volume" || p.Field == "mute"
	})) {
		return errors.New("this speaker cannot confirm activity levels and mute")
	}
	if slices.ContainsFunc(plan, func(st activityStep) bool { return st.Field == "mode" }) &&
		(!ok || !canMode(sp.Kind, "") || !canMode(sp.Kind, "any")) {
		return errNoActivityMode
	}
	tv, err := device.Open(tvConfig(name, r.tv))
	if err != nil {
		return err
	}
	if !stop {
		if err := b.reviewActivity(name, sp.Name, plan, flag); err != nil || flag == "--plan" {
			return err
		}
	}
	target := &activityTarget{tv: tv, settings: r.snapshot.Values, name: name, linked: sp.Name}
	outputs := []device.AudioTarget{{Output: "tv", Info: tv.Info()}}
	if ok {
		target.audio, err = device.OpenSpeaker(sp)
		if err != nil {
			return err
		}
		dest := device.AudioTarget{Output: "speaker", Info: target.audio.Info(), Channel: sp.Field("zone")}
		if locate, yes := target.audio.(device.SpeakerAudioOutput); yes {
			dest, target.audio, err = locate.AudioOutput(ctx)
			if err != nil {
				return err
			}
		}
		outputs = append(outputs, dest)
	}
	var keys, tvKeys []string
	for _, output := range outputs {
		ids := output.PolicyLockNames(ctx)
		if len(ids) == 0 {
			return errors.New("cannot identify this physical output")
		}
		if output.Output == "tv" {
			tvKeys = ids
		}
		keys = append(keys, ids...)
	}
	slices.Sort(keys)
	keys = slices.Compact(keys)

	wait, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	release, err := lockActivity(wait, append(slices.Clone(keys), "name/"+name))
	if err != nil {
		return errActivityRuns
	}
	defer release()
	current, err := store.load()
	if err != nil {
		return err
	}
	if stop && current == nil {
		fmt.Fprintln(b.stdout, "no activity on", name)
		return nil
	}
	if stop && !slices.ContainsFunc(current.Steps, activityStep.owned) {
		current.print(b.stdout)
		if current.pending() {
			return errors.New("check what happened on the TV or speaker, then use activity stop --keep")
		}
		return os.Remove(store.path)
	}
	if current != nil && !stop {
		current.print(b.stdout)
		return errors.New("already started or interrupted; check activity status before starting another")
	}
	if !stop && plan[0].Field == "power" && plan[0].Wanted == "on" {
		if err := b.wakeForActivity(ctx, r.tv, tv, plan); err != nil {
			return err
		}
	}
	gen := target.identity(ctx, r.snapshot.Values)
	if gen == "" {
		return errors.New("cannot confirm the original TV or speaker; left both alone")
	}
	if stop && (current.TV != name || !schedule.SameIdentity(current.Generation, gen) ||
		!slices.Equal(current.Outputs, keys) && !schedule.SameMACs(current.Generation, gen)) {
		return errors.New("the TV or linked speaker changed; left both alone")
	}
	if !stop {
		j := activityLog{TV: name, Scene: verb, Generation: gen, Steps: plan, Outputs: keys}
		data, _ := json.Marshal(plan)
		j.Revision = fmt.Sprintf("%x", sha256.Sum256(data))
		current = &j
	}
	work, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	session, err := tv.Connect(work, device.PairNever)
	if err != nil {
		return err
	}
	defer session.Close()
	target.session = session
	if known, ok := session.(interface{ AudioDestination() device.AudioTarget }); ok {
		actual := known.AudioDestination()
		moved := actual.PolicyLockNames(work)
		moved = slices.DeleteFunc(moved, func(key string) bool { return slices.Contains(keys, key) })
		if len(moved) > 0 {
			if !actual.ConfirmedName { // the driver found the same TV at another address
				return errors.New("the TV moved; check it before continuing")
			}
			wait, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			release, err := lockActivity(wait, moved)
			if err != nil {
				return errActivityRuns
			}
			defer release()
			if !stop {
				current.Outputs = append(slices.DeleteFunc(slices.Clone(keys), func(key string) bool { return slices.Contains(tvKeys, key) }), moved...)
				slices.Sort(current.Outputs)
			}
		}
		outputs[0] = actual
	}
	target.outputs = outputs
	ops := target.ops()
	if !stop {
		if err := target.preflight(work, plan); err != nil {
			return err
		}
		if !schedule.SameIdentity(current.Generation, ops.generation()) {
			return errors.New("the device or settings changed during preflight")
		}
		_, tvs := config.TVs(r.snapshot.Values)
		if err := store.reserve(current, func(tv string) bool { return tvs[tv] != nil }); err != nil {
			return err
		}
	}
	if stop {
		// The owner's stop command asks us to put back matching settings.
		err = store.undo(work, current, ops, true)
	} else {
		err = store.apply(work, current, ops)
	}
	current.print(b.stdout)
	if !current.remaining() && (stop || err != nil) {
		return errors.Join(err, os.Remove(store.path))
	}
	return err
}

// wakeForActivity turns the TV on as the plain scene would, and waits for it as its wait-tv says. The
// record leaves that out: stopping leaves the power as it is.
func (b *beam) wakeForActivity(ctx context.Context, saved *config.Dict, tv device.Driver, plan []activityStep) error {
	name := saved.Value("name")
	c := &command{beam: b, drv: tv, tv: name, kind: saved.Value("kind")}
	code, asked := c.byRelay(ctx, saved)
	if !asked {
		code = c.on(ctx)
	}
	if code != 0 {
		return errors.New("the TV didn't turn on; nothing else ran")
	}
	var wait []string
	if len(plan) > 1 && plan[1].Field == "wait-tv" {
		wait = []string{plan[1].Wanted}
	}
	if b.waitTV(ctx, name, wait) != 0 {
		return errors.New("the TV didn't answer; nothing else ran")
	}
	return nil
}

// localActivity works even when a speaker was unlinked, the TV is asleep,
// or the device won't answer after a command with an uncertain result.
func (b *beam) localActivity(ctx context.Context, name string, store journalFile, id string, keep bool) error {
	if id != "" {
		wait, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		release, err := lockActivity(wait, []string{"name/" + name})
		if err != nil {
			return errActivityRuns
		}
		defer release()
		j, err := store.load()
		if err != nil {
			return err
		}
		if j == nil && keep {
			fmt.Fprintln(b.stdout, "no activity on", name)
			return nil
		}
		if j == nil || (!keep && j.ID != id) {
			return errors.New("check the exact ID with activity status")
		}
		if err := os.Remove(store.path); err != nil {
			return err
		}
		if keep {
			fmt.Fprintln(b.stdout, "kept the room as it is")
		} else {
			fmt.Fprintln(b.stdout, "forgot the record; no device was changed")
		}
		return nil
	}
	j, err := store.load()
	if err != nil {
		return err
	}
	if j == nil {
		fmt.Fprintln(b.stdout, "no activity on", name)
		return nil
	}
	j.print(b.stdout)
	return nil
}

func (b *beam) reviewActivity(name, speaker string, plan []activityStep, flag string) error {
	if speaker == "" {
		used := map[string]bool{}
		for _, step := range plan {
			field := strings.TrimPrefix(step.Field, "tv.")
			if used[field] && field != "wait" {
				return fmt.Errorf("the TV is the only output; set %s once", field)
			}
			used[field] = true
		}
	}
	if !slices.ContainsFunc(plan, func(st activityStep) bool {
		return !(st.Field == "power" && st.Wanted == "on") && st.Field != "wait" && st.Field != "wait-tv"
	}) {
		return errors.New("a lone wake cannot be undone; use on directly")
	}
	if flag == "--plan" {
		fmt.Fprintf(b.stdout, "plan for %s", name)
		if speaker != "" {
			fmt.Fprintf(b.stdout, " with %s", speaker)
		}
		fmt.Fprintln(b.stdout)
		for _, st := range plan {
			fmt.Fprintf(b.stdout, "  line %d  %s %s\n", st.Line, st.Field, textfmt.Printable(st.Wanted))
		}
		fmt.Fprintln(b.stdout, "Use activity stop to put back settings that still match. Power stays as it is.")
	}

	return nil
}

func (j activityLog) print(out io.Writer) {
	fmt.Fprintf(out, "%s on %s (ID %s)\n", j.Scene, j.TV, j.ID)
	for _, step := range j.Steps {
		fmt.Fprintf(out, "  line %d  %s %s -> %s: %s\n", step.Line, step.Field, textfmt.Printable(step.Before), textfmt.Printable(step.Wanted), step.Outcome)
	}
	if j.pending() {
		fmt.Fprintln(out, "A step got no clear answer. Check the TV and speaker. Rimokon leaves that step alone.")
		fmt.Fprintf(out, "To leave everything as it is and clear the record: %s -t =%s activity forget %s\n", naming.Command(), j.TV, j.ID)
	}
	if slices.ContainsFunc(j.Steps, activityStep.owned) {
		fmt.Fprintln(out, "Put back what still matches: "+naming.Command()+" -t ="+j.TV+" activity stop")
	}
}

// writeSettings writes what d's settings say but for what Rimokon learns by itself: its address and a
// TV's MAC address, which its schedule.Target has, and the port its adb was found at again.
func writeSettings(w io.Writer, kind string, d *config.Dict) {
	fields := d.Keys()
	slices.Sort(fields)
	for _, key := range fields {
		if key == "host" || kind == "tv" && (key == "mac" || key == "adbport") {
			continue
		}
		fmt.Fprintf(w, "%q=%q\n", key, d.Value(key))
	}
}

// outputGeneration is the schedule.Identity of the TV and its linked speaker, which is speakerID by its
// own word.
func outputGeneration(name string, settings *config.Dict, speakerID string) string {
	_, tvs := config.TVs(settings)
	tv := tvs[name]
	if tv == nil {
		return ""
	}
	_, sp := config.Speakers(settings)
	h := sha256.New()
	linked := config.LinkedSpeaker(tv)
	for index, d := range []*config.Dict{tv, sp[linked]} {
		fmt.Fprintf(h, "output:%d\n", index)
		if d != nil {
			writeSettings(h, []string{"tv", "speaker"}[index], d)
		}
	}
	fmt.Fprintf(h, "%q\n", speakerID)
	// A replacement at the same address can get a fresh pairing. Only
	// its digest enters this fingerprint, never a credential in the record.
	kind := tv.Value("kind")
	file := pair.Path(kind, name, device.About(kind).Key)
	key, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return ""
	}
	h.Write(key)
	return schedule.Identity{Settings: fmt.Sprintf("%x", h.Sum(nil)),
		Devices: []schedule.Target{targetOf(tv, schedule.Selection{Type: "tv", Name: name})}}.String()
}
