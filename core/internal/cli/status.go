package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/mpris"
	"github.com/eyadsibai/rimokon/core/internal/py"
	"github.com/eyadsibai/rimokon/core/internal/remotecontrol"
	"github.com/eyadsibai/rimokon/core/internal/schedule"
	"github.com/eyadsibai/rimokon/core/internal/screen"
	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/demomode"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/ownfile"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

// statusJSON is beam status --json, for the bar, the Mac app and the web remote: the TV,
// the speaker, the wireless screen, the sleep timers, what this computer casts, and what's
// set up. All of them are asked at once; an unreachable TV or speaker is reported, not fatal.
func (c *command) statusJSON(ctx context.Context, tv *config.Dict, withTarget, withControls bool) int {
	var (
		wg            sync.WaitGroup
		reachable     bool
		tvStatus      device.Status
		notPaired     bool
		onScreen, slp any
		cast          *py.Object
	)
	snames, sall := config.Speakers(c.settings)
	speakerOnly := tv == nil && len(snames) > 0
	said, canPlayPause, speakerDevice := c.askSpeaker(ctx)
	wg.Add(2)
	onScreen = py.NewObject()
	// LGTV_HOST can explicitly select an unconfigured TV. Keep honoring it.
	if !speakerOnly || config.OtherAddress(config.DefaultKind) != "" {
		wg.Add(2)
		go func() {
			defer wg.Done()
			var lines strings.Builder
			asked := time.Now()
			var err error
			tvStatus, err = c.tvStatusResult(ctx, &lines, io.Discard)
			if ctx.Err() == nil && c.isPlainTV() {
				look := mpris.Look{Config: config.ConfigFile(), Started: asked, Text: lines.String()}
				if err != nil {
					look.Code = 1
				}
				mpris.Tell(look)
			}
			reachable, notPaired = err == nil, tvStatus.NotPaired || errors.Is(err, device.ErrNotPaired)
		}()
		go func() {
			defer wg.Done()
			onScreen = c.screenStatus(ctx)
		}()
	}
	go func() {
		defer wg.Done()
		slp = c.sleeping(ctx)
	}()
	go func() {
		defer wg.Done()
		if !withControls { // the windows and the phone page, which ask for the remote's controls, follow the caster by themselves
			cast = castNow(ctx)
		}
	}()
	wg.Wait()
	answers := answersOf(tvStatus)
	power, app := oneLine(answers.power), oneLine(answers.app)
	appName, appBuiltin := c.screenName(app)
	sleepOf := func(name, key string) any {
		if o := py.AsObject(py.AsObject(slp).Get(name)); o != nil && o.Get(key) != nil && o.Get(key) != false {
			return o.Get(key)
		}
		return nil
	}
	var level any // null when the TV didn't say one
	muted := false
	if v := answers.volume; v != nil {
		if v.Known && v.Level >= 0 {
			level = py.Number(strconv.Itoa(v.Level))
		}
		muted = v.Muted
	}
	var playing any // what plays: only the TVs whose status says (an Android TV with ADB)
	if p := answers.playing; p != nil && oneLine(p.State) != "" {
		var position any
		if secs := int(p.Position / time.Second); secs >= 0 {
			position = py.Number(strconv.Itoa(secs))
		}
		playing = py.NewObject().Set("app", or(p.Package, app)).Set("title", oneLine(p.Title)).Set("channel", oneLine(p.Channel)).
			Set("state", oneLine(p.State)).Set("position", position).Set("duration", nil)
	}
	t := py.NewObject().
		Set("id", c.tv).Set("backend", or(c.kind, config.DefaultKind)).Set("reachable", reachable).
		Set("power", power).Set("app", app).Set("name", oneLine(answers.name)).
		Set("app_name", appName).Set("app_builtin", appBuiltin).
		Set("on", reachable && powerOn(power)).Set("screen_off", reachable && asciiLower(power) == "screen off").
		Set("volume", level).Set("muted", muted).
		Set("sleep_at", sleepOf(c.tv, "sleep_at")).Set("sleep_in", sleepOf(c.tv, "sleep_in")).
		Set("playing", playing)
	via := route.Unknown
	if tv != nil {
		via = route.To(tv.Value("host"), tv.Value("remote"))
	}
	about := device.About(or(c.kind, config.DefaultKind))
	t.Set("kind_name", about.Name).Set("can_cast", about.Casts() && !via.Remote()).Set("can_keys", about.Remote).Set("can_type", about.TypesText).
		Set("can_youtube", about.YouTube).Set("can_youtube_search", about.YouTubeSearch).Set("can_level", !about.NoLevel)
	if via.Remote() { // it fetches nothing from here, but may take a link that it can fetch by itself
		t.Set("via", string(via)).Set("can_link", about.Casts())
	}
	if notPaired {
		t.Set("paired", false)
	}
	coming := c.comingUp(c.settings, time.Now())
	setNext := func(o *py.Object, kind, name string) *py.Object { // only when there's one, as most have none
		if next, there := coming[schedule.Selection{Type: kind, Name: name}]; there {
			o.Set("schedule", next.object())
		}
		return o
	}
	setNext(t, "tv", c.tv)
	if withTarget {
		var endpoint any
		if tvStatus.Endpoint != "" {
			endpoint = tvStatus.Endpoint
		}
		t.Set("endpoint", endpoint)
		var wakeTarget any
		if reporter, ok := c.drv.(device.WakeTargetReporter); ok {
			wakeTarget = reporter.WakeTarget(tvStatus.Endpoint)
		}
		t.Set("wake_target", wakeTarget)
	}
	speakerID := ""
	if c.spk != nil {
		speakerID = c.spk.Value("name")
	}
	spk, hasSpeaker := speakerOf(c.spk)
	st := <-said
	var level100 any // the speaker's level; null when it didn't say one
	if hasSpeaker && st.Answered.Volume && !device.AboutSpeaker(spk.Kind).NativeDB {
		level100 = py.Number(strconv.Itoa(st.Volume.Level))
	}
	speaker := py.NewObject().Set("id", speakerID).Set("kind", spk.Kind).Set("host", spk.Host).
		Set("reachable", level100 != nil).Set("volume", level100).Set("muted", st.Volume.Muted).
		Set("playback", noSpaces(st.Playback)).Set("can_play_pause", canPlayPause)
	if device.AboutSpeaker(spk.Kind).NativeDB {
		var db any
		var minimum bool
		var power, input, mode string
		if st.Receiver != nil {
			power, input, mode = st.Receiver.Power, st.Receiver.Input, st.Receiver.SoundMode
			if v := st.Receiver.Volume; v != nil {
				minimum = v.Minimum
				if !minimum {
					db = py.Number(strconv.FormatFloat(float64(v.HalfDB)/2, 'f', -1, 64))
				}
			}
		}
		speaker.Set("volume_db", db).Set("volume_minimum", minimum).Set("reachable", power != "").
			Set("power", power).Set("input", input).Set("sound_mode", mode)
	}
	if hasSpeaker {
		speaker.Set("kind_name", speakerBrand(spk.Kind)).Set("can_level", !device.AboutSpeaker(spk.Kind).NativeDB).
			Set("can_group", len(groupMates(spk, c.settings)) > 0)
	}
	setNext(speaker, "speaker", speakerID)
	tvs := []any{}
	names, all := config.TVs(c.settings)
	// The saved default, apart from the TV this reports on (-t or BEAM_TV can pick another):
	// the bar's picker controls one TV and offers to make it the default.
	saved := c.savedTV()
	for _, n := range names {
		d := all[n]
		link := ""
		if v, ok := d.Get("speaker"); ok {
			link = v
		} else if v, ok := d.Get("sonos"); ok {
			link = v
		}
		name := d.Value("name")
		tvs = append(tvs, setNext(py.NewObject().Set("id", name).Set("kind", valueOrNull(d, "kind")).
			Set("can_cast", device.About(d.Value("kind")).Casts() && !route.To(d.Value("host"), d.Value("remote")).Remote()).Set("host", valueOrNull(d, "host")).Set("speaker", link).Set("sonos", link).
			Set("current", name == c.tv).Set("default", name == saved).Set("sleep_at", sleepOf(name, "sleep_at")).Set("sleep_in", sleepOf(name, "sleep_in")), "tv", name))
		// It takes no video from here, but a link cast to several TVs opens in its own YouTube app
		if about := device.About(d.Value("kind")); !about.Casts() && about.YouTube && !route.To(d.Value("host"), d.Value("remote")).Remote() {
			py.AsObject(tvs[len(tvs)-1]).Set("can_cast_youtube", true)
		}
	}
	speakers := []any{}
	for _, n := range snames {
		d := sall[n]
		speakers = append(speakers, py.NewObject().Set("id", valueOrNull(d, "name")).Set("kind", valueOrNull(d, "kind")).
			Set("kind_name", speakerBrand(d.Value("kind"))).Set("host", valueOrNull(d, "host")).Set("current", d.Value("name") == speakerID))
	}
	out := py.NewObject().Set("tv", t).Set("speaker", speaker).Set("screen", onScreen).
		Set("setup", py.NewObject().Set("configured", tv != nil || len(snames) > 0)).
		Set("tvs", tvs).Set("speakers", speakers).Set("scenes", scenes()).Set("sonos", speaker)
	if cast != nil {
		out.Set("cast", cast)
	}
	// The bar polls this too. Do not ask the TV for its app list on
	// every poll. Reuse what apps --json last learnt, if available.
	if names := config.ShowNames(c.settings); len(names) > 0 && tv != nil && c.tv != "" && about.OpensApps {
		which := &apps.TV{Name: c.tv, Kind: c.kind, MissingList: about.MissingAppList}
		var listed []apps.Listed
		if about.ListsApps {
			listed, _ = cacheForTV(tv).read(0)
		}
		out.Set("shows", showButtons(c.settings, names, which, listed, listed != nil))
	}
	// The phone uses the same reads as the bar. Keep the actual peer, and
	// which parts of status answered, inside this process.
	if withControls {
		var report remotecontrol.Report
		if speakerOnly && config.OtherAddress(config.DefaultKind) == "" {
			if speakerDevice != nil {
				report.Target = remotecontrol.SpeakerTarget(speakerDevice)
				report.Speaker = remotecontrol.ObserveSpeaker(speakerDevice, st)
				report.Mates = len(groupMates(spk, c.settings)) > 0
			}
		} else if c.drv != nil {
			info := c.drv.Info()
			if host, _, err := net.SplitHostPort(tvStatus.Endpoint); err == nil {
				tvStatus.Endpoint = host
			}
			report.Target = remotecontrol.Target{Output: remotecontrol.TV, Name: c.tv, Kind: info.Kind, Endpoint: controlsHost(info, tvStatus.Endpoint)}
			report.TV = &tvStatus
		}
		data, err := json.Marshal(remotecontrol.Decide(report))
		if err == nil {
			if controls, err := py.Load(data); err == nil {
				out.Set("contextual", controls)
			}
		}
	}
	io.WriteString(c.stdout, jqDump(out))
	return 0
}

