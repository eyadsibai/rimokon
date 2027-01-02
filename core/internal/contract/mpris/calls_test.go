//go:build linux

package mpris

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	dlnasim "github.com/eyadsibai/rimokon/core/internal/sim/dlna"
	"github.com/eyadsibai/rimokon/core/internal/sim/firetv"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
	"github.com/eyadsibai/rimokon/core/internal/sim/pactl"
)

// A call on this computer (#190): what the media keys go to pauses, if the settings say so, and plays on
// afterwards. The TV is mostly a simulated LG from webOS 7 on, which says what the app on its screen plays. Which
// apps record says a stand-in for pactl. What's cast is in ../caster/call_linux_test.go.

const callsOn = "[calls]\npause = true\n"

var (
	onZoom    = pactl.Stream{Name: "ZOOM VoiceEngine", Program: "zoom"}
	onFirefox = pactl.Stream{Name: "Firefox", Program: "firefox"}
)

// callDesk is a desk with an LG that plays a film in Netflix, and a sound server.
type callDesk struct {
	*desk
	lg    *contract.Sim
	sound pactl.Server
	tvs   string // the settings, without those for calls
}

func newCallDesk(t *testing.T, calls string, o lg.Options) *callDesk {
	t.Helper()
	if contract.OneLoopback() { // an LG's ports are always the same
		t.Skip("one after the other these take minutes, and a Mac has no media keys")
	}
	d := &callDesk{desk: newDesk(t, func(s *settings) { s.kind = "lg" })}
	d.lg = contract.NewSim(t, func() (contract.Simulator, error) {
		o.Host = contract.Loopback(t, lg.Ports...)
		return lg.Start(o)
	})
	d.tvs = "default = 'living'\n[tv.living]\nkind = 'lg'\nhost = '" + d.lg.Host() + "'\n"
	d.calls(calls)
	d.Rimokon("vol").Want(0, "12\n", "Accept the pairing prompt on the TV...\n")
	d.lg.Set(map[string]any{"clear": true, "app": "netflix"})
	d.film("playing", "_1")
	d.listen()
	return d
}

// listen gives the desk a sound server, which nobody records from.
func (d *callDesk) listen() {
	d.sound = pactl.Use(d.t, d.Dir)
	d.Install("pactl")
	d.Home = d.With(d.sound.Env())
}

// calls has the settings say this of them.
func (d *callDesk) calls(table string) { d.t.Helper(); d.ConfigTOML(d.tvs + table) }

func (d *callDesk) film(state, id string) {
	d.t.Helper()
	d.lg.Set(map[string]any{"playing": map[string]any{"app": "netflix", "state": state, "id": id}})
}

func (d *callDesk) state() (s lg.State) { d.lg.State(&s); return s }

// waitTold waits until the TV was told exactly these, in this order.
func (d *callDesk) waitTold(want ...string) {
	d.t.Helper()
	d.Until(fmt.Sprintf("the TV to be told %q", want), func() bool { return slices.Equal(d.state().Media, want) })
}

func (d *callDesk) waitFilm(state string) {
	d.t.Helper()
	d.Until("the film to be "+state, func() bool { p := d.state().Playing; return p != nil && p.State == state })
}

func (d *callDesk) waitLog(words string) {
	d.t.Helper()
	d.Until("the log to say: "+words, func() bool { return strings.Contains(d.logged(), words) })
}

// records has these apps record, and waits until it has seen that, and for as long as a call needs to begin or to be
// over, and to do something.
func (d *callDesk) records(streams ...pactl.Stream) {
	d.t.Helper()
	seen, needs := d.sound.Asked("source-outputs"), 3500*time.Millisecond
	if len(streams) == 0 {
		needs += 2 * time.Second
	}
	d.sound.Records(streams...)
	d.Until("it to see who records", func() bool { return d.sound.Asked("source-outputs") > seen })
	quiet(needs)
}

func TestCall_PausesTheTVsAppAndPlaysItOn(t *testing.T) {
	d := newCallDesk(t, callsOn, lg.Options{SaysPlaying: true})
	d.start()
	d.waitShown("Playing")
	d.sound.Records(onZoom)
	d.waitTold("pause")
	d.waitShown("Paused")
	d.waitLog("a call began: what played is paused")
	d.sound.Records()
	d.waitTold("pause", "play")
	d.waitShown("Playing")
	d.waitLog("the call is over: what was paused for it plays on")
}

