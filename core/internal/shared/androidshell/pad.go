package androidshell

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// Pad makes the remote window's touchpad work on a TV with no pointer: movement becomes
// arrow keys, one for each PadStep of travel along the stronger direction; a click is OK,
// and each step of scrolling moves a row. TV launchers ignore touch, so these work
// everywhere. A pause of dpadPause ends a swipe, so what's left of its travel doesn't carry
// into the next one.
type Pad struct {
	x, y float64
	at   time.Time
}

const (
	PadStep    = 90.0 // pointer units an arrow (the remote's speed setting scales what it sends)
	dpadPause  = 350 * time.Millisecond
	dpadMost   = 8 // arrows from one batch of movement, so a wild flick doesn't run away
	PadBacklog = 4 // arrows waiting to go out, ArrowGap apart; more are dropped
	ArrowGap   = 40 * time.Millisecond
)

// Move is the arrows for a movement of the pad.
func (p *Pad) Move(now time.Time, dx, dy float64) []string {
	if now.Sub(p.at) > dpadPause {
		p.x, p.y = 0, 0
	}
	p.at = now
	p.x += dx
	p.y += dy
	var keys []string
	for len(keys) < dpadMost {
		ax, ay := math.Abs(p.x), math.Abs(p.y)
		switch {
		case ax >= PadStep && ax >= ay:
			if p.x > 0 {
				keys = append(keys, "RIGHT")
			} else {
				keys = append(keys, "LEFT")
			}
			p.x -= math.Copysign(PadStep, p.x)
			p.y = 0
		case ay >= PadStep:
			if p.y > 0 {
				keys = append(keys, "DOWN")
			} else {
				keys = append(keys, "UP")
			}
			p.y -= math.Copysign(PadStep, p.y)
			p.x = 0
		default:
			return keys
		}
	}
	p.x, p.y = 0, 0
	return keys
}

// Scrolled is the arrows for steps of scrolling, five at most.
func Scrolled(steps float64) []string {
	key := "UP"
	if steps > 0 {
		key = "DOWN"
	}
	var keys []string
	for range int(min(math.Abs(steps), 5)) {
		keys = append(keys, key)
	}
	return keys
}

// Arrows are the pad's arrows on their way to the TV: they go out paced, from a short
// queue. What doesn't fit is dropped, so a long swipe can't build up seconds of arrows ahead
// of the next click.
type Arrows struct {
	keys    chan string
	waiting atomic.Int32 // the arrows queued, and the one going out
}

// NewArrows is an empty queue.
func NewArrows() *Arrows { return &Arrows{keys: make(chan string, PadBacklog)} }

// Add queues keys, as many as fit.
func (q *Arrows) Add(keys []string) {
	for _, k := range keys {
		q.waiting.Add(1)
		select {
		case q.keys <- k:
		default:
			q.waiting.Add(-1)
			return
		}
	}
}

// Send presses the queued arrows, ArrowGap apart, until ctx is done; those left then are dropped.
func (q *Arrows) Send(ctx context.Context, press func(string)) {
	for {
		select {
		case <-ctx.Done():
			return
		case k := <-q.keys:
			if ctx.Err() != nil { // both were ready
				return
			}
			press(k)
			sleep(ctx, ArrowGap)
			q.waiting.Add(-1)
		}
	}
}

// Wait waits until the queued arrows are out. False when ctx was done first: arrows may have
// been dropped, so what waited for them isn't to be sent either.
func (q *Arrows) Wait(ctx context.Context) bool {
	if q.waiting.Load() == 0 {
		return true
	}
	for q.waiting.Load() > 0 && ctx.Err() == nil {
		sleep(ctx, ArrowGap/8)
	}
	return ctx.Err() == nil
}

// Line is the arrows for "DX DY", a remote's line for a movement on the pad.
func (p *Pad) Line(now time.Time, line string) ([]string, error) {
	f := textfmt.Fields(line)
	if len(f) < 2 {
		return nil, fmt.Errorf("not enough values to unpack (expected 2, got %d)", len(f))
	}
	if len(f) > 2 {
		return nil, errors.New("too many values to unpack (expected 2)")
	}
	dx, err := number(f[0])
	if err != nil {
		return nil, err
	}
	dy, err := number(f[1])
	if err != nil {
		return nil, err
	}
	if d := dx + dy; math.IsNaN(d) || math.IsInf(d, 0) { // "nan" would stall the pad
		return nil, nil
	}
	return p.Move(now, dx, dy), nil
}

// Forget ends a swipe: a click isn't a part of it.
func (p *Pad) Forget() { p.x, p.y = 0, 0 }

func number(s string) (float64, error) {
	f, ok := textfmt.ParseFloat(s)
	if !ok {
		return 0, fmt.Errorf("could not convert string to float: %s", textfmt.Repr(s))
	}
	if strings.EqualFold(strings.TrimLeft(textfmt.Strip(s), "+-"), "nan") { // (ParseFloat gives -Inf)
		return math.NaN(), nil
	}
	return f, nil
}

// Whole is int(float(s)), as a float.
func Whole(s string) (float64, error) {
	f, err := number(s)
	switch {
	case err != nil:
		return 0, err
	case math.IsNaN(f):
		return 0, errors.New("cannot convert float NaN to integer")
	case math.IsInf(f, 0):
		return 0, errors.New("cannot convert float infinity to integer")
	}
	return math.Trunc(f), nil
}