// savedTV is the default TV's name. With none saved it is the first, as for plain beam; one
// saved that names no TV, or the start of several, makes none the default, as plain beam
// refuses it.
func (c *command) savedTV() string {
	names, _ := config.TVs(c.settings)
	saved := c.settings.Value("BEAM_TV")
	if saved == "" && len(names) > 0 {
		return names[0]
	}
	name, err := config.Pick(saved, names, "TV")
	if err != nil {
		return ""
	}
	return name
}

// isPlainTV says whether this is about the TV that a command with nothing else said is for:
// the default one, at its own address, and not the demo's.
func (c *command) isPlainTV() bool {
	return c.tv != "" && c.tv == c.savedTV() && config.OtherAddress(or(c.kind, config.DefaultKind)) == "" && demomode.Active() == nil
}

// speakerBrand is what to call a kind of speaker on a button: for one Rimokon has no driver for, the word in the settings.
func speakerBrand(kind string) string { return or(device.AboutSpeaker(kind).Brand, kind) }

// controlsHost is the address the TV is expected at. A TV saved by a name is wherever that name led the
// connection, unless an address given for this command (LGTV_HOST) took its place.
func controlsHost(info device.Info, connected string) string {
	if _, err := netip.ParseAddr(info.Host); err != nil && info.Host != "" && config.OtherAddress(info.Kind) == "" {
		return connected
	}
	return info.Host
}

