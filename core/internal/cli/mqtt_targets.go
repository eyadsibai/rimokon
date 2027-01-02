package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/caster"
	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/mqtt"
	"github.com/eyadsibai/rimokon/core/internal/schedule"
	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/follow"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
	"github.com/eyadsibai/rimokon/core/internal/shared/shows"
)

// A broker payload is never parsed as a CLI command. Compile exact names
// and approved actions locally. Use the same bound scene plan as schedules.
type mqttTarget struct {
	entry      mqtt.Export
	selection  schedule.Selection
	fields     []mqtt.Field
	plan       schedule.Plan
	allowed    map[string]bool
	generation string
	looked     caster.Playback // the last look's
	playback   caster.Playback // the one shown, which the buttons are for
}

func mqttTargets(p mqtt.Profile) ([]mqtt.Target, error) {
	owners := map[string]bool{}
	for _, e := range p.Export {
		owners[e.Kind+"/"+e.Name] = true
	}
	targets := make([]mqtt.Target, 0, len(p.Export))
	for _, e := range p.Export {
		d := &mqttTarget{entry: e, selection: schedule.Selection{Type: e.Kind, Name: e.Name}, allowed: owners}
		if e.Kind == "scene" {
			d.selection = schedule.Selection{Type: "tv", Name: e.TV}
		}
		s, err := config.Settings()
		if err != nil {
			return nil, err
		}
		rec := scheduleDevice(s, d.selection)
		if rec == nil || !owners[d.selection.Type+"/"+d.selection.Name] {
			return nil, fmt.Errorf("%s %q: use the exact name in config.toml, and export a scene's TV too", e.Kind, e.Name)
		}
		d.fields, err = d.capabilities(s, rec)
		if err != nil {
			return nil, fmt.Errorf("%s %q: %w", e.Kind, e.Name, err)
		}
		d.generation = d.Revision()
		if d.generation == "" {
			return nil, mqtt.ErrReview
		}
		var uses []string
		if e.Kind == "scene" {
			for _, a := range d.plan.Actions {
				uses = append(uses, a.Target.Type+"/"+a.Target.Name)
			}
		}
		targets = append(targets, mqtt.Target{Export: e, Device: d, Fields: d.fields, Uses: uses})
	}
	return targets, nil
}

// Keep only a reviewed name and its resolved ID in this in-memory plan.
// A broker can press the scene, never supply a title, app parameter or link.
func (d *mqttTarget) compile(s *config.Dict) (schedule.Plan, error) {
	bind := func(s *config.Dict, to schedule.Selection, w []string) (schedule.Action, error) {
		if !d.allowed[to.Type+"/"+to.Name] {
			return schedule.Action{}, errors.New("the scene uses a device outside the export list")
		}
		if to.Type == "tv" && len(w) == 2 && w[0] == "show" {
			title, ok := config.Show(s, w[1])
			if !ok {
				return schedule.Action{}, errors.New("choose an exact saved show name")
			}
			a, err := bindScheduleAction(s, to, []string{"app", title.Service})
			if err != nil {
				return schedule.Action{}, errors.New("the TV has no known app for the saved show")
			}
			a.Command, a.App, a.Text = "show", title.Service, title.ID
			return a, nil
		}
		a, err := bindScheduleAction(s, to, w)
		if err == nil {
			switch a.Command {
			case "on", "off", "wait-tv", "vol", "mute", "unmute", "play", "pause", "stop", "app":
				return a, nil
			}
		}
		return schedule.Action{}, errors.New("use only power, wait-tv, absolute volume, mute, media, app or show in a shared scene")
	}
	plan, err := compileActions(s, d.selection, []string{"scene", d.entry.Name}, bind)
	if err != nil {
		return schedule.Plan{}, err
	}
	if plan.Scene != d.entry.Name || len(plan.Actions) == 0 {
		return schedule.Plan{}, errors.New("choose a named scene with supported actions")
	}
	return plan, nil
}

