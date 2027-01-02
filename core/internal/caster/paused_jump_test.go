package caster

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// A real LG takes no jump while it's paused (#782): it's kept, shown as one that waits, and made once the
// video goes on.

// pausedAt has a TV that takes no jump while it's paused play these, and paused with the first at 1:56.
func (k *table) pausedAt(films ...string) *stage {
	k.t.Helper()
	tv := k.plays(on("192.0.2.1"), films...)
	tv.at, tv.length, tv.still = 116, 600, true
	k.after(graceLoad)
	k.do("pause", nil)
	k.after(graceSeek + time.Second)
	k.is("paused", "")
	tv.told = nil
	return tv
}

// waits is what status says of a jump that waits to go there, or doesn't (waiting false).
func (k *table) waits(state string, at int, waiting bool) {
	k.t.Helper()
	st := k.Status()
	said := st.as(k.clock)
	if said.Get("state") != state || said.Get("position") != at || said.Has("jump_waits") != waiting || waiting && said.Get("jump_waits") != true {
		k.t.Errorf("status says %v at %v, jump_waits %v; want %s at %d, %t", said.Get("state"), said.Get("position"), said.Get("jump_waits"), state, at, waiting)
	}
}

// goesOn is a TV that goes on after a pause as a real LG does: paused still, then loading, then playing.
func (k *table) goesOn(tv *stage) {
	k.t.Helper()
	for _, state := range []string{"PAUSED_PLAYBACK", "TRANSITIONING", "PLAYING"} {
		tv.say = looked{state: state}
		k.after(400 * time.Millisecond)
	}
}

// Whoever paused it, and however long ago, the jump waits; and whoever has it go on, it's made then, once.
func TestAJumpWaitsWhileTheTVIsPaused(t *testing.T) {
	for _, paused := range []struct {
		how   string
		pause func(k *table, tv *stage)
		state string // as status has it when the jump is asked for
	}{
		{"from here", func(k *table, _ *stage) { k.do("pause", nil); k.after(graceSeek + time.Second) }, "paused"},
		{"from here, a second ago", func(k *table, _ *stage) { k.do("pause", nil); k.after(time.Second) }, "paused"},
		{"at the TV", func(k *table, tv *stage) { tv.say.state = "PAUSED_PLAYBACK"; k.after(time.Second) }, "paused"},
		{"at the TV, and it wasn't looked at since", func(_ *table, tv *stage) { tv.say.state = "PAUSED_PLAYBACK" }, "playing"},
	} {
		for _, resumed := range []string{"from here", "at the TV"} {
			t.Run("paused "+paused.how+", resumed "+resumed, func(t *testing.T) {
				k := newTable(t)
				a := k.film("a.mp4")
				tv := k.plays(on("192.0.2.1"), a)
				tv.at, tv.length, tv.still = 116, 600, true
				k.after(graceLoad)
				paused.pause(k, tv)
				tv.told = nil

				k.do("seek", nil, "200")
				if note := k.Note(); note != "the TV takes no jump while it's paused: the video goes on from 3:20 when it plays again" {
					t.Errorf("the command says %q", note)
				}
				k.told(tv, "seek 200")
				k.waits(paused.state, 200, true)
				for range 6 {
					k.after(time.Second)
					k.waits("paused", 200, true)
				}
				k.told(tv)
				if k.message != "" {
					t.Errorf("status says %q", k.message)
				}

				if resumed == "from here" {
					k.do("resume", nil)
					k.waits("playing", 200, true)
					k.goesOn(tv)
					k.told(tv, "play", "seek 200")
				} else {
					tv.say = looked{state: "PLAYING"}
					k.after(time.Second)
					k.told(tv, "seek 200")
				}
				k.waits("playing", 200, false)
				for range 10 { // and status follows it there
					tv.at++
					k.after(time.Second)
				}
				k.told(tv)
				if got, _ := k.Status().State.Get("position").(int); got < 209 || got > 211 {
					t.Errorf("10 s later status is at %d, the TV at %v", got, tv.at)
				}
			})
		}
	}
}

