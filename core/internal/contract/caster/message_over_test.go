//go:build linux || darwin

package caster

import (
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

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
	off    func()                     // somebody turns it off, and it still answers
	given  func() int                 // how many videos it was given
	sim    *lg.Sim                    // an LG itself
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
		if r := f.Rimokon("tv", "vol"); r.Code != 0 {
			t.Fatalf("pairing: %+v", r)
		}
		tv.fixture, tv.sim = f, sim
		tv.on = func() (string, string) { st := sim.State().DLNA; return st.URI, st.State }
		tv.theirs = func() { contract.PlaysTheirs(t, sim.Host()) }
		tv.slow = func(yes bool) { sim.HangStarts(map[bool]int{true: 1}[yes]) }
		tv.off = func() { must(t, sim.Set(object{"power": "Active Standby"})) }
		tv.given = func() (n int) {
			for _, action := range sim.State().DLNA.Actions {
				if action == "SetAVTransportURI" {
					n++
				}
			}
			return n
		}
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
			atOnce(t)
			tv := filmOn(t, kind)
			p := tv.showMessage()
			tv.theirs()
			theirs, _ := tv.on()
			tv.Rimokon("message", "--clear").Want(0, "", "")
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
				atOnce(t)
				tv := filmOn(t, kind)
				p := tv.showMessage()
				message, _ := tv.on()
				if phase == "held" {
					p.Signal(syscall.SIGINT)
				} else {
					tv.slow(true)
					tv.Rimokon("message", "--clear").Want(0, "", "")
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

// Ended as the TV is being given the message, which it then never gets: the film plays on all the same.
func TestMessageOverAFilmEndedBeforeTheTVHasIt(t *testing.T) {
	for _, how := range []string{"Ctrl-C", "--clear"} {
		t.Run(how, func(t *testing.T) {
			atOnce(t)
			tv := filmOn(t, "dlna")
			tv.drawsMessages()
			stopped, asked := make(chan struct{}), make(chan struct{})
			var first, then sync.Once
			answer := func() { then.Do(func() { close(asked) }) }
			t.Cleanup(answer)
			hook := func(action string) { // it takes its time over the Stop before the message
				switch action {
				case "Stop":
					first.Do(func() { close(stopped); <-asked })
				case "GetMediaInfo":
					select {
					case <-stopped:
						answer()
					default:
					}
				}
			}
			tv.fixture.onSOAP.Store(&hook)
			p := tv.Start("message", "--over", "--for", "1m", "Dinner")
			tv.Within(30*time.Second, "the message's turn", func() bool {
				select {
				case <-stopped:
					return true
				default:
					return p.Ended()
				}
			})
			if p.Ended() {
				t.Fatalf("%+v", p.Wait())
			}
			code := 0
			if how == "Ctrl-C" {
				code = -int(syscall.SIGINT)
				p.Signal(syscall.SIGINT)
			} else {
				tv.Rimokon("message", "--clear").Want(0, "", "")
			}
			if r := p.Wait(); r.Code != code || r.Out != "" || r.Err != "" {
				t.Errorf("%+v, not exit %d", r, code)
			}
			tv.goesOn()
		})
	}
}

// The TV goes away while the message is on it: the film stays paused at its place, and whoever ends the message
// is told so.
func TestMessageOverAFilmWhoseTVGoesAway(t *testing.T) {
	tv := filmOn(t, "dlna")
	p := tv.showMessage()
	must(t, tv.tv.Close())
	const says = "the TV doesn't say whether the message is still on it, so the film stays paused at its place. To play on: rimokon cast resume\n"
	if r := tv.Rimokon("message", "--clear"); r.Code != 1 || !strings.HasSuffix(r.Err, says) {
		t.Errorf("--clear: %+v", r)
	}
	if r := p.Wait(); r.Code != 1 || !strings.HasSuffix(r.Err, says) {
		t.Errorf("the message: %+v", r)
	}
	if st := tv.status(); st["state"] != "paused" || st["src"] != tv.film || !inRange(st["position"], 200, 220) {
		t.Errorf("the film isn't paused at its place: %v", st)
	}
}

// A TV that refuses to end the message keeps it, and the film stays paused. Both are said.
func TestMessageOverAFilmThatTheTVDoesntEnd(t *testing.T) {
	tv := filmOn(t, "dlna")
	p := tv.showMessage()
	tv.tv.IgnoreStop(true)
	const says = ": couldn't stop the message on the TV, so the film stays paused at its place. To play on: rimokon cast resume\n"
	if r := tv.Rimokon("message", "--clear"); r.Code != 1 || !strings.HasSuffix(r.Err, says) {
		t.Errorf("--clear: %+v", r)
	}
	if r := p.Wait(); r.Code != 1 || !strings.HasSuffix(r.Err, says) {
		t.Errorf("the message: %+v", r)
	}
	tv.tv.IgnoreStop(false)
	if st := tv.status(); st["state"] != "paused" || !inRange(st["position"], 200, 220) {
		t.Errorf("the film isn't paused at its place: %v", st)
	}
	tv.ok("resume")
	tv.goesOn()
}

// A film that's asked for ends the message and plays. The TV may not say whether the message is still on it, and that
// doesn't matter: the film comes in its place.
func TestAFilmThatsAskedForEndsTheMessage(t *testing.T) {
	for _, how := range []string{"play", "resume"} {
		t.Run(how, func(t *testing.T) {
			tv := filmOn(t, "dlna")
			ask := []string{"resume"}
			if how == "play" {
				tv.ok("stop")
				ask = []string{"play", tv.film}
			}
			p := tv.showMessage()
			tv.tv.Names(func(string) string { return "" })
			tv.ok(ask...)
			if r := p.Wait(); r.Code != 1 || !strings.Contains(r.Err, "the TV doesn't say whether the message is still on it") {
				t.Errorf("the message: %+v", r)
			}
			tv.tv.Names(nil)
			tv.goesOn()
		})
	}
}

// Nothing comes in the message's place after a stop. So the film is stopped, and whoever asked for that is told that the
// message may be left.
func TestStopWithAMessageThatMayStay(t *testing.T) {
	tv := filmOn(t, "dlna")
	p := tv.showMessage()
	tv.tv.Names(func(string) string { return "" })
	const says = ": the message may still be on the TV. If it is, end it with the TV's remote\n"
	if r := tv.Rimokon("cast", "stop"); r.Code != 1 || r.Out != "" || !strings.HasSuffix(r.Err, says) {
		t.Errorf("%+v", r)
	}
	if r := p.Wait(); r.Code != 1 {
		t.Errorf("the message: %+v", r)
	}
	tv.tv.Names(nil)
	if st := tv.status(); st["state"] != "stopped" {
		t.Errorf("the film isn't stopped: %v", st)
	}
	tv.ok("stop") // there's no message any more
	tv.ok("resume")
	tv.goesOn()
}

// Previous, with a message over a film that's further in, ends the message and begins that film at its start, as it does
// without one: also where there's another before it.
func TestPreviousWithAMessageOverAFilm(t *testing.T) {
	for _, before := range []bool{false, true} {
		t.Run(map[bool]string{false: "the first film", true: "the second film"}[before], func(t *testing.T) {
			tv := filmOn(t, "dlna")
			if before {
				tv.ok("add", tv.video("other.mp4", nil, nil))
				tv.ok("move", "2", "1")
			}
			p := tv.showMessage()
			tv.ok("prev")
			if r := p.Wait(); r.Code != 0 || r.Err != "" {
				t.Errorf("the message: %+v", r)
			}
			tv.until(object{"state": "playing", "waiting": false, "src": tv.film})
			if st := tv.status(); !inRange(st["position"], 0, 60) {
				t.Errorf("the film goes on at %v", st["position"])
			}
		})
	}
}

// Next at the queue's last film, with a message over it: there's nothing to go on to. So the message stays for its time, and
// the film waits under it.
func TestNextWithAMessageOverTheLastFilm(t *testing.T) {
	tv := filmOn(t, "dlna")
	p := tv.showMessage()
	message, _ := tv.on()
	tv.fails("there's nothing after this one in the queue", "next")
	if url, state := tv.on(); p.Ended() || url != message || state != "PLAYING" {
		t.Errorf("the message has ended: %s %s", url, state)
	}
	tv.Rimokon("message", "--clear").Want(0, "", "")
	if r := p.Wait(); r.Code != 0 || r.Err != "" {
		t.Errorf("the message: %+v", r)
	}
	tv.goesOn()
}

// With no film there, a stop that ends the message passes on how it ended: here the message has gone, and the TV doesn't
// open the input from before again.
func TestStopWithAMessageAndNoFilm(t *testing.T) {
	tv := filmOn(t, "lg")
	tv.ok("stop")
	p := tv.showMessage()
	must(t, tv.sim.Set(object{"errors": object{"ssap://system.launcher/launch": "500 Application error", "ssap://tv/switchInput": "500 Application error"}}))
	const says = ": couldn't restore the previous app or input\n"
	if r := tv.Rimokon("cast", "stop"); r.Code != 1 || r.Out != "" || !strings.HasSuffix(r.Err, says) {
		t.Errorf("%+v", r)
	}
	if r := p.Wait(); r.Code != 1 || !strings.HasSuffix(r.Err, says) {
		t.Errorf("the message: %+v", r)
	}
	if _, state := tv.on(); state == "PLAYING" {
		t.Error("the message is still on")
	}
}

// An LG that hangs over the message is given it once more, and the film after it. Neither turns on a TV that somebody
// has turned off meanwhile: the film stays paused at its place.
func TestMessageOverAFilmOnAnLGTurnedOffAsItHangs(t *testing.T) {
	tv := filmOn(t, "lg")
	tv.drawsMessages()
	tv.slow(true)
	p := tv.Start("message", "--over", "Dinner")
	tv.Within(30*time.Second, "the message on its way", func() bool { // it plays by what the TV has, not by what it says
		url, state := tv.on()
		return p.Ended() || state == "PLAYING" && !strings.HasSuffix(url, "/film.mp4")
	})
	given := tv.given()
	tv.off()
	if r := p.Wait(); r.Code != 3 || r.Out != "" || !strings.HasSuffix(r.Err, "the living TV is off, so the message wasn't shown. To turn it on: rimokon -t living on\n") {
		t.Errorf("%+v", r)
	}
	if st := tv.status(); st["state"] != "paused" || st["src"] != tv.film || !inRange(st["position"], 200, 220) || !strings.Contains(text(st["message"]), "turned off") {
		t.Errorf("the film isn't paused at its place: %v", st)
	}
	if _, state := tv.on(); tv.given() != given || state != "STOPPED" {
		t.Errorf("the TV was given %d videos more, and is %s", tv.given()-given, state)
	}
}

// A Cast device that refuses the message plays the film on: nobody else has put a video in its place.
func TestMessageOverAFilmThatACastDeviceRefuses(t *testing.T) {
	f, sim := newCastFixture(t)
	film := f.video("film.mp4", nil, nil)
	f.play(film)
	f.ok("seek", "200")
	f.Until("the film at 200", func() bool { return inRange(f.status()["position"], 200, 215) })
	f.drawsMessages()
	sim.Set(object{"refuse_loads": 1})
	if r := f.Rimokon("message", "--over", "Dinner"); r.Code != 1 || r.Out != "" || !strings.HasSuffix(r.Err, ": the TV didn't accept the message\n") {
		t.Errorf("%+v", r)
	}
	if st := f.until(object{"state": "playing", "src": film}); !inRange(st["position"], 200, 230) {
		t.Errorf("the film goes on at %v", st["position"])
	}
}