func (d *mqttTarget) capabilities(s, rec *config.Dict) ([]mqtt.Field, error) {
	kind := rec.Value("kind")
	if rec.Value("host") == "" || d.selection.Type == "tv" && (device.About(kind).NoNetwork || !device.Has(kind)) {
		return nil, errors.New("MQTT needs a saved, directly addressed device")
	}
	if d.entry.Kind == "scene" {
		plan, err := d.compile(s)
		if err != nil {
			return nil, err
		}
		d.plan = plan
		return []mqtt.Field{{Key: "activate", Component: "scene", Writable: true}}, nil
	}
	fields := []mqtt.Field{}
	add := func(k, c string) { fields = append(fields, mqtt.Field{Key: k, Component: c, Writable: c != "sensor"}) }
	audio := func(absolute bool) {
		if absolute {
			fields = append(fields, mqtt.Field{Key: "volume", Component: "number", Writable: true, Max: 100})
		}
		add("mute", "switch")
	}
	switch d.entry.Kind {
	case "speaker":
		cfg, ok := speakerOf(rec)
		if !ok || !device.HasSpeaker(cfg.Kind) {
			return nil, mqtt.ErrReview
		}
		sp, err := device.OpenSpeaker(cfg)
		if err != nil {
			return nil, mqtt.ErrReview
		}
		if device.AboutSpeaker(cfg.Kind).NativeDB {
			// A receiver's half steps are not a percentage slider.
			audio(false)
			add("level_db", "sensor")
		} else {
			audio(true)
			add("playback", "sensor")
		}
		if _, ok := sp.(device.SonosCommander); ok {
			add("play", "button")
			add("pause", "button")
		}
	case "tv":
		facts := device.About(kind)
		if facts.Identity != "" {
			// It's saved when the TV is next used, and would look like a new pairing then
			if _, err := os.Stat(pair.Path(kind, d.entry.Name, facts.Identity)); err != nil {
				return nil, errors.New("pair this TV first (rimokon pair), or use it once if it's paired")
			}
		}
		drv, err := device.Open(tvConfig(d.entry.Name, rec))
		if err != nil {
			return nil, mqtt.ErrReview
		}
		if _, ok := drv.(device.InventoryReader); !ok {
			return nil, errors.New("this TV has no quiet status read")
		}
		if facts.Casts() {
			add("cast", "sensor")
			add("seconds", "sensor")
			add("length", "sensor")
			for _, key := range []string{"pause_cast", "resume_cast", "stop_cast"} {
				add(key, "button")
			}
		}
		if facts.Remote {
			add("power", "switch")
			// One that never says its level doesn't say whether it's muted either: a switch would only guess.
			if config.LinkedSpeaker(rec) == "" && !facts.NoLevel {
				audio(true)
			}
		}
		if facts.SaysApp {
			if len(d.entry.Apps) > 0 {
				for _, app := range d.entry.Apps {
					if _, err := bindScheduleAction(s, d.selection, []string{"app", app}); err != nil {
						return nil, errors.New("check the configured MQTT apps for this TV")
					}
				}
				fields = append(fields, mqtt.Field{Key: "app", Component: "select", Writable: true, Options: slices.Clone(d.entry.Apps)})
			} else {
				add("app", "sensor")
			}
		} else if len(d.entry.Apps) > 0 {
			return nil, errors.New("this TV cannot report its active app")
		}
		add("playback", "sensor")
	default:
		return nil, mqtt.ErrReview
	}
	return fields, nil
}

// Reopen on a stable revision only. Recheck every linked endpoint and
// every nested scene, including pairing material, before accepting a write.
func (d *mqttTarget) Revision() string {
	s, err := config.Settings()
	if err != nil {
		return ""
	}
	return d.digest(s)
}
func (d *mqttTarget) digest(s *config.Dict) string {
	h := sha256.New()
	records := []schedule.Selection{d.selection}
	if d.entry.Kind == "scene" {
		plan, err := d.compile(s)
		if err != nil {
			return ""
		}
		// Which devices it's for is in the records
		plan.Actions = slices.Clone(plan.Actions)
		for i := range plan.Actions {
			target := &plan.Actions[i].Target
			target.Revision, target.MACRevision = "", ""
		}
		data, err := json.Marshal(plan)
		if err != nil {
			return ""
		}
		h.Write(data)
		for _, a := range plan.Actions {
			records = append(records, schedule.Selection{Type: a.Target.Type, Name: a.Target.Name})
		}
	}
	var devices []schedule.Target
	seen := map[schedule.Selection]bool{}
	for i := 0; i < len(records); i++ {
		sel := records[i]
		if seen[sel] {
			continue
		}
		seen[sel] = true
		rec := scheduleDevice(s, sel)
		if rec == nil || rec.Value("host") == "" || rec.Value("name") != sel.Name {
			return ""
		}
		fmt.Fprintln(h, sel.Type)
		writeSettings(h, sel.Type, rec)
		devices = append(devices, targetOf(rec, sel))
		if sel.Type != "tv" {
			continue
		}
		kind := rec.Value("kind")
		if config.OtherAddress(kind) != "" || device.About(kind).NoNetwork {
			return ""
		}
		if linked := config.LinkedSpeaker(rec); linked != "" {
			records = append(records, schedule.Selection{Type: "speaker", Name: linked})
		}
		about := device.About(kind)
		for _, file := range []string{about.Key, about.Identity} {
			if file == "" {
				continue
			}
			data, err := os.ReadFile(pair.Path(kind, sel.Name, file))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return ""
			}
			fmt.Fprintf(h, "%x", sha256.Sum256(data))
		}
	}
	return schedule.Identity{Settings: fmt.Sprintf("%x", h.Sum(nil)), Devices: devices}.String()
}