// Without the setting nothing listens for calls. It counts as soon as somebody writes it, without a restart.
func TestCall_OffUnlessTheSettingsSaySo(t *testing.T) {
	d := newCallDesk(t, "", lg.Options{SaysPlaying: true})
	d.start()
	d.waitShown("Playing")
	d.sound.Records(onZoom)
	quiet(4 * time.Second) // a call is one after 2
	if told, asked := d.state().Media, d.sound.Asked("source-outputs")+d.sound.Asked("subscribe"); len(told) != 0 || asked != 0 {
		t.Errorf("without the setting the TV was told %q, and pactl was asked %d times", told, asked)
	}
	d.calls(callsOn)
	d.waitTold("pause")
	d.calls("")
	d.waitTold("pause", "play") // off again: that call doesn't count any more
}

// An app in ignore never counts, also when only names it. One that isn't in only doesn't either.
func TestCall_OnlyTheAppsOfTheSettings(t *testing.T) {
	d := newCallDesk(t, callsOn+"only = ['firefox', 'zoom']\nignore = ['firefox']\n", lg.Options{SaysPlaying: true})
	d.start()
	d.waitShown("Playing")
	d.records(onFirefox, pactl.Stream{Name: "Discord", Program: "Discord"})
	if told := d.state().Media; len(told) != 0 {
		t.Errorf("for an app to ignore, and for one that isn't listed, the TV was told %q", told)
	}
	d.sound.Records(onFirefox, onZoom)
	d.waitTold("pause")
}

// Where the TV can't say whether something plays, and where nothing does, it's left alone. So is one that's away
// from home: whoever watches there isn't on this call.
func TestCall_LeavesTheTVAlone(t *testing.T) {
	for name, c := range map[string]struct {
		o    lg.Options
		set  map[string]any
		says string // of the TV, in the settings
	}{
		"an LG before webOS 7":   {},
		"a film that's paused":   {o: lg.Options{SaysPlaying: true}, set: map[string]any{"playing": map[string]any{"app": "netflix", "state": "paused", "id": "_1"}}},
		"a list of films":        {o: lg.Options{SaysPlaying: true}, set: map[string]any{"playing": nil}},
		"a TV that's off":        {o: lg.Options{SaysPlaying: true}, set: map[string]any{"power": "off"}},
		"this computer's screen": {o: lg.Options{SaysPlaying: true}, set: map[string]any{"app": "com.limelight.webos", "playing": map[string]any{"app": "com.limelight.webos", "state": "playing", "id": "_1"}}},
		"a TV away from home":    {o: lg.Options{SaysPlaying: true}, says: "remote = true\n"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newCallDesk(t, callsOn, c.o)
			if d.tvs += c.says; c.says != "" {
				d.calls(callsOn)
			}
			if c.set != nil {
				d.lg.Set(c.set)
			}
			p := d.start()
			d.Until("it to listen", func() bool { return d.sound.Asked("subscribe") > 0 })
			d.records(onZoom)
			d.records()
			if told := d.state().Media; len(told) != 0 || p.Err() != "" {
				t.Errorf("the TV was told %q, and it said %q", told, p.Err())
			}
		})
	}
}

// Somebody's Play comes after the pause that's still on its way, and not before it: the film plays on, and the end
// of the call changes nothing. The next call is one again.
func TestCall_SomebodysPlayWins(t *testing.T) {
	d := newCallDesk(t, callsOn, lg.Options{SaysPlaying: true})
	d.start()
	d.waitShown("Playing")
	d.lg.Set(map[string]any{"media_delay": 2})
	d.sound.Records(onZoom)
	d.waitTold("pause")
	d.lg.Set(map[string]any{"media_delay": 0})
	d.press("Play", "")
	d.waitTold("pause", "play")
	quiet(2 * time.Second) // for a pause that's late
	d.waitFilm("playing")
	d.records()
	d.sound.Records(onZoom)
	d.waitTold("pause", "play", "pause")
}

// Somebody's Pause during the call changes nothing that the TV says, and it's theirs all the same, by whichever
// of Rimokon's remotes it comes.
func TestCall_SomebodysPauseWins(t *testing.T) {
	for name, pauses := range map[string]func(*callDesk){
		"the media keys": func(d *callDesk) { d.press("Pause", "") },
		"a terminal":     func(d *callDesk) { d.Rimokon("pause").Want(0, "", "") },
		"a terminal, with media keys for a TV of their own": func(d *callDesk) { d.Rimokon("pause").Want(0, "", "") },
		"another remote": func(d *callDesk) {
			p := d.Start("pipe")
			p.Write("key PAUSE\n")
			d.Until("the TV to have that key", func() bool { return slices.Contains(d.state().Keys, "PAUSE") })
			p.CloseInput()
			p.Wait()
		},
		"the remote in a terminal": func(d *callDesk) {
			p := d.KeysTerminal("remote")
			d.Until("the remote to be there", func() bool { return strings.Contains(p.Out(), "remote keys") })
			p.Type(" ")
			d.Until("the TV to have that key", func() bool { return slices.Contains(d.state().Keys, "PAUSE") })
			p.Type("q")
			p.WantEnd(0)
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := newCallDesk(t, callsOn, lg.Options{SaysPlaying: true})
			if name == "a terminal, with media keys for a TV of their own" {
				d.startAs("-t", "living", "mpris")
			} else {
				d.start()
			}
			d.waitShown("Playing")
			d.sound.Records(onZoom)
			d.waitShown("Paused")
			pauses(d)
			d.records()
			if told := d.state().Media; slices.Contains(told, "play") {
				t.Errorf("after somebody's own pause the TV was told %q", told)
			}
		})
	}
}