// oneLine is what a TV said as the JSON has it: its first line, with no spaces around it.
func oneLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return strings.Trim(s, " ")
}

// noSpaces is tr -d '[:space:]'.
func noSpaces(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(" \t\n\v\f\r", r) {
			return -1
		}
		return r
	}, s)
}

// offWords is jq's test("standby|suspend|off$"): a TV that answers in standby isn't on.
var offWords = lazy.Pattern(`standby|suspend|off$`)

// powerOn is whether a power state the TV answers counts as on: not standby, but an LG
// TV in Screen Off is on, playing sound with the panel dark (#131). off$ is for "Power
// Off"; with Quick Start+ an off LG TV says "Active Standby" (#91, and the simulator).
func powerOn(power string) bool {
	p := asciiLower(power)
	return p == "screen off" || !offWords.MatchString(p)
}

// asciiLower is jq's ascii_downcase.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// valueOrNull is a field of a TV or speaker as jq reads it from tvcommon's JSON: null
// when it isn't there.
func valueOrNull(d *config.Dict, k string) any {
	if v, ok := d.Get(k); ok {
		return v
	}
	return nil
}

// screenStatus is `tv-screen status --json`, or {} when it can't say. This program says it
// itself; only a contract test's stand-in is started.
func (c *command) screenStatus(ctx context.Context) any {
	path, err := exec.LookPath(ownfile.Path("tv-screen"))
	if err != nil {
		return py.NewObject()
	}
	if c.isThisProgram(path) {
		return c.screenNow(ctx)
	}
	out, err := exec.Command(path, "status", "--json").Output()
	if err != nil || strings.TrimSpace(string(out)) == "" {
		return py.NewObject()
	}
	v, err := py.Load(out)
	if err != nil {
		return py.NewObject()
	}
	return v
}