// Another jump takes the place of one that waits: so much on or back goes from there, as that's what is
// shown, and prev goes to the start before it goes to the video before. Each is asked of the TV first.
func TestAnotherJumpReplacesOneThatWaits(t *testing.T) {
	k := newTable(t)
	tv := k.pausedAt(k.film("z.mp4"), k.film("a.mp4"))
	k.do("next", nil)
	k.settle()
	k.begins(tv)
	tv.at, tv.length = 116, 600
	k.after(graceLoad)
	k.do("pause", nil)
	k.after(graceSeek + time.Second)
	tv.told = nil
	for _, jump := range []struct {
		words []string
		to    int
	}{{[]string{"seek", "+30"}, 146}, {[]string{"seek", "+30"}, 176}, {[]string{"seek", "-10"}, 166}, {[]string{"seek", "400"}, 400}, {[]string{"seek", "+500"}, 597}, {[]string{"prev"}, 0}} {
		k.do(jump.words[0], nil, jump.words[1:]...)
		k.waits("paused", jump.to, true)
		k.after(time.Second)
		k.waits("paused", jump.to, true)
	}
	k.told(tv, "seek 146", "seek 176", "seek 166", "seek 400", "seek 597", "seek 0")
	k.do("resume", nil)
	tv.say, tv.noSeeks = looked{state: "TRANSITIONING"}, 2 // it takes none as it goes on, either
	k.do("seek", nil, "+20")
	k.waits("playing", 20, true)
	k.do("prev", nil)
	k.goesOn(tv)
	k.told(tv, "play", "seek 20", "seek 0", "seek 0")
	k.waits("playing", 0, false)

	tv.at = 300
	k.after(graceSeek + time.Second)
	k.do("pause", nil)
	k.do("prev", nil)
	k.waits("paused", 0, true)
	k.do("prev", nil) // it's at its start already, as far as anybody can see
	if k.index != 0 || k.state != "preparing" {
		t.Errorf("prev at the start: video %d, %s", k.index, k.state)
	}
}

// A TV that takes the next one, paused as it is, has no jump left to make.
func TestAJumpThatIsTakenReplacesOneThatWaits(t *testing.T) {
	k := newTable(t)
	tv := k.pausedAt(k.film("a.mp4"))
	k.do("seek", nil, "200")
	tv.still = false
	k.do("seek", nil, "+30")
	k.Note()
	k.waits("paused", 230, false)
	k.do("resume", nil)
	k.goesOn(tv)
	k.told(tv, "seek 200", "seek 230", "play")
}

// A stop, or another video, or the same one from its start, and there's no jump left to make.
func TestWhatForgetsAJumpThatWaits(t *testing.T) {
	for _, words := range [][]string{{"stop"}, {"next"}, {"jump", "2"}, {"restart"}, {"remove", "1"}, {"clear"}, {"play", "c.mp4"}} {
		t.Run(words[0], func(t *testing.T) {
			k := newTable(t)
			tv := k.pausedAt(k.film("a.mp4"), k.film("b.mp4"))
			k.do("seek", nil, "200")
			if words[0] == "play" {
				words[1] = k.film(words[1])
			}
			k.do(words[0], nil, words[1:]...)
			if st := k.Status().State; st.Has("jump_waits") {
				t.Errorf("status still says that it waits: %s", jsonv.Dumps(st, true))
			}
			if words[0] == "clear" {
				return
			}
			if words[0] == "stop" {
				k.do("jump", nil, "2")
			}
			k.settle()
			tv.told = nil
			tv.say = looked{state: "PLAYING"}
			for range 12 {
				k.after(time.Second)
			}
			k.is("playing", "")
			k.told(tv)
		})
	}
}

// Nothing of a jump that waits is saved to go on from, until the TV has made it. It's the same for one that
// waits until a video has started.
func TestAJumpThatWaitsIsntSaved(t *testing.T) {
	for _, state := range []string{"starting", "paused"} {
		for _, made := range []bool{false, true} {
			k := newTable(t)
			a := k.film("a.mp4")
			k.positions.Remember(a, 100, 600)
			var tv *stage
			if state == "paused" {
				tv = k.pausedAt(a)
			} else {
				k.do("play", on("192.0.2.1"), a)
				k.settle()
				tv = k.tvs["192.0.2.1"]
				tv.length = 600
				k.is("starting", "Starting on the TV…")
			}
			k.do("seek", nil, "300")
			if made {
				if state == "paused" {
					k.do("resume", nil)
				}
				k.goesOn(tv)
			}
			k.do("stop", nil)
			want := map[string]int{"starting": 100, "paused": 116}[state] // what was saved, and where the TV was paused
			if made {
				want = 300
			}
			if at := k.positions.Saved(a); at != want {
				t.Errorf("%s, made %t: it goes on from %v, not %d", state, made, at, want)
			}
		}
	}
}

