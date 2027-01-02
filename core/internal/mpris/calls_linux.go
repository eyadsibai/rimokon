package mpris

import (
	"time"

	"github.com/eyadsibai/rimokon/core/internal/calls"
	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
)

// What a call on this computer does to what the media keys go to (#190). internal/calls says when there is
// one, and hold.go is what becomes of the TV.

// arrivesWait is how long a key waits for what a call has just sent: a pause that came after somebody's Play
// would stop it again. What takes longer is given up.
const arrivesWait = 5 * time.Second

// watchCalls has what plays pause while this computer is on a call, if the settings say so.
func (b *bridge) watchCalls() {
	defer b.work.Done()
	calls.Watch(b.ctx, calls.Settings(), b.log, b.onCall)
}

// onCall is told when a call begins, and since when an app records for it, and when it's over.
func (b *bridge) onCall(on bool, since time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case !on:
		if b.held != nil {
			b.held.end()
		}
		return
	case b.pressedAt.After(since): // somebody has said in this call what the TV is to do
		return
	}
	h := newHold(&onScreen{cast: b.o.Casting(), open: b.o.Follow})
	h.shows = func(now *device.Playing) { b.heldShows(h, now) }
	h.note = b.noteCall
	if b.pressed != nil {
		h.first = append(h.first, b.pressed)
	}
	if b.held != nil {
		h.first = append(h.first, b.held.done)
	}
	b.held = h
	b.background(func() { h.run(b.ctx) })
}

// heldShows has the player show what the call did to the TV's own app: nobody else says it. Of a cast, its
// service does.
func (b *bridge) heldShows(h *hold, now *device.Playing) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if h.isTaken() || b.view == nil || b.view.source != "tv" {
		return
	}
	b.assumed = "Playing"
	if now.State == "paused" {
		b.assumed = "Paused"
	}
	b.update()
}

// noteCall is for Rimokon's log, and for stderr if it failed. What a TV said may be private.
func (b *bridge) noteCall(failed bool, words, private string) {
	if !failed {
		rimokonlog.LogSafe("mpris", "INFO", words, private)
		return
	}
	note := words
	if private != "" {
		note += " (" + private + ")"
	}
	b.logSafe(note, words, private)
}

// goesOn is for a cast that was paused and isn't any more, whoever did it. With mu held.
func (b *bridge) goesOn() {
	if b.held != nil && b.held.isHolding() {
		b.held.changed()
	}
}

// pressedElsewhere is for a key that somebody gives a TV by another remote. It's nothing to a call if the media
// keys are for speakers, or for another TV: the one that Rimokon casts to, or else the default one, or their own.
func (b *bridge) pressedElsewhere(key Pressed) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ours := key.Default
	if b.o.TV != "" {
		ours = key.TV == b.o.TV
	}
	if b.cast.active() {
		on, _ := b.cast["tv"].(string)
		ours = on == key.TV || on == "" && len(b.cast.speakers()) == 0 // (a group of TVs has none)
	}
	if !ours {
		return
	}
	b.pressedAt = time.Now()
	if b.held != nil {
		b.held.takeOver()
		b.held.giveUp() // that remote doesn't wait
	}
}

// press runs a command that somebody has given the player. What a call paused is theirs from now on, and what
// it has just sent arrives first. With mu held.
func (b *bridge) press(input string, argv ...string) {
	held := b.held
	var arrived <-chan struct{}
	if held != nil {
		arrived = held.takeOver()
	}
	before, done := b.pressed, make(chan struct{})
	b.pressed, b.pressedAt = done, time.Now()
	b.background(func() {
		defer close(done)
		if arrived != nil {
			select {
			case <-arrived:
			case <-time.After(arrivesWait):
				held.giveUp()
			case <-b.ctx.Done():
				return
			}
		}
		b.run(input, argv...)
		if argv[0] == b.o.Rimokon {
			b.poke() // now that it has reached the TV
		}
		if before != nil {
			select {
			case <-before:
			case <-b.ctx.Done():
			}
		}
	})
}