// Another film is paused by the time that the call is over: it's not the one that was paused for it.
func TestCall_AnotherFilmStaysPaused(t *testing.T) {
	d := newCallDesk(t, callsOn, lg.Options{SaysPlaying: true})
	d.start()
	d.waitShown("Playing")
	d.sound.Records(onZoom)
	d.waitTold("pause")
	d.waitLog("a call began: what played is paused")
	d.film("paused", "_2")
	d.sound.Records()
	d.waitLog("what played isn't as the call left it")
	if told := d.state().Media; len(told) != 1 {
		t.Errorf("the TV was told %q", told)
	}
}

// A Play that the app doesn't take is said once, and isn't sent again.
func TestCall_APlayThatFails(t *testing.T) {
	d := newCallDesk(t, callsOn, lg.Options{SaysPlaying: true})
	p := d.start()
	d.waitShown("Playing")
	d.sound.Records(onZoom)
	d.waitShown("Paused")
	d.lg.Set(map[string]any{"media_ignored": true})
	d.sound.Records()
	d.waitTold("pause", "play")
	const said = "the call is over, and the TV didn't say that it plays on: that isn't tried again"
	d.waitLog(said)
	quiet(3 * time.Second)
	if told := d.state().Media; len(told) != 2 || strings.Count(d.logged(), said) != 1 || strings.Count(p.Err(), "\n") != 1 || !strings.HasSuffix(p.Err(), " mpris: "+said+"\n") {
		t.Errorf("the TV was told %q; stderr %q; the log:\n%s", told, p.Err(), d.logged())
	}
}

// Two copies for one desktop: the one that has the media keys pauses, and the other ended.
func TestCall_TwoCopiesPauseOnce(t *testing.T) {
	d := newCallDesk(t, callsOn, lg.Options{SaysPlaying: true})
	one, two := d.Start("mpris"), d.Start("mpris")
	d.waitShown("Playing")
	d.Until("one of them to end", func() bool { return one.Ended() != two.Ended() })
	stays := one
	if one.Ended() {
		stays = two
	}
	t.Cleanup(func() { stays.Signal(syscall.SIGTERM) })
	d.sound.Records(onZoom)
	d.waitShown("Paused")
	d.sound.Records()
	d.waitShown("Playing")
	quiet(2 * time.Second)
	d.waitTold("pause", "play")
}

// It ends in the middle of a call as quickly as ever, and what's paused stays so.
func TestCall_ItEndsDuringOne(t *testing.T) {
	d := newCallDesk(t, callsOn, lg.Options{SaysPlaying: true})
	p := d.start()
	d.waitShown("Playing")
	d.sound.Records(onZoom)
	d.waitShown("Paused")
	p.Signal(syscall.SIGTERM)
	d.Within(5*time.Second, "rimokon mpris to end", p.Ended)
	p.Wait().Want(0, "", "")
	if told := d.state().Media; !slices.Equal(told, []string{"pause"}) {
		t.Errorf("the TV was told %q", told)
	}
}