// The TV may refuse it as it plays, too. It's asked three times, as for one that waited until a video had
// started, and status says so until the next command, and goes by the TV.
func TestAJumpThatWaitedMayBeRefused(t *testing.T) {
	for _, resumed := range []string{"from here", "at the TV"} {
		k := newTable(t)
		a := k.film("a.mp4")
		tv := k.pausedAt(a)
		k.do("seek", nil, "200")
		tv.told, tv.noSeeks = nil, 3
		if resumed == "from here" {
			k.do("resume", nil)
			k.goesOn(tv)
			k.told(tv, "play", "seek 200", "seek 200", "seek 200")
		} else {
			tv.say = looked{state: "PLAYING"}
			k.after(time.Second)
			k.told(tv, "seek 200", "seek 200", "seek 200")
		}
		k.is("playing", heldRefused)
		tv.at = 120 // it played on meanwhile
		for range 8 {
			k.after(time.Second)
			tv.at++
			k.is("playing", heldRefused)
			if st := k.Status(); st.State.Has("jump_waits") {
				t.Errorf("resumed %s: it still waits", resumed)
			} else if at, _ := st.State.Get("position").(int); at < int(tv.at)-2 || at > int(tv.at)+1 {
				t.Errorf("resumed %s: status is at %d, the TV at %v", resumed, at, tv.at)
			}
		}
		if !slices.ContainsFunc(k.lines, func(s string) bool {
			return strings.Contains(s, "didn't take the jump to 3:20: it goes on from where it was")
		}) {
			t.Errorf("logged %q", k.lines)
		}
		k.do("stop", nil)
		if at := k.positions.Saved(a); at != 127 {
			t.Errorf("resumed %s: it goes on from %v", resumed, at)
		}
	}
}

// Paused again before the TV has made it, it goes on waiting: paused here, or at the TV as it's asked.
func TestAJumpGoesOnWaitingThroughAnotherPause(t *testing.T) {
	t.Run("from here", func(t *testing.T) {
		k := newTable(t)
		tv := k.pausedAt(k.film("a.mp4"))
		k.do("seek", nil, "200")
		k.do("resume", nil)
		k.do("pause", nil)
		tv.say = looked{state: "PLAYING"} // from the resume: it has yet to pause
		k.after(time.Second)
		k.waits("paused", 200, true)
		tv.say = looked{state: "PAUSED_PLAYBACK"}
		k.after(graceSeek)
		k.waits("paused", 200, true)
		k.told(tv, "seek 200", "play", "pause")
		k.do("resume", nil)
		k.goesOn(tv)
		k.waits("playing", 200, false)
	})
	t.Run("at the TV", func(t *testing.T) {
		k := newTable(t)
		tv := k.pausedAt(k.film("a.mp4"))
		k.do("seek", nil, "200")
		k.do("resume", nil)
		k.tv.screen = &pausesAgain{stage: tv}
		tv.say = looked{state: "PLAYING"}
		k.after(time.Second)
		k.tv.screen = tv
		k.waits("playing", 200, true)
		k.is("playing", "")
		k.after(graceSeek)
		k.waits("paused", 200, true)
		tv.say = looked{state: "PLAYING"}
		k.after(time.Second)
		k.waits("playing", 200, false)
	})
}

// pausesAgain is a TV whose own remote pauses it just as it's told to jump.
type pausesAgain struct{ *stage }

func (s *pausesAgain) seek(to float64) bool {
	s.say.state = "PAUSED_PLAYBACK"
	return s.stage.seek(to)
}

// A jump onward that waited never ends before where the video was, as none does that a TV takes at once (#781).
func TestAJumpOnwardThatWaitedDoesntGoBack(t *testing.T) {
	k := newTable(t)
	tv := k.pausedAt(k.film("a.mp4"))
	k.do("seek", nil, "+5")
	k.do("resume", nil)
	tv.say = looked{state: "PLAYING"}
	k.after(time.Second)
	tv.at = 111 // the keyframe before
	k.after(time.Second)
	tv.at = 112
	k.after(time.Second)
	k.told(tv, "seek 121", "play", "seek 121", "seek 131")
}

