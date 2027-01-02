//go:build linux || darwin

package caster

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/message"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

func (f *fixture) drawsMessages() {
	f.t.Helper()
	ff, err := message.FFmpeg(context.Background())
	contract.Need(f.t, err == nil, "message needs FFmpeg")
	f.Stub("ffmpeg", "exec "+textfmt.ShellQuote(ff)+` "$@"`)
}

func (f *fixture) showMessage() *contract.Process {
	f.t.Helper()
	f.drawsMessages()
	p := f.Start("message", "--over", "--for", "1m", "Dinner")
	f.Within(25*time.Second, "message", func() bool { return p.Ended() || strings.Contains(p.Out(), "Showing message") })
	if p.Ended() {
		f.t.Fatalf("message did not start: %+v", p.Wait())
	}
	return p
}

func TestMessageOverFilm(t *testing.T) {
	for _, which := range []string{"resume", "failed resume", "stopped meanwhile", "already paused"} {
		t.Run(which, func(t *testing.T) {
			atOnce(t)
			f := newFixture(t)
			film := f.video("film.mp4", nil, nil)
			f.play(film)
			f.ok("seek", "200")
			f.Until("film at 200", func() bool { return inRange(f.tv.State().Position, 200, 215) })
			if which == "already paused" {
				f.ok("pause")
			}
			before := f.tv.State()
			if r := f.Rimokon("message", "Dinner"); r.Code != 1 || !strings.Contains(r.Err, "--over") || f.tv.State().URI != before.URI || f.tv.State().State != before.State {
				t.Errorf("active film not protected: %+v", r)
			}
			p := f.showMessage()
			st := f.status()
			if st["state"] != "paused" || st["src"] != film || !inRange(st["position"], 200, 220) || f.tv.State().URI == before.URI {
				t.Fatalf("film lost its place: %v", st)
			}
			if which == "failed resume" {
				must(t, os.Remove(film))
			}
			if which == "stopped meanwhile" {
				f.ok("stop")
			}
			f.Rimokon("message", "--clear").Want(0, "", "")
			r := p.Wait()
			if which == "failed resume" {
				if r.Code != 1 || !strings.Contains(r.Err, "paused") || !strings.Contains(r.Err, "resume") {
					t.Errorf("missing resume error: %+v", r)
				}
			} else if r.Code != 0 {
				t.Fatalf("message: %+v", r)
			}
			switch which {
			case "failed resume", "already paused":
				st = f.status()
				if st["state"] != "paused" || !inRange(st["position"], 200, 220) {
					t.Fatalf("not paused at saved place: %v", st)
				}
			case "stopped meanwhile":
				equal(t, f.status()["state"], "stopped")
			default:
				st = f.until(object{"state": "playing", "src": film})
				if !inRange(st["position"], 200, 220) || !inRange(f.tv.State().Position, 200, 220) {
					t.Fatalf("resumed at %v, receiver at %v", st["position"], f.tv.State().Position)
				}
			}
		})
	}
}

// A TV that refuses the message plays the film on: nobody else has put a video in its place.
func TestMessageRefusedOverFilm(t *testing.T) {
	f, sim, _ := lgJustOn(t, 0)
	film := f.video("film.mp4", nil, nil)
	f.play(film)
	f.ok("seek", "200")
	f.Until("film at 200", func() bool { return inRange(f.status()["position"], 200, 215) })
	f.drawsMessages()
	sim.FailLoads(3, lg.PlayRefused) // as often as it's offered the message
	if r := f.Rimokon("message", "--over", "Dinner"); r.Code != 1 || !strings.Contains(r.Err, "the TV didn't accept the message (HTTP 500, UPnP error 701)") {
		t.Errorf("message: %+v", r)
	}
	if st := f.until(object{"state": "playing", "src": film}); !inRange(st["position"], 200, 230) {
		t.Errorf("the film goes on at %v", st["position"])
	}
}

func TestMessageRefusesBroadcast(t *testing.T) {
	f := newFixture(t, "living", "bedroom")
	f.ok("play", f.video("film.mp4", nil, nil), "--to", "living,bedroom")
	f.groupStates(object{"living": "playing", "bedroom": "playing"})
	for _, args := range [][]string{{"message", "Dinner"}, {"message", "--over", "Dinner"}} {
		r := f.Rimokon(args...)
		if r.Code != 1 || !strings.Contains(r.Err, "broadcast") {
			t.Errorf("expected broadcast refusal: %+v", r)
		}
	}
	for name, tv := range f.tvs {
		if tv.State().State != "PLAYING" {
			t.Errorf("interrupted %s", name)
		}
	}
}

func TestMessageDoesNotResumeAReplacementItem(t *testing.T) {
	f := newFixture(t)
	files := f.three()
	f.play(files...)
	f.ok("seek", "200")
	f.Until("seek", func() bool { return inRange(f.tv.State().Position, 200, 220) })
	p := f.showMessage()
	f.ok("next")
	f.Rimokon("message", "--clear").Want(0, "", "")
	if r := p.Wait(); r.Code != 0 {
		t.Fatalf("changed item: %+v", r)
	}
	st := f.until(object{"title": "b.mp4", "state": "playing"})
	if num(st["position"]) > 30 {
		t.Fatalf("new item inherited the film position: %v", st["position"])
	}
}

func TestMessageOverChromecastFilm(t *testing.T) {
	f, tv := newCastFixture(t)
	film := f.video("film.mp4", nil, nil)
	f.play(film)
	f.ok("seek", "150")
	f.Until("cast film sought", func() bool { return inRange(f.status()["position"], 150, 165) })
	p := f.showMessage()
	equal(t, f.status()["state"], "paused")
	f.Rimokon("message", "--clear").Want(0, "", "")
	if r := p.Wait(); r.Code != 0 {
		t.Fatalf("message failed: %+v", r)
	}
	f.until(object{"state": "playing", "src": film})
	loads := deviceLoads(tv)
	if len(loads) != 3 || !inRange(obj(loads[2])["currentTime"], 150, 175) {
		t.Fatalf("expected a message between two loads of the film and a resume near 150s, got %d loads", len(loads))
	}
}