func (d *mqttTarget) selected() (*config.Dict, *config.Dict, error) {
	s, err := config.Settings()
	if err != nil || !schedule.SameIdentity(d.generation, d.digest(s)) {
		return nil, nil, mqtt.ErrReview
	}
	return s, scheduleDevice(s, d.selection), nil
}

// mqttCanWake describes a possible local wake, not proof of sleep.
// A TV that only accepts a key over a live session cannot use it here.
func mqttCanWake(rec *config.Dict) bool {
	mac, err := net.ParseMAC(rec.Value("mac"))
	return err == nil && len(mac) == 6 && mac[0]&1 == 0 && !slices.Equal(mac, make([]byte, 6)) &&
		device.About(rec.Value("kind")).WakeOnLAN && !remoteTV(rec)
}

func (d *mqttTarget) Observe(ctx context.Context) map[string]string {
	_, rec, err := d.selected()
	if err != nil || d.entry.Kind == "scene" {
		return nil
	}
	row := newInventoryRow(d.entry.Kind, rec)
	values := map[string]string{}
	if d.entry.Kind == "tv" {
		// A sleeping DLNA endpoint can use the whole status deadline.
		// Leave the rest of the sample for the already paired TV's audio.
		quiet, cancel := context.WithTimeout(ctx, 1600*time.Millisecond)
		row.askTV(quiet, rec)
		cancel()
		// A sleeping TV may close every port. Home Assistant won't
		// send ON to an unavailable switch. Keep only power usable,
		// and only when the saved address permits a local wake.
		if !row.Reachable && ctx.Err() == nil && mqttCanWake(rec) {
			values["power"] = "OFF"
		}
		if row.On != nil && *row.On && row.Speaker == "" && (row.Volume == nil || row.Muted == nil) && device.About(row.Kind).Remote {
			d.readPairedLevel(ctx, rec, &row)
		}
	} else {
		if receiver := row.askSpeaker(ctx, rec); receiver != nil && receiver.Volume != nil {
			values["level_db"] = receiver.Volume.String()
		}
	}
	if d.entry.Kind == "tv" && device.About(row.Kind).Casts() {
		d.looked = caster.Playback{}
		if p, ok := caster.WatchCast(ctx, d.entry.Name, rec.Value("host")); ok {
			d.looked = p
			values["cast"] = p.State
			if p.Position >= 0 {
				values["seconds"] = strconv.Itoa(p.Position)
			}
			if p.Duration > 0 {
				values["length"] = strconv.Itoa(p.Duration)
			}
		}
	}
	flag := func(k string, v *bool) {
		if v == nil {
			return
		}
		values[k] = "OFF"
		if *v {
			values[k] = "ON"
		}
	}
	flag("power", row.On)
	if row.Speaker == "" {
		flag("mute", row.Muted)
		if row.Volume != nil {
			values["volume"] = strconv.Itoa(*row.Volume)
		}
	}
	if row.Playback != nil {
		switch strings.ToLower(*row.Playback) {
		case "playing", "paused", "paused_playback", "stopped", "no_media_present", "transitioning", "buffering":
			values["playback"] = inventoryPlayback(*row.Playback)
		}
	}
	if row.App != nil {
		if len(d.entry.Apps) == 0 {
			values["app"] = *row.App
		} else {
			// "None" resets the HA selector to unknown. The user can
			// still launch an approved app while watching another input.
			values["app"] = "None"
			for _, id := range d.entry.Apps {
				known := apps.Find(id)
				if strings.EqualFold(*row.App, id) || known != nil && slices.Contains(known.IDs(row.Kind), *row.App) {
					values["app"] = id
					break
				}
			}
		}
	}
	return values
}

// Shown is mqtt.Shower's.
func (d *mqttTarget) Shown(values map[string]string) {
	d.playback = caster.Playback{}
	if values["cast"] != "" {
		d.playback = d.looked
	}
}