// A film that a message came over goes on from where a jump had it go, whether or not it goes on by itself.
// Stopped meanwhile, it's the place where the TV had it that stays.
func TestAMessageKeepsAJumpThatWaits(t *testing.T) {
	for _, then := range []string{"resumed", "stopped", "goes on by itself", "can't go on by itself, and is resumed"} {
		t.Run(then, func(t *testing.T) {
			k := newTable(t)
			a := k.film("a.mp4")
			tv := k.pausedAt(a)
			k.do("seek", nil, "200")
			itself := strings.Contains(then, "by itself")
			if itself {
				k.do("resume", nil) // and the message comes before the TV has gone on
			}
			s := Service{player: k.queuePlayer}
			o := jsonv.NewObject().Set("name", "tv1").Set("host", "192.0.2.1").Set("over", true).
				Set("by", int(time.Now().Add(time.Minute).UnixMilli())).Set("token", "test")
			for _, cmd := range []string{messageCheck, messageHold} {
				if err := s.do(cmd, nil, o); err != nil {
					t.Fatal(err)
				}
			}
			k.waits("paused", 200, true)
			if then == "stopped" {
				k.do("stop", nil)
				if at := k.positions.Saved(a); at != 116 {
					t.Error("it goes on from", at)
				}
				return
			}
			if then == "can't go on by itself, and is resumed" {
				k.tv.screen = sleepingAfterMessage{k.tv.screen}
			}
			if itself {
				if err := s.do(messageReturn, nil, o.Set("resume", true)); err != nil {
					t.Fatal(err)
				}
				k.settle()
				s.checkFilm()
			}
			if then != "goes on by itself" {
				if itself {
					k.is("paused", errMessageResume.Error())
				}
				k.waits("paused", 200, true)
				k.do("resume", nil)
				k.settle()
			}
			tv.told, tv.say = nil, looked{state: "PLAYING"}
			k.after(time.Second)
			k.told(tv, "seek 200")
			k.waits("playing", 200, false)
		})
	}
}

// rimokon cast status says what the place is that it shows, also of a video whose length isn't known. Once it's
// resumed the jump is about to be made.
func TestRimokonCastStatusSaysThatAJumpWaits(t *testing.T) {
	for _, tc := range []struct {
		length float64
		then   string
		want   string
	}{
		{600, "", "paused  3:20 / 10:00  (goes on from 3:20 when it plays again)\n▶  1. a.mp4\n"},
		{0, "", "paused  (goes on from 3:20 when it plays again)\n▶  1. a.mp4\n"},
		{600, "resume", "playing  3:20 / 10:00\n▶  1. a.mp4\n"},
	} {
		k := newTable(t)
		k.pausedAt(k.film("a.mp4"))
		k.on.length = tc.length
		k.do("seek", nil, "200")
		if tc.then != "" {
			k.do(tc.then, nil)
			k.waits("playing", 200, true)
		}
		st, err := jsonv.LoadText([]byte(jsonv.Dumps(k.Status().State, true))) // as it comes from the service
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		(&command{stdout: &b}).printStatus(jsonv.AsObject(st))
		if b.String() != tc.want {
			t.Errorf("it prints\n%swant\n%s", &b, tc.want)
		}
	}
}

// Speakers take a jump while they're paused. One that they refuse wouldn't be taken later either, so none waits.
func TestNoJumpWaitsForSpeakers(t *testing.T) {
	k := newTable(t)
	k.pausedAt(k.film("a.mp4"))
	k.tv.speakers = &speakers{named: []speaker{{"den", "sonos", "192.0.2.9"}}}
	if err := k.Do("seek", []any{"200"}, nil); err == nil || err.Error() != "the speakers didn't take the jump" || k.asked.jumps {
		t.Errorf("the jump: %v, and it waits: %t", err, k.asked.jumps)
	}
}

// On a TV that has the video converted, as the one it was moved to before the jump was made, a jump is another
// conversion, from there: in the one that it has, 3:20 is 3:20 after its start.
func TestAJumpThatWaitsIsMadeInAConversion(t *testing.T) {
	k := newTable(t)
	tv := k.plays(on("192.0.2.1"), k.film("old.mp4"))
	k.asked = queueAsked{pending: 200, jumps: true}
	k.waits("playing", 200, true)
	k.after(time.Second)
	k.told(tv, "load")
	k.is("starting", "Jumping…")
	if !strings.Contains(tv.last.url, "?t=200&") {
		t.Errorf("the TV was given %q", tv.last.url)
	}
	tv.say = looked{state: "PLAYING"}
	k.after(time.Second)
	k.waits("playing", 200, false)
}
