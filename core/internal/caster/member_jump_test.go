package caster

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// A TV of a broadcast that takes no jump while it's paused, as a real LG, keeps it until it plays again, as the
// queue's does (paused_jump_test.go). The others go there at once (#782).

// at50 has these TVs play a film, and be 50 s into it. Those in still take no jump while they're paused.
func at50(t *testing.T, still string, tvs ...string) (w *wall, film string) {
	t.Helper()
	w, to := newWall(t, tvs...)
	return w, w.to50(to, still)
}

func (w *wall) to50(to *jsonv.Object, still string) (film string) {
	w.t.Helper()
	var names []string
	for name, c := range w.tvs {
		names, c.still = append(names, name), slices.Contains(strings.Fields(still), name)
	}
	film = w.film("a.mp4")
	w.plays(to, film)
	w.pass(graceLoad + time.Second)
	w.goesTo(50, names...)
	w.lookedAt(names...)
	return film
}

// rows waits until status has the TVs so: "a paused 200 waits", "b playing 200".
func (w *wall) rows(want ...string) {
	w.t.Helper()
	w.until(strings.Join(want, ", "), func() bool {
		var got []string
		now := w.Status()
		for _, x := range listed(now.as(w.now()).Get("group")) {
			o := jsonv.AsObject(x)
			line := fmt.Sprintf("%s %s %v", text(o.Get("name")), text(o.Get("state")), o.Get("position"))
			if o.Has("jump_waits") {
				line += " waits"
			}
			got = append(got, line)
		}
		return slices.Equal(got, want)
	})
}

// waitsAt is what all of it says, which is what the first of its TVs does: the place, and whether a jump waits there.
func (w *wall) waitsAt(at int, waiting bool) {
	w.t.Helper()
	now := w.Status()
	if st := now.as(w.now()); st.Get("position") != at || st.Has("jump_waits") != waiting || waiting && st.Get("jump_waits") != true {
		w.t.Errorf("status says %v, jump_waits %v; want %d, %t", st.Get("position"), st.Get("jump_waits"), at, waiting)
	}
}

// noted is what the last command says, though it did what it was told.
func (w *wall) noted(want string) {
	w.t.Helper()
	if note := w.Note(); note != want {
		w.t.Errorf("the command says %q, not %q", note, want)
	}
}

func TestTVsOfABroadcastKeepAJumpWhileTheyrePaused(t *testing.T) {
	w, _ := at50(t, "a c", "a lg", "b sony", "c lg")
	w.do("pause", nil)
	w.do("seek", nil, "200")
	w.noted("a, c can't jump while paused: the video goes on from 3:20 there when it plays again")
	w.rows("a paused 200 waits", "b paused 200", "c paused 200 waits")
	w.waitsAt(200, true)
	w.pass(graceSeek + time.Second)
	w.lookedAt("a", "b", "c")
	w.rows("a paused 200 waits", "b paused 200", "c paused 200 waits")
	for _, name := range []string{"a", "b", "c"} {
		w.told(name, "pause", "seek 200")
	}

	w.do("resume", nil)
	w.noted("")
	w.rows("a playing 200", "b playing 200", "c playing 200")
	w.waitsAt(200, false)
	w.lookedAt("a", "b", "c")
	w.told("a", "play", "seek 200")
	w.told("b", "play")
	w.told("c", "play", "seek 200")
}

// One that was paused at the TV itself keeps it, and makes it once the TV's own remote has it play on. One that
// plays and refuses it is the only one that's named.
func TestABroadcastNamesOnlyTheTVsThatRefuseAJumpForGood(t *testing.T) {
	w, _ := at50(t, "a", "a lg", "b sony", "c sony")
	w.put(func() { w.tvs["a"].say.state, w.tvs["b"].noSeeks = "PAUSED_PLAYBACK", true })
	var no refusal
	if err := w.Do("seek", []any{"200"}, nil); !errors.As(err, &no) || no != "b didn't take the jump" {
		t.Error("the command fails with", err)
	}
	w.noted("")
	w.rows("a paused 200 waits", "b playing 50", "c playing 200")
	w.put(func() { w.tvs["a"].say.state = "PLAYING" })
	w.rows("a playing 200", "b playing 50", "c playing 200")
}

// So much on or back is from the leader's place, where its jump waits. The start is a place as any other. A resync
// takes the others to where the leader goes, and one that waits to where the leader is.
func TestWhatTakesTheLeadersPlaceAsItsJumpWaits(t *testing.T) {
	w, _ := at50(t, "a", "a lg", "b sony")
	w.do("pause", nil)
	for _, jump := range []struct {
		words string
		to    int
	}{{"+30", 80}, {"+30", 110}, {"0", 0}, {"-10", 0}, {"200", 200}} {
		w.do("seek", nil, jump.words)
		w.rows(fmt.Sprintf("a paused %d waits", jump.to), fmt.Sprintf("b paused %d", jump.to))
	}
	w.told("a", "pause", "seek 80", "seek 110", "seek 0", "seek 0", "seek 200")
	w.told("b", "pause", "seek 80", "seek 110", "seek 0", "seek 0", "seek 200")
	w.Note() // the last jump's
	w.do("resync", nil)
	w.noted("a can't jump while paused: the video goes on from 3:20 there when it plays again")
	w.rows("a paused 200 waits", "b paused 200")
	w.told("a")
	w.told("b", "seek 200")
	w.do("seek", nil, "0")
	w.do("resume", nil)
	w.rows("a playing 0", "b playing 0")

	w, _ = at50(t, "b", "a sony", "b lg")
	w.put(func() { w.tvs["b"].say.state = "PAUSED_PLAYBACK" })
	w.do("seek", nil, "200")
	w.rows("a playing 200", "b paused 200 waits")
	w.waitsAt(200, false) // the leader is there
	w.goesTo(210, "a")
	w.pass(graceSeek)
	w.lookedAt("a")
	w.do("resync", nil)
	w.rows("a playing 210", "b paused 210 waits")
}

