package caster

import (
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/dbus/dbustest"
	"github.com/eyadsibai/rimokon/core/internal/sim/pactl"
)

// What's cast pauses while this computer is on a call, and plays on afterwards (#190): the media keys' program, the
// service that casts, and a simulated TV. Which apps record says a stand-in for pactl.

// callsOn is a home whose settings turn that on, with the media keys' program, and the sound server.
func callsOn(t *testing.T) (*fixture, pactl.Server) {
	t.Helper()
	f := newFixture(t)
	return f, f.turnsCallsOn()
}

// turnsCallsOn does that in this home.
func (f *fixture) turnsCallsOn() pactl.Server {
	t := f.t
	t.Helper()
	contract.Need(t, dbustest.Daemon() != "", "no dbus-daemon, for a session bus of the test's own")
	dbustest.Start(t, f.Path("run/bus"), os.Getenv("RIMOKON_CONTRACT_STRICT") != "")
	server := pactl.Use(t, f.Dir)
	f.Install("pactl")
	f.Home = f.With(server.Env())
	settings, err := os.ReadFile(f.Path("config/rimokon/config.toml"))
	must(t, err)
	f.ConfigTOML(string(settings) + "[calls]\npause = true\n")
	p := f.Start("mpris")
	t.Cleanup(func() {
		p.Signal(syscall.SIGTERM)
		p.Wait().Want(0, "", "")
	})
	return server
}

// casts casts a film and waits until the TV has it.
func (f *fixture) casts(film string) {
	f.t.Helper()
	f.rimokonCast(film).Want(0, "", "")
	f.until(object{"state": "playing", "src": film})
}

// timesTold is how often the TV was told this.
func (f *fixture) timesTold(action string) int {
	return len(slices.DeleteFunc(f.actions(), func(a string) bool { return a != action }))
}

func (f *fixture) waitLog(words string) {
	f.t.Helper()
	f.Until("the log to say: "+words, func() bool {
		said, _ := os.ReadFile(f.Path("state/rimokon/rimokon.log"))
		return strings.Contains(string(said), words)
	})
}

var onZoom = pactl.Stream{Name: "ZOOM VoiceEngine", Program: "zoom"}

const leftAlone = "what played isn't as the call left it"

func TestCall_PausesAFilmAndPlaysItOn(t *testing.T) {
	f, server := callsOn(t)
	f.casts(f.video("film.mp4", nil, nil))
	plays := f.timesTold("Play")
	server.Records(onZoom)
	f.until(object{"state": "paused"})
	f.Until("the TV to have taken it", func() bool { return f.timesTold("Pause") == 1 })
	f.waitLog("a call began: what played is paused")
	server.Records()
	f.until(object{"state": "playing"})
	f.waitLog("the call is over: what was paused for it plays on")
	if pauses, again := f.timesTold("Pause"), f.timesTold("Play"); pauses != 1 || again != plays+1 {
		t.Errorf("the TV was told %v", f.actions())
	}
}

// What's cast on speakers pauses for it too.
func TestCall_PausesASongOnSpeakers(t *testing.T) {
	r := newCastRooms(t, "kitchen")
	server := r.turnsCallsOn()
	r.rimokonCast("--speakers", "kitchen", r.song("song.mp3")).Want(0, "", "")
	r.playing(nil)
	server.Records(onZoom)
	r.until(object{"state": "paused"})
	r.waitLog("a call began: what played is paused")
	server.Records()
	r.until(object{"state": "playing"})
	r.waitLog("the call is over: what was paused for it plays on")
	r.tells("kitchen", "have song.mp3", "play", "pause", "play")
}

// What somebody does with the cast during the call is theirs, by whatever remote they do it: here with commands in
// a terminal, which the media keys' program doesn't hear of.
func TestCall_WhatSomebodyDidMeanwhileStays(t *testing.T) {
	for name, does := range map[string]func(*fixture){
		"another film, at the same place in the queue, and paused": func(f *fixture) {
			f.casts(f.video("other.mp4", nil, nil))
			f.rimokonCast("pause").Want(0, "", "")
		},
		"the same film again, and paused": func(f *fixture) {
			f.casts(f.Path("Videos/film.mp4"))
			f.rimokonCast("pause").Want(0, "", "")
		},
		"a pause of their own": func(f *fixture) { f.rimokonCast("pause").Want(0, "", "") },
	} {
		t.Run(name, func(t *testing.T) {
			f, server := callsOn(t)
			f.casts(f.video("film.mp4", nil, nil))
			server.Records(onZoom)
			f.until(object{"state": "paused"})
			f.waitLog("a call began: what played is paused")
			does(f)
			f.until(object{"state": "paused"})
			plays := f.timesTold("Play")
			server.Records()
			f.waitLog(leftAlone)
			time.Sleep(time.Second) // for a Play that would come all the same
			if st := f.status(); st["state"] != "paused" || f.timesTold("Play") != plays {
				t.Errorf("it's %s, and the TV was told %v", st["state"], f.actions())
			}
		})
	}
}
