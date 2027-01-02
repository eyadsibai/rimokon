//go:build linux || darwin

package caster

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
	plexsim "github.com/eyadsibai/rimokon/core/internal/sim/plex"
	"github.com/eyadsibai/rimokon/core/internal/sim/sonos"
)

// A film leaves a TV's Plex app for a TV whose own can't be told to play: Rimokon casts it there from its server.

const plexOnLG = "cdp-30" // Plex's app on an LG TV (shared/apps)

type plexLeaves struct {
	*plexCast
	living *lg.Sim
	app    *plexsim.Player
	before int // what the app was told before its film
}

// plays has Dune on in the living room.
func (f *plexLeaves) plays(at time.Duration) {
	f.app.Plays(f.server, "100", at)
	f.before = len(f.app.Commands())
}

// newPlexLeaves has Dune on in the living room, 1:02:03 into it, in the Plex app of an LG TV that it's tied to. The others are
// DLNA TVs, but for an LG called den. f.tv is the first of them.
func newPlexLeaves(t *testing.T, others ...string) (f *plexLeaves, den *lg.Sim) {
	t.Helper()
	if contract.OneLoopback() {
		t.Skip(contract.TwoSimulators)
	}
	on := newFixture(t, others...)
	on.Stub("avahi-resolve", "exit 1") // mDNS finds no TV
	an := func(name string) *lg.Sim {
		sim, err := lg.Start(lg.Options{Host: contract.Loopback(t, append(slices.Clone(lg.Ports), plexsim.SearchPort)...), Name: name,
			ExtraApp: [2]string{plexOnLG, "Plex"}, DLNA: true})
		must(t, err)
		t.Cleanup(func() { must(t, sim.Close()) })
		return sim
	}
	living := an("living")
	rows := []tvConfig{{"living", "lg", living.Host()}}
	for _, name := range others {
		rows = append(rows, tvConfig{name, "dlna", on.tvs[name].Host()})
	}
	den = an("den")
	on.configure(append(rows, tvConfig{"den", "lg", den.Host()})...)
	f = &plexLeaves{plexCast: on.withPlex(), living: living}
	for _, name := range []string{"living", "den"} {
		f.Rimokon("-t", name, "vol").Want(0, "12\n", "Accept the pairing prompt on the TV...\n")
	}
	must(t, living.Set(map[string]any{"app": plexOnLG, "clear": true}))
	f.app = plexsim.StartPlayer(t, plexsim.PlayerOptions{Host: living.Host(), Name: "Big Screen", Account: f.cloud.Viewer, Servers: []*plexsim.Server{f.server}})
	f.Rimokon("plex", "bind", "living", f.app.ID()).WantMatch(0, "(?s).*\nTied it to living\\..*", "")
	f.plays(3723 * time.Second)
	return f, den
}

// told checks what the first TV's app is at, and what it was told since its film plays. It gives its place.
func (f *plexLeaves) told(state string, commands ...string) time.Duration {
	f.t.Helper()
	got, _, film, at := f.app.State()
	if was := f.app.Commands()[f.before:]; got != state || film != "100" || !slices.Equal(was, commands) {
		f.t.Errorf("Plex in the living room is %s with %q and was told %q, want %s and %q", got, film, was, state, commands)
	}
	return at
}

// It starts where the first TV was paused, although Rimokon remembers another place, and later than the server any.
func TestPlexMoveCasts(t *testing.T) {
	f, den := newPlexLeaves(t, "bedroom")
	f.remembers("100", 600, time.Minute)
	f.server.Watched("100", 1200*time.Second, time.Now().Add(-time.Hour))
	f.Rimokon("-t", "=living", "move", "=bedroom").WantMatch(0, "Moving playback from living to bedroom…\n"+
		`Dune \(2021\) goes on at 1:0\d:\d\d on bedroom\. Rimokon casts it there from its server: Rimokon can't open apps on bedroom\. living is paused\.\n`, "")
	secs := int(f.told("paused", "pause").Seconds())
	st := f.until(object{"state": "playing", "tv": "bedroom"})
	mediaEqual(t, []any{st["title"], st["resumed_from"], st["subtitles"]}, []any{"Dune (2021)", secs, true})
	mediaEqual(t, f.began(0), fmt.Sprintf("%d.0", secs))
	f.ok("stop")

	// An LG has an app of its own, which nobody tied to it
	f.plays(4000 * time.Second)
	f.Rimokon("-t", "=living", "move", "=den", "--off").WantMatch(0, "Moving playback from living to den…\n"+
		`Dune \(2021\) goes on at 1:0\d:\d\d on den\. Rimokon casts it there from its server: Rimokon doesn't know the Plex app on den \(rimokon plex bind den\)\. living is off\.\n`, "")
	secs = int(f.told("paused", "pause").Seconds())
	mediaEqual(t, f.until(object{"state": "playing", "tv": "den"})["resumed_from"], secs)
	if got := f.living.State().Power; got != "off" {
		t.Errorf("living is %s", got)
	}
	if got := den.State(); got.DLNA.URI == "" || got.App == plexOnLG {
		t.Errorf("den shows %s, and was sent %q", got.App, got.DLNA.URI)
	}
}