// A stop remembers where the leader was, not where it was to go: that's so for one on its own.
func TestABroadcastSavesNothingOfAJumpThatWaits(t *testing.T) {
	w, film := at50(t, "a", "a lg", "b sony")
	w.do("pause", nil)
	w.do("seek", nil, "200")
	w.slowToAnswer("a") // it hasn't stopped yet when the command has ended
	w.do("stop", nil)
	if at := w.positions.Saved(film); at != 50 {
		t.Error("it goes on from", at)
	}
	w.rows("a stopped 50", "b stopped 200")
	w.waitsAt(50, false)
}

// It may refuse it as it plays, too. It goes on from where it was then, and its row says so until the next command.
func TestATVOfABroadcastMayRefuseAJumpThatWaited(t *testing.T) {
	w, _ := at50(t, "a", "a lg", "b sony")
	w.do("pause", nil)
	w.do("seek", nil, "200")
	w.put(func() { w.tvs["a"].noSeeks, w.tvs["a"].told = true, nil })
	w.do("resume", nil)
	w.rows("a playing 50", "b playing 200")
	w.told("a", "play", "seek 200", "seek 200", "seek 200")
	if a, b := w.row("a").Get("message"), w.row("b").Get("message"); a != heldRefused || b != "" {
		t.Errorf("a says %q, b %q", a, b)
	}
	w.put(func() {
		if !slices.ContainsFunc(w.log, func(s string) bool {
			return strings.Contains(s, "a didn't take the jump to 3:20: it goes on from where it was")
		}) {
			t.Errorf("logged %q", w.log)
		}
	})
	w.do("pause", nil)
	if a := w.row("a").Get("message"); a != "" {
		t.Errorf("after a command, a says %q", a)
	}
}

// Paused again at the TV just as it's asked, it goes on waiting.
func TestATVOfABroadcastGoesOnWaitingThroughAnotherPause(t *testing.T) {
	w, _ := at50(t, "a", "a lg", "b sony")
	a := w.tvs["a"]
	w.put(func() { a.say.state = "PAUSED_PLAYBACK" })
	w.do("seek", nil, "200")
	w.rows("a paused 200 waits", "b playing 200")
	asked, looks := make(chan bool), 0
	w.put(func() { a.slow, a.say.state, looks = asked, "PLAYING", a.looks })
	w.until("a look that sees it play", func() (seen bool) {
		w.put(func() { seen = a.looks > looks })
		return seen
	})
	w.put(func() { a.say.state = "PAUSED_PLAYBACK" })
	close(asked)
	w.rows("a paused 200 waits", "b playing 200")
	w.put(func() { a.say.state = "PLAYING" })
	w.rows("a playing 200", "b playing 200")
}

// A TV takes a moment to pause, and may say meanwhile that it plays, or nothing that helps. It's the pause that
// was made here that counts, until the TV has had time for it.
func TestAPauseMadeHereCountsForAJumpInABroadcast(t *testing.T) {
	w, _ := at50(t, "", "a lg", "b sony")
	a := w.tvs["a"]
	w.do("pause", nil)
	w.put(func() { a.noSeeks, a.say.state, a.told = true, "TRANSITIONING", nil })
	w.do("seek", nil, "200")
	w.rows("a paused 200 waits", "b paused 200")
	w.put(func() { a.noSeeks, a.say.state = false, "PLAYING" })
	w.lookedAt("a")
	w.rows("a paused 200 waits", "b paused 200")
	w.told("a", "seek 200")
}

// rimokon cast status says it of each TV, and not of all of them.
func TestRimokonCastStatusSaysWhichTVsAJumpWaitsOn(t *testing.T) {
	w, _ := at50(t, "a", "a lg", "b sony")
	w.do("pause", nil)
	w.do("seek", nil, "200")
	now := w.Status()
	st, err := jsonv.LoadText([]byte(jsonv.Dumps(now.as(w.now()), true))) // as it comes from the service
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	(&command{stdout: &b}).printStatus(jsonv.AsObject(st))
	if want := `paused  3:20 / 10:00
  a  paused  3:20  (goes on from 3:20 when it plays again)  [leader]
  b  paused  3:20
▶  1. a.mp4
`; b.String() != want {
		t.Errorf("it prints\n%swant\n%s", &b, want)
	}
}

// A TV that's slower to answer a jump than the command waits has neither taken nor refused it. The command says
// nothing of it, least of all that it goes where the jump before this one was to.
func TestABroadcastSaysNothingOfAJumpThatIsntAnsweredYet(t *testing.T) {
	w, _ := at50(t, "a", "a lg", "b sony")
	a := w.tvs["a"]
	w.do("pause", nil)
	w.do("seek", nil, "200")
	w.noted("a can't jump while paused: the video goes on from 3:20 there when it plays again")
	slow := make(chan bool)
	w.put(func() { a.slow = slow })
	w.do("seek", nil, "300")
	w.noted("")
	close(slow)
	w.rows("a paused 300 waits", "b paused 300")
}
