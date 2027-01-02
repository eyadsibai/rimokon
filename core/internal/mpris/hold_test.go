//go:build go1.25

package mpris

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// pretendTV is a TV with an app on it, which says what that plays and does what it's told.
type pretendTV struct {
	mu      sync.Mutex
	began   time.Time
	now     *device.Playing       // nil for nothing
	silent  bool                  // it doesn't answer
	reaches time.Duration         // how long what it's told is on its way, which can be given up
	takes   time.Duration         // how long until it has done what it was told
	does    func(play bool) error // what it does instead
	told    []string              // what it was told, and when
	looks   int
	closed  int
}

func (tv *pretendTV) Now(context.Context) (*device.Playing, error) {
	tv.mu.Lock()
	defer tv.mu.Unlock()
	tv.looks++
	if tv.silent {
		return nil, errors.New("no answer from it")
	}
	if tv.now == nil {
		return nil, nil
	}
	now := *tv.now
	return &now, nil
}

func (tv *pretendTV) Tell(ctx context.Context, play bool) error {
	if tv.reaches > 0 {
		select {
		case <-time.After(tv.reaches):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	tv.mu.Lock()
	word := "pause"
	if play {
		word = "play"
	}
	tv.told = append(tv.told, fmt.Sprintf("%s at %s", word, time.Since(tv.began)))
	does, takes := tv.does, tv.takes
	tv.mu.Unlock()
	if does != nil {
		return does(play)
	}
	done := func() { tv.is(map[bool]string{true: "playing", false: "paused"}[play]) }
	if takes == 0 {
		done()
	} else {
		time.AfterFunc(takes, done)
	}
	return nil
}

func (tv *pretendTV) Close() error { tv.closed++; return nil }

// is has what's on it be in this state.
func (tv *pretendTV) is(state string) {
	tv.changes(func(p *device.Playing) { p.State = state })
}

func (tv *pretendTV) changes(what func(*device.Playing)) {
	tv.mu.Lock()
	defer tv.mu.Unlock()
	if tv.now != nil {
		now := *tv.now
		what(&now)
		tv.now = &now
	}
}

func (tv *pretendTV) set(what func()) { tv.mu.Lock(); defer tv.mu.Unlock(); what() }

// onCall is a call, and what is said of it.
type onCall struct {
	*hold
	tv    *pretendTV
	stop  context.CancelFunc
	notes []string // those of a failure begin with !
	shown []string
}

const (
	notePaused  = "a call began: what played is paused"
	notePlays   = "the call is over: what was paused for it plays on"
	noteLeft    = "what played isn't as the call left it: it's left alone"
	noteNoPause = "!a call began, and the TV didn't say that it paused for it"
	noteNoPlay  = "!the call is over, and the TV didn't say that it plays on: that isn't tried again"
)

// callBegins is a call over what this TV plays, in a synctest bubble.
func callBegins(t *testing.T, tv *pretendTV) *onCall {
	t.Helper()
	tv.began = time.Now()
	c := &onCall{hold: newHold(tv), tv: tv}
	c.note = func(failed bool, words, private string) {
		if failed {
			words = "!" + words
		}
		if private != "" {
			words += " (" + private + ")"
		}
		c.notes = append(c.notes, words)
	}
	c.shows = func(now *device.Playing) { c.shown = append(c.shown, now.State) }
	ctx, stop := context.WithCancel(t.Context())
	c.stop = stop
	go c.run(ctx)
	synctest.Wait()
	return c
}

// ends is the end of the call, and of what it does.
func (c *onCall) ends() {
	c.end()
	<-c.done
}

func (c *onCall) check(t *testing.T, told, notes []string) {
	t.Helper()
	if !slices.Equal(c.tv.told, told) {
		t.Errorf("the TV was told %q, not %q", c.tv.told, told)
	}
	if !slices.Equal(c.notes, notes) {
		t.Errorf("noted %q, not %q", c.notes, notes)
	}
	if isClosed(c.done) && c.tv.closed != 1 {
		t.Errorf("the link was closed %d times", c.tv.closed)
	}
}

func film(state string) *device.Playing {
	return &device.Playing{App: "Netflix", ID: "7", Title: "A Film", State: state, Position: time.Hour}
}

func TestWhatPlaysIsPausedForACallAndPlaysOn(t *testing.T) {
	for _, takes := range []time.Duration{0, 4 * time.Second} { // a TV that's quick, and one that isn't
		synctest.Test(t, func(t *testing.T) {
			tv := &pretendTV{now: film("playing"), takes: takes}
			c := callBegins(t, tv)
			time.Sleep(30 * time.Minute)
			if !c.isHolding() || c.sending() {
				t.Errorf("it holds: %t, and is sending: %t", c.isHolding(), c.sending())
			}
			c.ends()
			c.check(t, []string{"pause at 0s", "play at 30m0s"}, []string{notePaused, notePlays})
			if !slices.Equal(c.shown, []string{"paused", "playing"}) || c.isHolding() {
				t.Errorf("shown %q, and it holds: %t", c.shown, c.isHolding())
			}
			if tv.looks > 30*60/5+40 {
				t.Errorf("%d looks in half an hour", tv.looks)
			}
		})
	}
}

// Nothing is sent when nothing plays, and when nobody knows whether something does.
func TestACallLeavesAloneWhatDoesntPlay(t *testing.T) {
	for name, now := range map[string]*device.Playing{"nothing": nil, "paused": film("paused"), "stopped": film("stopped"), "an app that doesn't say": {App: "Shahid"},
		"the computer's own sound": {App: "cast", State: "left alone"}} {
		synctest.Test(t, func(t *testing.T) {
			c := callBegins(t, &pretendTV{now: now})
			if !isClosed(c.done) {
				t.Errorf("%s: it goes on", name)
			}
			c.ends()
			c.check(t, nil, nil)
		})
	}
	synctest.Test(t, func(t *testing.T) {
		c := callBegins(t, &pretendTV{now: film("playing"), silent: true})
		c.ends()
		c.check(t, nil, []string{"a call began, and the TV didn't say whether it plays: it's left alone (no answer from it)"})
	})
}

// A film that somebody has just started is paused once it plays, unless the call is over by then.
func TestACallDuringTheStartOfAFilm(t *testing.T) {
	for _, state := range []string{"starting", "buffering", "ad"} {
		synctest.Test(t, func(t *testing.T) {
			tv := &pretendTV{now: film(state)}
			c := callBegins(t, tv)
			time.Sleep(19*time.Second + 500*time.Millisecond) // between two looks
			c.check(t, nil, nil)
			tv.is("playing")
			time.Sleep(20*time.Second + 500*time.Millisecond)
			c.ends()
			c.check(t, []string{"pause at 20s", "play at 40s"}, []string{notePaused, notePlays})
		})
	}
	synctest.Test(t, func(t *testing.T) {
		tv := &pretendTV{now: film("starting")}
		c := callBegins(t, tv)
		time.Sleep(10 * time.Second)
		c.ends()
		tv.is("playing")
		time.Sleep(time.Minute)
		c.check(t, nil, nil)
	})
	synctest.Test(t, func(t *testing.T) {
		tv := &pretendTV{now: film("starting")}
		c := callBegins(t, tv)
		<-c.done // it never does
		if waited := time.Since(tv.began); waited < beginsWait || waited > beginsWait+2*beginsLooks {
			t.Errorf("it gave up after %s", waited)
		}
		c.check(t, nil, nil)
	})
}

// The TV has to say that it took the pause. Otherwise nobody knows whose pause it is, and nothing is told to
// play on.
func TestAPauseThatTheTVDoesntTake(t *testing.T) {
	for name, c := range map[string]struct {
		does func(bool) error
		note string
	}{
		"it says yes, and plays on": {func(bool) error { return nil }, noteNoPause},
		"it says no":                {func(bool) error { return errors.New("not now") }, noteNoPause + " (not now)"},
	} {
		synctest.Test(t, func(t *testing.T) {
			tv := &pretendTV{now: film("playing"), does: c.does}
			call := callBegins(t, tv)
			time.Sleep(time.Minute)
			tv.is("paused") // somebody does it then
			call.ends()
			t.Log(name)
			call.check(t, []string{"pause at 0s"}, []string{c.note})
		})
	}
}

// It plays on only if it's still as it was left: whatever somebody did with it during the call, it's theirs.
func TestWhatIsntAsItWasLeftDoesntPlayOn(t *testing.T) {
	for name, change := range map[string]func(*pretendTV){
		"another film, at the same place": func(tv *pretendTV) { tv.changes(func(p *device.Playing) { p.ID = "8" }) },
		"another title":                   func(tv *pretendTV) { tv.changes(func(p *device.Playing) { p.Title = "Another Film" }) },
		"another app":                     func(tv *pretendTV) { tv.changes(func(p *device.Playing) { p.App = "YouTube" }) },
		"another place in the film":       func(tv *pretendTV) { tv.changes(func(p *device.Playing) { p.Position += time.Minute }) },
		"it played, and was stopped":      func(tv *pretendTV) { tv.is("stopped") },
		"the Home screen":                 func(tv *pretendTV) { tv.set(func() { tv.now = nil }) },
		"it plays again":                  func(tv *pretendTV) { tv.is("playing") },
	} {
		for _, when := range []string{"in the middle", "at the very end"} {
			synctest.Test(t, func(t *testing.T) {
				tv := &pretendTV{now: film("playing")}
				c := callBegins(t, tv)
				time.Sleep(10*time.Minute + time.Second)
				change(tv)
				if when == "in the middle" {
					time.Sleep(10 * time.Minute)
					if !isClosed(c.done) {
						t.Error("nobody noticed")
					}
				}
				c.ends()
				t.Log(name, when)
				c.check(t, []string{"pause at 0s"}, []string{notePaused, noteLeft})
			})
		}
	}
}

// What the TV doesn't say can't be another: one that gives no title any more, and no place, is still the same.
func TestWhatTheTVDoesntSayIsNoOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tv := &pretendTV{now: film("playing")}
		c := callBegins(t, tv)
		tv.changes(func(p *device.Playing) { p.Title, p.Position = "", -1 })
		time.Sleep(time.Minute)
		tv.changes(func(p *device.Playing) { p.Title, p.Position = "A Film", time.Hour+time.Second }) // and it may round
		time.Sleep(time.Minute)
		c.ends()
		c.check(t, []string{"pause at 0s", "play at 2m0s"}, []string{notePaused, notePlays})
	})
}