// Whatever keeps the cast from playing, the film goes on where it was.
func TestPlexMoveCastFails(t *testing.T) {
	const moving = "Moving playback from living to bedroom…\n"
	for name, c := range map[string]struct {
		how  func(f *plexLeaves)
		want string
		told []string
	}{
		"the TV refuses it": {func(f *plexLeaves) { f.setTV(f.tv, object{"refuse": true}) },
			`rimokon: the film couldn't be cast to bedroom: .+; living goes on\n`, []string{"pause", "play"}},
		"the server goes away meanwhile": {func(f *plexLeaves) {
			f.app.PausesLate(2 * time.Second)
			go func() {
				for len(f.app.Commands()) == f.before {
					time.Sleep(10 * time.Millisecond)
				}
				f.server.Close()
			}()
		}, `rimokon: Home doesn't answer, .+\nrimokon: the film didn't start on bedroom; living goes on\n`, []string{"pause", "play"}},
		"the TV is off": {func(f *plexLeaves) { must(f.t, f.tv.Close()) }, `rimokon: bedroom: .+\n`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			f, _ := newPlexLeaves(t, "bedroom")
			c.how(f)
			f.Rimokon("-t", "=living", "move", "=bedroom", "--off").WantMatch(1, moving, c.want)
			f.told("playing", c.told...)
			if got := f.living.State().Power; got != "Active" {
				t.Errorf("living is %s", got)
			}
			if got := f.tv.State().State; got == "PLAYING" {
				t.Errorf("bedroom is left %s", got)
			}
		})
	}
}

// Ctrl-C while the second TV loads it: what was cast ends, and the first TV goes on.
func TestPlexMoveCastStopped(t *testing.T) {
	f, _ := newPlexLeaves(t, "bedroom")
	f.tv.SaysLoading("TRANSITIONING")
	run := f.Start("-t", "=living", "move", "=bedroom")
	f.Until("the TV loads the film", func() bool { return f.tv.State().URI != "" })
	run.CtrlC()
	run.Wait().Want(-int(syscall.SIGINT), "Moving playback from living to bedroom…\n", "rimokon: stopped; living goes on\n")
	f.told("playing", "pause", "play")
	f.until(object{"state": "stopped"})
}

// Ctrl-C while the cast's service is asked for the film: it has it by then, and nobody heard that it took it.
func TestPlexMoveCastStoppedWhileAsked(t *testing.T) {
	f, _ := newPlexLeaves(t, "bedroom")
	f.fails("nothing is playing", "next") // that starts a service, for what it says of itself
	hello, err := json.Marshal(f.ask(object{"cmd": "hello"}))
	must(t, err)
	f.ok("quit")
	f.Until("the service has ended", func() bool { return !f.socketOpen() })
	must(t, os.RemoveAll(f.Path("run/cast/control.sock")))
	service := f.other(string(hello), "takes library:home:100")
	run := f.Start("-t", "=living", "move", "=bedroom")
	f.Until("the service has the film", func() bool { return slices.Contains(f.asked(), "play") })
	run.CtrlC()
	run.Wait().Want(-int(syscall.SIGINT), "Moving playback from living to bedroom…\n", "rimokon: stopped; living goes on\n")
	f.told("playing", "pause", "play")
	if got := f.asked(); got[len(got)-1] != "stop" {
		t.Errorf("the service was asked %q, and has the film on", got)
	}
	f.ok("quit")
	service.Wait()
}

// Rimokon casts one thing at a time. What's on a third TV or on a speaker isn't taken away for a move, and nothing is paused for nothing.
func TestPlexMoveWhileCasting(t *testing.T) {
	f, _ := newPlexLeaves(t, "bedroom", "kitchen")
	kitchen, bath := f.tvs["kitchen"], newRoom(t, "Bath", sonos.FreePort)
	sonos.House(bath)
	f.Home = f.With(fmt.Sprintf("RIMOKON_SONOS_PORT=%d", bath.Port()))
	settings, err := os.ReadFile(f.Path("config/rimokon/config.toml"))
	must(t, err)
	f.ConfigTOML(string(settings) + fmt.Sprintf("[speaker.bath]\nkind = 'sonos'\nhost = '%s'\n", bath.Host()))
	stays := func(casts string) {
		t.Helper()
		f.Rimokon("-t", "=living", "move", "=bedroom").Want(1, "Moving playback from living to bedroom…\n", "rimokon: Rimokon can't open apps on bedroom. "+
			"Rimokon would cast the film to bedroom, but it casts "+casts+" now; stop that first\n")
		f.told("playing")
	}
	for _, c := range []struct {
		to    []string
		tv    any
		casts string
	}{
		{[]string{"RIMOKON_TV=kitchen"}, "kitchen", "to kitchen"},
		// A cast that began when no TV was set up knows its own by the address alone
		{[]string{"XDG_CONFIG_HOME=" + f.Path("before"), "RIMOKON_CAST_HOST=" + kitchen.Host()}, nil, "something else"},
	} {
		f.With(c.to...).Run("cast", "play", f.video("a.mp4", nil, nil)).Did("", "")
		mediaEqual(t, f.until(object{"state": "playing"})["tv"], c.tv)
		stays(c.casts)
		mediaEqual(t, f.status()["tv"], c.tv)
		if got := kitchen.State().State; got != "PLAYING" {
			t.Errorf("the kitchen is left %s", got)
		}
	}

	f.Rimokon("cast", "--speakers", "bath", "--yes", f.video("song.mp3", nil, musicProbe("mp3", "mp3"))).Did("", "")
	f.until(object{"state": "playing", "title": "song.mp3"})
	stays("to bath")
	if got := bath.State().Playback; got != "PLAYING" {
		t.Errorf("the bath is left %s", got)
	}
}
