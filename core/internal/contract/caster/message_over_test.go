//go:build linux || darwin

package caster

import (
	"strings"
	"syscall"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// filmTV is a TV with a film from Rimokon on it, at 200 seconds or a little further.
type filmTV struct {
	*fixture
	film   string
	on     func() (url, state string) // what it has
	theirs func()                     // somebody else plays a video on it
	slow   func(yes bool)             // it takes its time over a video it's sent
}

// filmOn has each kind of way to a TV: an LG says which app is in front, and a Cast device whose video is on.
func filmOn(t *testing.T, kind string) *filmTV {
	t.Helper()
	tv := &filmTV{}
	switch kind {
	case "dlna":
		f := newFixture(t)
		tv.fixture = f
		tv.on = func() (string, string) { st := f.tv.State(); return st.URI, st.State }
		tv.theirs = func() { contract.PlaysTheirs(t, f.tv.Host()) }
		tv.slow = func(yes bool) { f.tv.SaysLoading(map[bool]string{true: "TRANSITIONING"}[yes]) }
	case "lg":
		f := bareFixture(t)
		sim, err := lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...), DLNA: true})
		must(t, err)
		t.Cleanup(func() { must(t, sim.Close()) })
		f.configure(tvConfig{"living", "lg", sim.Host()})
		t.Cleanup(f.end)
		must(t, sim.Set(object{"app": "com.webos.app.hdmi1"}))
		if r := f.Beam("tv", "vol"); r.Code != 0 {
			t.Fatalf("pairing: %+v", r)
		}
		tv.fixture = f
		tv.on = func() (string, string) { st := sim.State().DLNA; return st.URI, st.State }
		tv.theirs = func() { contract.PlaysTheirs(t, sim.Host()) }
	case "chromecast":
		f, sim := newCastFixture(t)
		tv.fixture = f
		tv.on = func() (string, string) {
			media := obj(deviceState(sim)["media"])
			return text(media["content"]), text(media["state"])
		}
		tv.theirs = func() { sim.Set(object{"foreign": "load"}) }
		tv.slow = func(yes bool) { sim.Set(object{"hold_load_reply": yes}) }
	}
	tv.film = tv.video("film.mp4", nil, nil)
	tv.play(tv.film)
	tv.ok("seek", "200")
	tv.Until("the film at 200", func() bool { return inRange(tv.status()["position"], 200, 215) })
	return tv
}

// goesOn says whether the film plays on from where the message found it.
func (tv *filmTV) goesOn() {
	tv.t.Helper()
	st := tv.until(object{"state": "playing", "src": tv.film})
	if url, state := tv.on(); !inRange(st["position"], 200, 230) || !strings.HasSuffix(url, "/film.mp4") || state != "PLAYING" {
		tv.t.Errorf("the film is at %v; on the TV: %s %s", st["position"], url, state)
	}
}

// What somebody else has sent over the message plays on. The film stays paused at its place, and comes back
// when it's asked for.
func TestMessageOverAFilmLeavesAnothersVideoAlone(t *testing.T) {
	for _, kind := range []string{"dlna", "lg", "chromecast"} {
		t.Run(kind, func(t *testing.T) {
			tv := filmOn(t, kind)
			p := tv.showMessage()
			tv.theirs()
			theirs, _ := tv.on()
			tv.Beam("message", "--clear").Want(0, "", "")
			if r := p.Wait(); r.Code != 0 || r.Err != "" {
				t.Errorf("%+v", r)
			}
			if st := tv.status(); st["state"] != "paused" || st["src"] != tv.film || !inRange(st["position"], 200, 220) {
				t.Errorf("the film isn't paused at its place: %v", st)
			}
			if url, state := tv.on(); url != theirs || state != "PLAYING" || strings.HasSuffix(url, "/film.mp4") {
				t.Errorf("theirs isn't left alone: %s %s, not %s", url, state, theirs)
			}
			tv.ok("resume")
			tv.goesOn()
		})
	}
}

// Ctrl-C ends the message, and the film plays on by itself: also when the command was only waiting for it.
func TestMessageOverAFilmInterrupted(t *testing.T) {
	for _, kind := range []string{"dlna", "chromecast"} {
		for _, phase := range []string{"held", "being started again"} {
			t.Run(kind+" "+phase, func(t *testing.T) {
				tv := filmOn(t, kind)
				p := tv.showMessage()
				message, _ := tv.on()
				if phase == "held" {
					p.Signal(syscall.SIGINT)
				} else {
					tv.slow(true)
					tv.Beam("message", "--clear").Want(0, "", "")
					tv.Until("the film on its way", func() bool {
						url, _ := tv.on()
						return p.Ended() || url != message && strings.HasSuffix(url, "/film.mp4")
					})
					if p.Ended() {
						t.Fatalf("it didn't wait for the film: %+v", p.Wait())
					}
					p.Signal(syscall.SIGINT)
					tv.slow(false)
				}
				if r := p.Wait(); r.Code != -int(syscall.SIGINT) || r.Err != "" {
					t.Errorf("%+v", r)
				}
				tv.goesOn()
			})
		}
	}
}