// Somebody's own key always wins. While the pause is on its way it waits for that, since a pause that came after
// it would undo it, and afterwards the call sends nothing more.
func TestSomebodysKeyWins(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tv := &pretendTV{now: film("playing"), takes: 3 * time.Second}
		c := callBegins(t, tv)
		time.Sleep(time.Second)
		if !c.sending() {
			t.Error("nothing is on its way")
		}
		arrived := c.takeOver()
		if isClosed(arrived) {
			t.Fatal("the key goes before the pause has arrived")
		}
		<-arrived
		if late := time.Since(tv.began); late < 3*time.Second || late > 4*time.Second {
			t.Errorf("the key goes after %s", late)
		}
		tv.is("playing") // that was Play
		tv.is("paused")  // and then Pause
		time.Sleep(time.Minute)
		c.ends()
		c.check(t, []string{"pause at 0s"}, nil)
	})
	synctest.Test(t, func(t *testing.T) { // their Pause changes nothing that the TV says
		tv := &pretendTV{now: film("playing")}
		c := callBegins(t, tv)
		time.Sleep(time.Minute)
		if !isClosed(c.takeOver()) {
			t.Error("the key waits for nothing")
		}
		time.Sleep(time.Minute)
		c.ends()
		c.check(t, []string{"pause at 0s"}, []string{notePaused})
	})
	synctest.Test(t, func(t *testing.T) { // before the pause: the film is about to play
		tv := &pretendTV{now: film("starting")}
		c := callBegins(t, tv)
		c.takeOver()
		tv.is("playing")
		time.Sleep(time.Minute)
		c.ends()
		c.check(t, nil, nil)
	})
	synctest.Test(t, func(t *testing.T) { // while Play is on its way at the end: their Pause comes after it
		tv := &pretendTV{now: film("playing"), takes: 2 * time.Second}
		c := callBegins(t, tv)
		time.Sleep(time.Minute)
		c.end()
		time.Sleep(time.Second)
		arrived := c.takeOver()
		if isClosed(arrived) {
			t.Error("their key goes before Play has arrived")
		}
		<-arrived
		<-c.done
		c.check(t, []string{"pause at 0s", "play at 1m0s"}, []string{notePaused})
	})
}

