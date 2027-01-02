package mpris

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// How a call holds what plays (the tests shorten these).
var (
	beginsLooks = time.Second             // between looks at what's about to play
	beginsWait  = time.Minute             // for it to play
	tellLooks   = 300 * time.Millisecond  // between looks at what was just told something
	tellWait    = 10 * time.Second        // for it to have done that
	heldLooks   = 5 * time.Second         // between looks at what's paused for the call
	heldLong    = time.Minute             // and between those at a TV that doesn't answer
	lookWait    = 15 * time.Second        // for an answer, with what it takes to reach the TV
	sendWait    = 30 * time.Second        // for a TV to take a pause, or a play
	sleptLong   = time.Minute             // a computer that slept for longer isn't on that call any more
	asFarApart  = 1500 * time.Millisecond // as far apart two looks at one pause may say that it is
)

// hold is what one call does: what plays as it begins is paused, and goes on when it's over, if it's still as
// it was left. Once somebody else has told the TV something, it sends nothing more.
type hold struct {
	link  device.AppLink                           // to what the media keys go to; only run uses it
	first []<-chan struct{}                        // what it waits for: keys on their way, and the call before
	shows func(now *device.Playing)                // told when it has paused, and when it goes on
	note  func(failed bool, words, private string) // for the log
	slept func(since time.Time) bool               // says whether the computer slept for long since then
	over  chan struct{}                            // closed when the call is over
	done  chan struct{}                            // closed when nothing more will be sent

	mu      sync.Mutex
	taken   chan struct{}      // closed when somebody else has told the TV something
	arrived chan struct{}      // closed when what was sent last has arrived, or hasn't in time
	cancel  context.CancelFunc // ends the sending of that
	holds   bool               // it's paused for the call, as far as is known
}

func newHold(link device.AppLink) *hold {
	h := &hold{link: link, slept: slept, over: make(chan struct{}), done: make(chan struct{}), taken: make(chan struct{}),
		arrived: make(chan struct{}), cancel: func() {}}
	close(h.arrived)
	return h
}

// end says that the call is over.
func (h *hold) end() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !isClosed(h.over) {
		close(h.over)
	}
}

// takeOver ends it for somebody who tells the TV something else, and says when that can be sent: what was
// sent before would otherwise come after it.
func (h *hold) takeOver() (arrived <-chan struct{}) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.isTaken() {
		close(h.taken)
	}
	h.holds = false
	return h.arrived
}

// giveUp ends what is still on its way after takeOver, for somebody who doesn't wait until it has arrived.
func (h *hold) giveUp() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cancel()
}

func (h *hold) isTaken() bool { return isClosed(h.taken) }

// sending says whether something that was sent hasn't arrived yet.
func (h *hold) sending() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return !isClosed(h.arrived)
}

// isHolding says whether something is paused for the call.
func (h *hold) isHolding() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.holds
}

// run is all of it, from the beginning of the call on.
func (h *hold) run(ctx context.Context) {
	defer close(h.done)
	defer h.link.Close()
	for _, done := range h.first {
		select {
		case <-done:
		case <-h.taken:
			return
		case <-ctx.Done():
			return
		}
	}
	on := h.plays(ctx)
	if on == nil {
		return
	}
	left := h.tell(ctx, false, on)
	if left == nil {
		return
	}
	h.note(false, "a call began: what played is paused", "")
	began := time.Now()
	if !h.stays(ctx, left) {
		return
	}
	now, err := h.look(ctx)
	for tries := 1; err != nil && tries < 4 && h.wait(ctx, beginsLooks, nil); tries++ { // it may be slow to answer
		now, err = h.look(ctx)
	}
	switch {
	case h.isTaken() || ctx.Err() != nil:
	case err != nil:
		h.note(true, "the call is over, and the TV doesn't say whether it's still paused: it isn't told to play on", err.Error())
	case !asLeft(left, now):
		h.changed()
	case h.slept(began):
		h.note(false, "the computer slept during the call: what was paused for it stays paused", "")
	case h.tell(ctx, true, now) != nil:
		h.note(false, "the call is over: what was paused for it plays on", "")
	}
}

// plays is what plays, nil for nothing. What's about to is waited for, as long as the call is on.
func (h *hold) plays(ctx context.Context) *device.Playing {
	for late := time.Now().Add(beginsWait); ; {
		now, err := h.look(ctx)
		switch {
		case h.isTaken() || ctx.Err() != nil || isClosed(h.over):
			return nil
		case err != nil:
			h.note(false, "a call began, and the TV didn't say whether it plays: it's left alone", err.Error())
			return nil
		case now != nil && now.State == "playing":
			return now
		case now == nil || !aboutToPlay(now) || time.Now().After(late):
			return nil
		}
		if !h.wait(ctx, beginsLooks, h.over) {
			return nil
		}
	}
}

