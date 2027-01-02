package androidshell

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDpad(t *testing.T) {
	now := time.Unix(1000, 0)
	var p Pad
	move := func(after time.Duration, dx, dy float64, want ...string) {
		t.Helper()
		now = now.Add(after)
		if got := p.Move(now, dx, dy); !reflect.DeepEqual(got, want) && len(got)+len(want) > 0 {
			t.Errorf("%v,%v: %v, want %v", dx, dy, got, want)
		}
	}
	move(0, 89, 0)
	move(dpadPause, 1, 0, "RIGHT") // the same swipe
	move(0, -89, 0)
	move(dpadPause+1, -1, 0) // another: what was left is gone
	move(0, -89, 0, "LEFT")
	p = Pad{}
	move(0, 0, 200, "DOWN", "DOWN")
	move(0, 0, -110, "UP") // (20 were left)
	p = Pad{}
	move(0, 95, 100, "DOWN") // the stronger way, and the other's travel dropped
	move(0, 89, 0)
	p = Pad{}
	move(0, 100, 100, "RIGHT") // a tie: across
	p = Pad{}
	move(0, 1e6, 0, strings.Fields(strings.Repeat("RIGHT ", dpadMost))...)
	move(0, 89, 0) // a wild flick leaves nothing
	for steps, want := range map[float64]int{0: 0, 1: 1, 3: 3, 5: 5, 99: 5} {
		if got := Scrolled(steps); len(got) != want || want > 0 && got[0] != "DOWN" {
			t.Errorf("scroll %v: %v", steps, got)
		}
		if got := Scrolled(-steps); len(got) != want || want > 0 && got[0] != "UP" {
			t.Errorf("scroll -%v: %v", steps, got)
		}
	}
}

// What waits for the pad's arrows waits for the last one's gap too, so that a click after
// them is no closer than they are to one another.
func TestArrowQueueWaitsForTheLastOnesGap(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	q := NewArrows()
	pressing, press := make(chan struct{}), make(chan struct{})
	var out time.Time
	go q.Send(ctx, func(string) { close(pressing); <-press; out = time.Now() })
	q.Add([]string{"UP"})
	<-pressing
	if q.waiting.Load() != 1 {
		t.Error("the arrow going out isn't waited for")
	}
	close(press)
	q.Wait(ctx)
	if took := time.Since(out); took < ArrowGap*3/4 {
		t.Errorf("waited %v after the last arrow, want %v", took, ArrowGap)
	}
}

// Stopped in the gap after the last arrow: what waited for it isn't sent either.
func TestArrowQueueStoppedWhileWaitedFor(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	q := NewArrows()
	out := make(chan struct{})
	go q.Send(ctx, func(string) { close(out) })
	q.Add([]string{"UP"})
	time.AfterFunc(ArrowGap/2, cancel)
	if q.Wait(ctx) {
		t.Error("stopped while it waited, and it says to go on")
	}
	<-out
	if stopped := NewArrows(); !stopped.Wait(ctx) {
		t.Error("nothing to wait for, and it says to stop") // a key made just before the stop goes out
	}
}

func TestLinesOfThePad(t *testing.T) {
	var p Pad
	for line, want := range map[string]string{"": "not enough values to unpack (expected 2, got 0)", "1": "not enough values to unpack (expected 2, got 1)",
		"1 2 3": "too many values to unpack (expected 2)", "x 2": "could not convert string to float: 'x'", "1 y": "could not convert string to float: 'y'"} {
		if got, err := p.Line(time.Now(), line); err == nil || err.Error() != want || got != nil {
			t.Errorf("%q: %v %v", line, got, err)
		}
	}
	for line, want := range map[string]int{"200 0": 2, "nan 200": 0, "inf 0": 0, "1 1": 0} {
		p.Forget()
		if got, err := p.Line(time.Now(), line); err != nil || len(got) != want {
			t.Errorf("%q: %v %v", line, got, err)
		}
	}
}

func TestNumbers(t *testing.T) {
	for s, want := range map[string]string{"x": "could not convert string to float: 'x'", "": "could not convert string to float: ''",
		"nan": "cannot convert float NaN to integer", "-inf": "cannot convert float infinity to integer"} {
		if _, err := Whole(s); err == nil || err.Error() != want {
			t.Errorf("%q: %v", s, err)
		}
	}
	if f, err := Whole("-2.9"); f != -2 || err != nil {
		t.Errorf("%v %v", f, err)
	}
	if f, err := number("nan"); !math.IsNaN(f) || err != nil {
		t.Errorf("%v %v", f, err)
	}
}