// Of a TV that's only known over DLNA, a call pauses what a phone has sent to its player. Something else that the
// phone sends there during the call is left alone at its end.
func TestCall_ATVWithDLNA(t *testing.T) {
	d := &callDesk{desk: newDesk(t, dlnaTV)}
	tv, err := dlnasim.Start(dlnasim.Options{Host: contract.Loopback(t, 1900)})
	must(t, err)
	t.Cleanup(func() { tv.Close() })
	tv.ReportsOnly(true) // the phone isn't there
	d.tvs = "default = 'living'\n[tv.living]\nkind = 'dlna'\nhost = '" + tv.Host() + "'\n"
	d.calls(callsOn)
	d.listen()
	d.Home = d.With("RIMOKON_DLNA_PORT=0")
	sends := func(video string) {
		tv.Do("SetAVTransportURI", "<CurrentURI>http://192.0.2.60:8080/"+video+"</CurrentURI>")
		tv.Do("Play", "")
	}
	told := func() []string {
		return slices.DeleteFunc(tv.State().Actions, func(a string) bool { return strings.HasPrefix(a, "Get") })
	}
	waitPlayer := func(state string) {
		t.Helper()
		d.Until("the TV's player to be "+state, func() bool { return tv.State().State == state })
	}
	sends("film.mp4")
	d.start()
	d.Until("it to listen", func() bool { return d.sound.Asked("subscribe") > 0 })
	d.sound.Records(onZoom)
	waitPlayer("PAUSED_PLAYBACK")
	d.waitLog("a call began: what played is paused")
	d.sound.Records()
	waitPlayer("PLAYING")
	d.waitLog("the call is over: what was paused for it plays on")
	if got := told(); !slices.Equal(got, []string{"SetAVTransportURI", "Play", "Pause", "Play"}) {
		t.Errorf("its player was told %v", got)
	}

	d.sound.Records(onZoom)
	waitPlayer("PAUSED_PLAYBACK")
	d.Until("the log to say that it's paused again", func() bool { return strings.Count(d.logged(), "a call began: what played is paused") == 2 })
	sends("another.mp4")
	tv.Do("Pause", "")
	d.sound.Records()
	d.waitLog("what played isn't as the call left it")
	if got := told(); len(got) != 8 || got[7] != "Pause" {
		t.Errorf("its player was told %v", got)
	}
}

// An Android TV says it with network debugging: of the app that plays, in the same way.
func TestCall_AnAndroidTV(t *testing.T) {
	d := &callDesk{desk: newDesk(t, showing(netflix))}
	settings, err := os.ReadFile(d.Path("config/rimokon/config.toml"))
	must(t, err)
	d.tvs = string(settings) + "adb = true\n"
	d.calls(callsOn)
	d.listen()
	d.Install("adb")
	stub := d.Path("adb")
	d.Home = d.With("ADB_STUB=" + stub)
	must(t, os.MkdirAll(stub, 0o700))
	for name, text := range map[string]string{"devstate": "device", "serial": d.tv.Host() + ":5555", "position": "60", "player_state": "PLAYING(3)", "obeys": "",
		"dump_head": "    Session com.netflix.ninja/Session (userId=0)\n"} {
		d.File("adb/"+name, text, 0o600)
	}
	sent := func() (out []string) {
		b, _ := os.ReadFile(stub + "/log")
		for _, line := range strings.Split(string(b), "\n") {
			if _, key, ok := strings.Cut(line, "cmd media_session dispatch "); ok {
				out = append(out, strings.Trim(key, `"]`))
			}
		}
		return out
	}
	d.start()
	d.waitShown("Playing")
	d.sound.Records(onZoom)
	d.waitShown("Paused")
	d.sound.Records()
	d.waitShown("Playing")
	if got := sent(); !slices.Equal(got, []string{"pause", "play"}) {
		t.Errorf("the app that plays was told %q", got)
	}
	if keys := d.keys(); len(keys) != 0 {
		t.Errorf("the TV got keys %v, which go to what's on its screen", keys)
	}
}

// A Fire TV says it of the app that plays too. It's asked with nobody there, so it isn't made to ask whether to allow
// this computer.
func TestCall_AFireTV(t *testing.T) {
	d := &callDesk{desk: newDesk(t, func(s *settings) { s.kind = "firetv" })}
	tv, err := firetv.Start(firetv.Options{Host: contract.Loopback(t), Port: firetv.FreePort, DIALPort: firetv.FreePort, SSDPPort: firetv.FreePort,
		TV: map[string]any{"fire_os": 8, "no_prompt": true, "app": netflix,
			"playing": map[string]any{"package": netflix, "title": "A Film", "state": 3, "position": 60}}})
	must(t, err)
	t.Cleanup(func() { tv.Close() })
	d.tvs = fmt.Sprintf("default = 'living'\n[tv.living]\nkind = 'firetv'\nhost = '%s'\napi_port = %d\n", tv.Host(), tv.Port())
	d.calls(callsOn)
	d.listen()
	plays := func(state int) {
		t.Helper()
		d.Until(fmt.Sprintf("the film to be in state %d", state), func() bool { p := tv.State().Playing; return p != nil && p.State == state })
	}
	d.start()
	d.waitShown("Playing")
	d.sound.Records(onZoom)
	plays(2)
	d.waitShown("Paused")
	d.sound.Records()
	plays(3)
	d.waitShown("Playing")
	if s := tv.State(); len(s.Keys) > 0 || s.Prompts > 0 || len(s.Unknown) > 0 {
		t.Errorf("the TV got keys %v, which go to what's on its screen, asked %d times, and doesn't know %q", s.Keys, s.Prompts, s.Unknown)
	}
}
