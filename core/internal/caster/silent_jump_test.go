package caster

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	dlnasim "github.com/eyadsibai/rimokon/core/internal/sim/dlna"
)

// A paused TV that says nothing hasn't refused a jump: it may be off, or gone. So the command fails, as for one that
// plays, and no jump waits; one that waited already goes on waiting (#782).
func TestATVThatDoesntAnswerKeepsNoJump(t *testing.T) {
	k := newTable(t)
	tv := k.pausedAt(k.film("a.mp4"))
	silent := func() { tv.say, tv.noSeeks = looked{state: "?"}, 1 }
	silent()
	k.refused("seek", "200")
	if note := k.Note(); note != "" {
		t.Errorf("the command says %q", note)
	}
	k.waits("paused", 116, false)

	tv.say, tv.noSeeks = looked{state: "PAUSED_PLAYBACK"}, 0
	k.do("seek", nil, "200")
	k.Note()
	silent()
	k.refused("seek", "300")
	k.waits("paused", 200, true)
	tv.told = nil
	k.do("resume", nil)
	k.goesOn(tv)
	k.told(tv, "play", "seek 200")
}

// Nor does one wait on a TV that says it has stopped, or has no video any more: somebody stopped it there as it was
// paused, which status says only after some looks.
func TestNoJumpWaitsOnATVThatHasStopped(t *testing.T) {
	for _, state := range []string{"STOPPED", "NO_MEDIA_PRESENT"} {
		k := newTable(t)
		tv := k.pausedAt(k.film("a.mp4"))
		tv.say, tv.noSeeks = looked{state: state}, 1
		k.refused("seek", "200")
		k.waits("paused", 116, false)
		for range looksIdle {
			k.after(time.Second)
		}
		k.is("stopped", "Stopped on the TV")

		w, _ := at50(t, "", "a lg", "b sony")
		w.do("pause", nil)
		w.put(func() { w.tvs["a"].noSeeks, w.tvs["a"].say.state = true, state })
		w.refusedBy("a", "200")
	}
}

// hushed is a TV that doesn't answer a jump, when it's told not to, nor the look that follows. One that hangs is known
// to have said nothing to the jump, and takes for ever over that look.
type hushed struct {
	*couch
	is, asked atomic.Bool
	hangs     bool
	over      chan bool
}

func (h *hushed) silent() bool { return h.hangs && h.asked.Load() }
func (h *hushed) seek(to float64) bool {
	if h.is.Swap(false) {
		h.asked.Store(true)
		return false
	}
	return h.couch.seek(to)
}
func (h *hushed) look() looked {
	if !h.asked.Load() {
		return h.couch.look()
	}
	if h.hangs {
		<-h.over
	}
	h.asked.Store(false)
	return looked{state: "?"}
}

// hushedAt50 has a and b play a film, and be 50 s into it. a takes no jump while it's paused, and may be hushed.
func hushedAt50(t *testing.T, hangs bool) (*wall, *hushed) {
	t.Helper()
	w, to := newWall(t, "a lg", "b sony")
	a, open := &hushed{couch: w.tvs["a"], hangs: hangs, over: make(chan bool)}, w.finder.dlna
	t.Cleanup(func() { close(a.over) })
	w.finder.dlna = func(ctx context.Context, host string, port int) (screen, error) {
		s, err := open(ctx, host, port)
		if s == screen(a.couch) {
			s = a
		}
		return s, err
	}
	w.to50(to, "a")
	return w, a
}

// refusedBy is a jump that the command says this TV alone didn't take.
func (w *wall) refusedBy(name, to string) {
	w.t.Helper()
	var no refusal
	if err := w.Do("seek", []any{to}, nil); !errors.As(err, &no) || string(no) != name+" didn't take the jump" {
		w.t.Errorf("seek %s: the command fails with %v", to, err)
	}
	w.noted("")
}

// A broadcast's command names one as a TV that didn't take the jump.
func TestATVOfABroadcastThatDoesntAnswerKeepsNoJump(t *testing.T) {
	w, a := hushedAt50(t, false)
	w.do("pause", nil)
	a.is.Store(true)
	w.refusedBy("a", "200")
	w.rows("a paused 50", "b paused 200")

	w.do("seek", nil, "200")
	w.noted("a can't jump while paused: the video goes on from 3:20 there when it plays again")
	a.is.Store(true)
	w.refusedBy("a", "300")
	w.rows("a paused 200 waits", "b paused 300")
}

// One that hangs takes all the time there is to say nothing to a jump. It isn't asked then whether it's paused: that
// took longer than the command waits, which ended with 0 and didn't name it.
func TestATVThatHangsIsNamedInTime(t *testing.T) {
	for _, paused := range []bool{false, true} {
		w, a := hushedAt50(t, true)
		if paused {
			w.do("pause", nil)
		}
		a.is.Store(true)
		w.refusedBy("a", "200")
	}
}

// An error is a TV's answer to a jump. One that hangs up gave none, as one that's gone.
func TestWhetherADLNATVAnsweredAJump(t *testing.T) {
	hangsUp := false
	sim, err := dlnasim.Start(dlnasim.Options{AfterSOAP: func(action, _ string) {
		if hangsUp && action == "Seek" {
			panic(http.ErrAbortHandler)
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer sim.Close()
	p, err := dlna.FindPlayer(t.Context(), sim.Host(), 0)
	if err != nil {
		t.Fatal(err)
	}
	sim.Do("SetAVTransportURI", "<CurrentURI>a film</CurrentURI>")
	sim.Do("Play", "")
	s := &dlnaScreen{p: p}
	sim.Fails("Seek")
	if s.seek(20) || silent(s) {
		t.Error("it answered with an error, and counts as silent")
	}
	sim.Fails("")
	hangsUp = true
	if s.seek(20) || !silent(s) {
		t.Error("it hung up, and doesn't count as silent")
	}
	hangsUp = false
	if !s.seek(20) || silent(s) {
		t.Error("it took a jump, and counts as silent")
	}
}

// mum is a TV that hangs over every jump.
type mum struct{ *stage }

func (mum) silent() bool { return true }

// One that hangs over the jump that waited, as it plays on, isn't told again. Each time that it doesn't answer takes
// 10 s, and a stop, say, comes after them all.
func TestATVThatHangsAsItPlaysOnIsToldOnce(t *testing.T) {
	k := newTable(t)
	tv := k.pausedAt(k.film("a.mp4"))
	k.do("seek", nil, "200")
	k.do("resume", nil)
	tv.told, tv.noSeeks, tv.say = nil, 3, looked{state: "PLAYING"}
	k.tv.screen = mum{tv}
	k.after(time.Second)
	k.told(tv, "seek 200")
	k.is("playing", heldRefused)
	if st := k.Status(); st.State.Has("jump_waits") {
		t.Error("it still waits")
	}

	w, a := hushedAt50(t, true)
	w.do("pause", nil)
	w.do("seek", nil, "200")
	w.told("a", "pause", "seek 200")
	a.is.Store(true)
	w.do("resume", nil)
	w.rows("a playing 50", "b playing 200")
	w.told("a", "play")
	if says := w.row("a").Get("message"); says != heldRefused {
		t.Errorf("a says %q", says)
	}
}