// Never attempt a connection merely because a TV might be present.
// Reuse quiet inventory for power and app. Only an awake paired set may
// receive the extra level query when its passive inventory was incomplete.
func (d *mqttTarget) readPairedLevel(ctx context.Context, rec *config.Dict, r *inventoryRow) {
	paired, known := device.Paired(r.Kind, r.ID)
	if !known || !paired || ctx.Err() != nil {
		return
	}
	drv, err := device.Open(tvConfig(r.ID, rec))
	if err != nil {
		return
	}
	sess, err := drv.Connect(ctx, device.PairNever)
	if err != nil {
		return
	}
	defer sess.Close()
	level, err := sess.Volume(ctx)
	if err == nil && level.Known {
		r.Volume = &level.Level
	}
	if reader, ok := sess.(interface {
		ObservedMute(context.Context) (bool, error)
	}); ok && r.Muted == nil {
		if muted, e := reader.ObservedMute(ctx); e == nil {
			r.Muted = &muted
		}
	}
}

func (d *mqttTarget) Set(ctx context.Context, key, v string) error {
	idx := slices.IndexFunc(d.fields, func(f mqtt.Field) bool { return f.Key == key && f.Writable && f.Accepts(v) })
	if idx < 0 || ctx.Err() != nil {
		return mqtt.ErrRefused
	}
	settings, rec, err := d.selected()
	if err != nil {
		return err
	}
	var plan schedule.Plan
	switch key {
	case "pause_cast", "resume_cast", "stop_cast":
		p := d.playback
		d.playback = caster.Playback{}
		return p.Control(ctx, strings.TrimSuffix(key, "_cast"))
	case "activate":
		return d.runScene(ctx, settings)
	case "play", "pause":
		conf, _ := speakerOf(rec)
		conf, err := follow.Speaker(ctx, conf, true) // another speaker may have its address now
		if err != nil {
			return mqtt.ErrRefused
		}
		sp, err := device.OpenSpeaker(conf)
		if err != nil {
			return mqtt.ErrRefused
		}
		controller, ok := sp.(device.SonosCommander)
		if !ok {
			return mqtt.ErrRefused
		}
		_, err = controller.TransportCommand(ctx, key)
		return err
	default:
		words := []string{}
		switch key {
		case "volume":
			words = []string{"vol", v}
		case "mute":
			words = []string{"unmute"}
			if v == "ON" {
				words = []string{"mute"}
			}
		case "power":
			words = []string{strings.ToLower(v)}
		case "app":
			words = []string{"app", v}
		default:
			return mqtt.ErrRefused
		}
		plan, err = compileSchedule(settings, d.selection, words)
		if err != nil || len(plan.Actions) != 1 {
			return mqtt.ErrRefused
		}
	}
	// Other devices are read meanwhile, so the environment stays as it is
	return runSchedulePlanWithClock(ctx, plan, time.Now, runBoundAction)
}

// selected compared the whole expanded plan, including every
// saved title, with what was reviewed. A wait can be long enough
// for a file or a device to change before the next action.
func (d *mqttTarget) runScene(ctx context.Context, settings *config.Dict) error {
	step := func(ctx context.Context, tv *config.Dict, a schedule.Action) error {
		if !schedule.SameIdentity(d.generation, d.Revision()) {
			return mqtt.ErrReview
		}
		if a.Command == "show" {
			return mqttShow(ctx, tv, shows.Title{Service: a.App, ID: a.Text})
		}
		return runBoundAction(ctx, tv, a)
	}
	return applyReviewed(ctx, settings, d.plan, time.Now().Add(2*time.Minute), time.Now, step)
}

// Use only the saved service's own driver and a previously paired TV.
// On an app-only route, use the same exact app IDs as a reviewed app step.
func mqttShow(ctx context.Context, rec *config.Dict, title shows.Title) error {
	drv, err := boundTV(tvConfig(rec.Value("name"), rec))
	if err != nil {
		return err
	}
	kind := drv.Info().Kind
	direct := whyOnlyApp(title, kind) == ""
	if direct {
		if opener, ok := drv.(device.PreparedShowOpener); ok {
			return opener.OpenShowPrepared(ctx, title, func(ctx context.Context, _ device.Session, _ device.App, launch func(context.Context) error) error {
				return launch(ctx)
			})
		}
	}
	s, err := drv.Connect(ctx, device.PairNever)
	if err != nil {
		return err
	}
	defer s.Close()
	if !direct {
		return scheduledApp(ctx, s, kind, title.Service)
	}
	if opener, ok := s.(device.ShowOpener); ok {
		return opener.OpenShow(ctx, title)
	}
	return mqtt.ErrRefused
}