// stays looks now and then whether it's still as it was left, until the call is over. It's false when it isn't,
// or when somebody else has it.
func (h *hold) stays(ctx context.Context, left *device.Playing) bool {
	every := heldLooks
	for h.wait(ctx, every, h.over) {
		now, err := h.look(ctx)
		switch {
		case err != nil: // nobody knows: it may be off, or away for a moment
			every = min(2*every, heldLong)
		case asLeft(left, now):
			every = heldLooks
		default:
			h.changed()
			return false
		}
	}
	return !h.isTaken() && ctx.Err() == nil
}

// changed notes that somebody else has the say now: it's theirs from here on.
func (h *hold) changed() {
	if !h.isTaken() {
		h.takeOver()
		h.note(false, "what played isn't as the call left it: it's left alone", "")
	}
}

// tell has what's on pause, or play on, and returns what the TV says once it has: nil when it doesn't say that.
// Then nobody knows, and it isn't tried again. Nothing is sent when somebody else has the say.
func (h *hold) tell(ctx context.Context, play bool, on *device.Playing) *device.Playing {
	arrived := make(chan struct{})
	sending, cancel := context.WithTimeout(ctx, sendWait)
	defer cancel()
	h.mu.Lock()
	if h.isTaken() {
		h.mu.Unlock()
		return nil
	}
	h.arrived, h.cancel, h.holds = arrived, cancel, false
	h.mu.Unlock()
	defer close(arrived)

	err := h.link.Tell(sending, play)
	for late := time.Now().Add(tellWait); ctx.Err() == nil; {
		now, lost := h.look(ctx)
		switch {
		case lost != nil:
		case now != nil && !isSame(on, now) || now == nil && err != nil: // somebody was faster
			h.changed()
			return nil
		case err == nil && now != nil && (play && (now.State == "playing" || aboutToPlay(now)) || !play && now.State == "paused"):
			return h.did(now, play)
		}
		if err != nil || time.Now().After(late) {
			break
		}
		select {
		case <-time.After(tellLooks):
		case <-ctx.Done():
		}
	}
	if ctx.Err() == nil && !h.isTaken() {
		failed, private := "a call began, and the TV didn't say that it paused for it", ""
		if play {
			failed = "the call is over, and the TV didn't say that it plays on: that isn't tried again"
		}
		if err != nil {
			private = err.Error()
		}
		h.note(true, failed, private)
	}
	return nil
}

// did is for what the TV has done as it was told. It counts only if nobody else has told it something since.
func (h *hold) did(now *device.Playing, play bool) *device.Playing {
	h.mu.Lock()
	taken := h.isTaken()
	h.holds = !play && !taken
	h.mu.Unlock()
	if taken {
		return nil
	}
	h.shows(now)
	return now
}

// look is what the TV says now.
func (h *hold) look(ctx context.Context) (*device.Playing, error) {
	ctx, cancel := context.WithTimeout(ctx, lookWait)
	defer cancel()
	return h.link.Now(ctx)
}

// wait waits that long. It's false when that has no use any more: over is closed, somebody else has told the
// TV something, or the program ends.
func (h *hold) wait(ctx context.Context, d time.Duration, over <-chan struct{}) bool {
	select {
	case <-time.After(d):
		return true
	case <-over:
	case <-h.taken:
	case <-ctx.Done():
	}
	return false
}

func isClosed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// aboutToPlay says whether playing follows by itself.
func aboutToPlay(now *device.Playing) bool {
	return slices.Contains([]string{"starting", "buffering", "ad"}, now.State)
}

// asLeft says whether it's still paused, and still the same at the same place, as far as the TV says.
func asLeft(left, now *device.Playing) bool {
	return now != nil && now.State == "paused" && isSame(left, now) &&
		(left.Position < 0 || now.Position < 0 || (now.Position-left.Position).Abs() <= asFarApart)
}

// isSame says whether two looks saw the same app, and the same video in it, as far as the TV says.
func isSame(a, b *device.Playing) bool {
	for _, says := range [][2]string{{a.App, b.App}, {a.Package, b.Package}, {a.ID, b.ID}, {a.Title, b.Title}} {
		if says[0] != "" && says[1] != "" && says[0] != says[1] {
			return false
		}
	}
	return true
}

// slept says whether the computer slept for long since then: its clock went on, and the time that it ran for
// didn't.
func slept(since time.Time) bool {
	return time.Now().Round(0).Sub(since.Round(0))-time.Since(since) > sleptLong
}