// lookAtScreen is what the screen's own package says of it (a var for tests).
var lookAtScreen = func(ctx context.Context, s *screen.Screen) screen.Status { return s.Now(ctx) }

// screenNow is what tv-screen status --json says of the screen, from inside. Something wrong
// there costs its part of the answer, as it did as a program of its own, not the rest.
func (c *command) screenNow(ctx context.Context) (says any) {
	defer func() {
		if recover() != nil {
			says = py.NewObject()
		}
	}()
	if !screenHere() {
		return py.NewObject()
	}
	dir, err := screen.RuntimeDir()
	if err != nil {
		return py.NewObject()
	}
	setting := func(name string) string { return or(os.Getenv(name), c.settings.Value(name)) }
	now, err := json.Marshal(lookAtScreen(screen.OnlyLooking(ctx), newScreen(dir, setting)))
	if err != nil {
		return py.NewObject()
	}
	if says, err = py.Load(now); err != nil {
		return py.NewObject()
	}
	return says
}

// isThisProgram says whether the program at path is this one, by any of its names, and still is:
// a page's server runs on when Rimokon is updated, and what's new is asked as it's meant to be.
// In a Nix package each name is a script of its own around it, in the one folder.
func (b *beam) isThisProgram(path string) bool {
	real := func(path string) string {
		at, err := filepath.EvalSymlinks(path)
		if err != nil {
			return ""
		}
		return at
	}
	at := real(path)
	if at == "" {
		return false
	}
	if at == real(b.beamPath()) {
		there, err := os.Stat(at)
		self, selfErr := os.Stat(running)
		return selfErr != nil || err == nil && os.SameFile(there, self)
	}
	return strings.HasPrefix(at, nixStore) && filepath.Dir(at) == filepath.Dir(real(b.startedAs))
}

// (vars for tests)
var (
	nixStore = "/nix/store/"
	running  = "/proc/self/exe" // Linux alone has it
)

func (c *command) screenName(app string) (name, builtin string) { return screenName(c.kind, app) }

// screenName is what to call the app on the screen of this kind of TV, the same in every remote (shared/apps).
func screenName(kind, app string) (name, builtin string) {
	if labels := device.About(kind).ScreenLabels; labels != nil {
		for _, known := range apps.Known(kind) {
			if slices.Contains(known.IDs(kind), app) {
				return known.Label, ""
			}
		}
		if label := labels[app]; label != "" {
			return label, ""
		}
	}
	return apps.ScreenName(app)
}

// scenes are ~/.config/beam/scenes/*, each with its first comment line.
func scenes() []any {
	out := []any{}
	dir := filepath.Join(config.ConfigDir(), "scenes")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	var names []string
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, n := range names {
		path := filepath.Join(dir, n)
		if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
			continue
		}
		desc := ""
		if f, err := os.Open(path); err == nil {
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				if rest, ok := strings.CutPrefix(sc.Text(), "#"); ok {
					desc = strings.TrimLeft(rest, " ")
					break
				}
			}
			f.Close()
		}
		desc, _, _ = strings.Cut(desc, "\t")
		out = append(out, py.NewObject().Set("name", n).Set("description", desc))
	}
	return out
}