// Somebody was faster than the pause, with another remote: what the TV refuses or does then is no mistake.
func TestSomebodyWasFasterThanThePause(t *testing.T) {
	for name, then := range map[string]func(*pretendTV){
		"another film": func(tv *pretendTV) { tv.changes(func(p *device.Playing) { p.ID = "8" }) },
		"stopped":      func(tv *pretendTV) { tv.set(func() { tv.now = nil }) },
	} {
		synctest.Test(t, func(t *testing.T) {
			tv := &pretendTV{now: film("playing")}
			tv.does = func(bool) error { then(tv); return errors.New("that's gone") }
			c := callBegins(t, tv)
			c.ends()
			t.Log(name)
			c.check(t, []string{"pause at 0s"}, []string{noteLeft})
		})
	}
}

// Play is sent once. A TV that doesn't take it stays as it is, and the log says so.
func TestAPlayThatFailsIsntTriedAgain(t *testing.T) {
	for name, c := range map[string]struct {
		does func(bool) error
		note string
	}{
		"it says yes, and stays paused": {func(bool) error { return nil }, noteNoPlay},
		"it says no":                    {func(bool) error { return errors.New("not now") }, noteNoPlay + " (not now)"},
	} {
		synctest.Test(t, func(t *testing.T) {
			tv := &pretendTV{now: film("playing")}
			call := callBegins(t, tv)
			time.Sleep(time.Minute)
			tv.set(func() { tv.does = c.does })
			call.ends()
			time.Sleep(time.Hour)
			t.Log(name)
			call.check(t, []string{"pause at 0s", "play at 1m0s"}, []string{notePaused, c.note})
		})
	}
}

func TestATVThatDoesntAnswerDuringTheCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { // for a while: it's as it was left after that
		tv := &pretendTV{now: film("playing")}
		c := callBegins(t, tv)
		tv.set(func() { tv.silent = true })
		time.Sleep(20 * time.Minute)
		looks := 0
		if tv.set(func() { looks = tv.looks }); looks > 40 {
			t.Errorf("a TV that doesn't answer was asked %d times in 20 minutes", looks)
		}
		tv.set(func() { tv.silent = false })
		time.Sleep(5 * time.Minute)
		c.ends()
		c.check(t, []string{"pause at 0s", "play at 25m0s"}, []string{notePaused, notePlays})
	})
	synctest.Test(t, func(t *testing.T) { // at the end it answers a little late
		tv := &pretendTV{now: film("playing")}
		c := callBegins(t, tv)
		time.Sleep(time.Minute)
		tv.set(func() { tv.silent = true })
		time.AfterFunc(2500*time.Millisecond, func() { tv.set(func() { tv.silent = false }) })
		c.ends()
		c.check(t, []string{"pause at 0s", "play at 1m3s"}, []string{notePaused, notePlays})
	})
	synctest.Test(t, func(t *testing.T) { // or not at all
		tv := &pretendTV{now: film("playing")}
		c := callBegins(t, tv)
		time.Sleep(time.Minute)
		tv.set(func() { tv.silent = true })
		c.ends()
		c.check(t, []string{"pause at 0s"}, []string{notePaused,
			"!the call is over, and the TV doesn't say whether it's still paused: it isn't told to play on (no answer from it)"})
	})
}

// A computer that was asleep for hours isn't on that call any more, and nobody expects a film to start when it
// wakes up.
func TestAComputerThatSleptPlaysNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tv := &pretendTV{now: film("playing")}
		c := callBegins(t, tv)
		c.slept = func(time.Time) bool { return true }
		time.Sleep(time.Minute)
		c.ends()
		c.check(t, []string{"pause at 0s"}, []string{notePaused, "the computer slept during the call: what was paused for it stays paused"})
	})
	if slept(time.Now().Add(-time.Hour)) {
		t.Error("a computer that ran for an hour slept")
	}
}

// The program ends in the middle of a call: what's paused stays so, and nothing is said to have failed.
func TestTheProgramEndsDuringACall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := callBegins(t, &pretendTV{now: film("playing")})
		time.Sleep(time.Minute)
		c.stop()
		<-c.done
		c.check(t, []string{"pause at 0s"}, []string{notePaused})
	})
}

// The call waits for what somebody has just sent, and for the call before.
func TestACallWaitsForWhatIsOnItsWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tv, before := &pretendTV{now: film("paused")}, make(chan struct{})
		tv.began = time.Now()
		c := &onCall{hold: newHold(tv), tv: tv}
		c.note = func(_ bool, words, _ string) { c.notes = append(c.notes, words) }
		c.shows = func(*device.Playing) {}
		c.first = []<-chan struct{}{before}
		go c.run(t.Context())
		time.Sleep(3 * time.Second)
		tv.is("playing") // their Play has arrived
		close(before)
		time.Sleep(time.Minute)
		c.ends()
		c.check(t, []string{"pause at 3s", "play at 1m3s"}, []string{notePaused, notePlays})
	})
}
