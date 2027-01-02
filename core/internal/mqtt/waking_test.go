package mqtt

import (
	"context"
	"strings"
	"testing"
	"time"
)

// waker is a TV that's off. Told to turn on, it takes until after the look that follows the command, and a few more.
type waker struct {
	counted
	after int32 // how many looks at it, once it was told to turn on, still find it off
}

func (d *waker) Observe(context.Context) map[string]string {
	if d.writes.Load() > 0 && d.reads.Add(1) > d.after {
		return map[string]string{"power": "ON"}
	}
	return map[string]string{"power": "OFF"}
}

// quickly has a TV that was told to turn on looked at every few milliseconds, for as long as that.
func quickly(t *testing.T, long time.Duration) {
	each, all := wakingEach, wakingFor
	wakingEach, wakingFor = 5*time.Millisecond, long
	t.Cleanup(func() { wakingEach, wakingFor = each, all })
}

func (b *countingBus) state() string {
	b.Lock()
	defer b.Unlock()
	for topic, value := range b.retained {
		if strings.HasSuffix(topic, "/power/state") {
			return value
		}
	}
	return ""
}

// A real Home Assistant showed a TV as off for up to half a minute after its switch had turned it on: the
// look after the command came before the TV answered, and the next one with the other devices.
func TestATVThatTurnsOnIsSoonShownSo(t *testing.T) {
	quickly(t, time.Minute)
	d := &waker{after: 3}
	b, stop, done := served(t, d, nil)
	defer func() { stop(); <-done }()
	b.messages <- Message{Topic: b.command(t), Payload: "ON", At: time.Now()}
	for end := time.Now().Add(5 * time.Second); b.state() != "ON"; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("still %q after %d looks", b.state(), d.reads.Load())
		}
	}
	looked := d.reads.Load()
	time.Sleep(100 * time.Millisecond)
	if got := d.reads.Load() - looked; got > 1 {
		t.Errorf("looked %d times more at a TV that's on", got)
	}
}

// One that doesn't turn on isn't asked for ever, nor one that's told to turn off again.
func TestATVThatStaysOffIsLeftInPeace(t *testing.T) {
	for _, tc := range []struct {
		name string
		long time.Duration
		then string
	}{{"it never answers", 400 * time.Millisecond, ""}, {"it's told to turn off", time.Minute, "OFF"}} {
		t.Run(tc.name, func(t *testing.T) {
			quickly(t, tc.long)
			d := &waker{after: 1 << 30}
			b, stop, done := served(t, d, nil)
			defer func() { stop(); <-done }()
			b.messages <- Message{Topic: b.command(t), Payload: "ON", At: time.Now()}
			for end := time.Now().Add(5 * time.Second); d.reads.Load() < 3; time.Sleep(time.Millisecond) {
				if time.Now().After(end) {
					t.Fatalf("looked only %d times", d.reads.Load())
				}
			}
			if tc.then != "" {
				b.messages <- Message{Topic: b.command(t), Payload: tc.then, At: time.Now()}
			}
			for end := time.Now().Add(10 * time.Second); ; {
				looked := d.reads.Load()
				time.Sleep(100 * time.Millisecond)
				if d.reads.Load() == looked {
					break
				}
				if time.Now().After(end) {
					t.Fatalf("it's looked at on and on: %d times by now", d.reads.Load())
				}
			}
		})
	}
}