func TestMessageReleasesThePortWhenAnIdleCasterStarts(t *testing.T) {
	f := newFixture(t)
	film := f.video("film.mp4", nil, nil)
	f.play(film)
	f.ok("stop")
	p := f.showMessage()
	f.ok("play", film)
	f.Within(12*time.Second, "new film", func() bool { st := f.status(); return st["state"] == "playing" && p.Ended() || st["state"] == "error" })
	if !p.Ended() {
		f.Rimokon("message", "--clear")
		t.Fatalf("message held the port: %v", f.status()["state"])
	}
	if r := p.Wait(); r.Code != 0 || f.status()["state"] != "playing" || f.tv.State().State != "PLAYING" {
		t.Fatalf("message displaced the new film: %+v, %v", r, f.status()["state"])
	}
}

// A TV that's off isn't turned on for a message, and the film that the caster still has on it isn't paused
// for one that never comes.
func TestMessageOverAFilmOnACastTVThatsOff(t *testing.T) {
	f, tv := newCastFixture(t)
	film := f.video("film.mp4", nil, nil)
	f.play(film)
	tv.Set(object{"standby": true})
	r := f.Rimokon("message", "--over", "Dinner")
	if r.Code != 3 || r.Out != "" || !strings.HasSuffix(r.Err, "the kitchen TV is off, so the message wasn't shown. Turn it on with its own remote.\n") {
		t.Errorf("%+v", r)
	}
	if sent := mediaMessageTypes(tv); deviceState(tv)["standby"] != true || len(deviceLoads(tv)) != 1 || slices.Contains(sent, "PAUSE") {
		t.Errorf("the TV was sent %q; standby %v", sent, deviceState(tv)["standby"])
	}
	if st := f.status(); st["state"] != "playing" || st["src"] != film {
		t.Errorf("the film: %v", st)
	}
}

// Somebody turned the TV off while the message was on it. The film would turn it on again, so it stays
// paused at its place until it's asked for.
func TestMessageOverAFilmLeavesACastTVOff(t *testing.T) {
	for _, paused := range []bool{false, true} {
		t.Run(map[bool]string{false: "playing", true: "already paused"}[paused], func(t *testing.T) {
			atOnce(t)
			f, tv := newCastFixture(t)
			film := f.video("film.mp4", nil, nil)
			f.play(film)
			f.ok("seek", "150")
			f.Until("cast film sought", func() bool { return inRange(f.status()["position"], 150, 165) })
			if paused {
				f.ok("pause")
			}
			p := f.showMessage()
			tv.Set(object{"standby": true})
			f.Rimokon("message", "--clear").Want(0, "", "")
			r := p.Wait()
			if paused && (r.Code != 0 || r.Err != "") {
				t.Errorf("nothing was to go on: %+v", r)
			}
			if !paused && (r.Code != 1 || !strings.HasSuffix(r.Err, "the TV or its picture was turned off, so the film stays paused at its place. To play on: rimokon cast resume\n")) {
				t.Errorf("the film doesn't play on, and that isn't said: %+v", r)
			}
			if st := deviceState(tv); st["standby"] != true || len(deviceLoads(tv)) != 2 || obj(st["media"]) != nil {
				t.Errorf("the TV was turned on again: standby %v, %d loads, %v", st["standby"], len(deviceLoads(tv)), st["media"])
			}
			if st := f.status(); st["state"] != "paused" || st["src"] != film || !inRange(st["position"], 150, 170) {
				t.Errorf("the film isn't paused at its place: %v", st)
			}
			// Asked for, it turns the TV on
			f.ok("resume")
			f.until(object{"state": "playing", "src": film})
			if loads := deviceLoads(tv); len(loads) != 3 || !inRange(obj(loads[2])["currentTime"], 150, 170) || deviceState(tv)["standby"] == true {
				t.Errorf("cast resume: %v", loads)
			}
		})
	}
}

// However far the film's return has got when somebody turns the TV off, it isn't turned on again.
func TestMessageFilmReturnsOnlyToATVThatsOn(t *testing.T) {
	f, tv := newCastFixture(t)
	film := f.video("film.mp4", nil, nil)
	f.play(film)
	f.ok("seek", "150")
	f.Until("cast film sought", func() bool { return inRange(f.status()["position"], 150, 165) })
	for n := 1; ; n++ {
		if n > 12 {
			t.Fatal("the film never came back")
		}
		p := f.showMessage()
		before := len(deviceLoads(tv))
		tv.Set(object{"standby_after": n}) // once it has said n more times that it's on
		f.Rimokon("message", "--clear").Want(0, "", "")
		r := p.Wait()
		tv.Set(object{"standby_after": 0})
		if len(deviceLoads(tv)) > before {
			if r.Code != 0 {
				t.Errorf("the film plays on: %+v", r)
			}
			if n == 1 {
				t.Error("the TV wasn't asked again just before the film")
			}
			break
		}
		if r.Code != 1 || !strings.Contains(r.Err, "paused at its place") || deviceState(tv)["standby"] != true {
			t.Errorf("turned off after %d answers: %+v, standby %v", n, r, deviceState(tv)["standby"])
		}
		f.until(object{"state": "paused", "src": film})
		tv.Set(object{"standby": false})
		f.ok("resume")
		f.until(object{"state": "playing", "src": film})
	}
}
