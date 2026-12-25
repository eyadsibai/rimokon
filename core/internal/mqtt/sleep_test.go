package mqtt

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"
)

// asleep moves a time's wall clock back and leaves the clock that stands still while the computer
// sleeps: what a time from before the sleep looks like after it.
func asleep(at time.Time, slept time.Duration) time.Time {
	wall := (*uint64)(unsafe.Pointer(&at))
	*wall -= uint64(slept/time.Second) << 30
	return at
}

func TestCommandFromBeforeASleepIsOld(t *testing.T) {
	at := asleep(time.Now(), time.Hour)
	if wall := time.Now().Round(0).Sub(at.Round(0)); wall < time.Hour || time.Since(at) > time.Second {
		t.Fatal("this isn't a time from before a sleep:", wall, time.Since(at))
	}
	if (Message{At: at}).fresh() {
		t.Fatal("ran a command from an hour ago")
	}
}

// A command may also have waited in the broker or on the way, and come only after the sleep.
func TestCommandThatArrivesAfterASleepIsNotRun(t *testing.T) {
	var slept atomic.Int64
	now = func() time.Time { return asleep(time.Now(), -time.Duration(slept.Load())) }
	t.Cleanup(func() { now = time.Now })
	d := &counted{}
	b, stop, done := served(t, d, nil)
	defer stop()
	topic := b.command(t)
	b.messages <- Message{Topic: topic, Payload: "ON", At: now()}
	// Reading another message no longer means the worker finished. Wait
	// for the verification read before advancing the simulated clock.
	for limit := time.Now().Add(3 * time.Second); d.reads.Load() < 2; time.Sleep(time.Millisecond) {
		if time.Now().After(limit) {
			stop()
			<-done
			t.Fatal("no reading after the first press")
		}
	}
	if got := d.writes.Load(); got != 1 {
		t.Fatal("a command before the sleep ran", got, "times")
	}
	slept.Store(int64(time.Hour))
	late, limit := b.messages, time.After(5*time.Second)
	for ended := false; !ended; {
		select {
		case late <- Message{Topic: topic, Payload: "OFF", At: now()}: // unless it has noticed already
			late = nil
		case err := <-done:
			if ended = true; !errors.Is(err, ErrLink) {
				t.Error("ended with", err)
			}
		case <-limit:
			t.Fatal("goes on with the connection from before the sleep")
		}
	}
	if d.writes.Load() != 1 {
		t.Error("ran a command from before the sleep")
	}
}

func TestSleepIsNoticedOnceAndForAll(t *testing.T) {
	var ahead time.Duration
	now = func() time.Time { return asleep(time.Now(), -ahead) }
	t.Cleanup(func() { now = time.Now })
	c := clocks{start: now()}
	for _, step := range []struct {
		ahead time.Duration
		slept bool
	}{{0, false}, {2 * time.Second, false}, {-time.Hour, false}, {-time.Hour, false}, {-time.Hour + 10*time.Second, true}, {-time.Hour + 10*time.Second, true}} {
		ahead = step.ahead
		if got := c.slept(); got != step.slept {
			t.Errorf("%v ahead: slept %t", step.ahead, got)
		}
	}
}

// Discovery can span a suspend too. The packet is stamped on delivery,
// so only the connection's clock can tell it was sent before the sleep.
func TestSleepDuringDiscoveryAlsoRequiresFreshTopics(t *testing.T) {
	x, bus, d, _, _ := setup(t)
	session := &loopSession{localBus: bus, messages: make(chan Message, 1)}
	var elapsed atomic.Int64
	now = func() time.Time { return asleep(time.Now(), -time.Duration(elapsed.Load())) }
	t.Cleanup(func() { now = time.Now })
	x.connected = func() {
		elapsed.Store(int64(time.Hour))
		session.messages <- Message{Topic: topic(t, bus, "/power/set"), Payload: "ON", At: now()}
	}
	ctx, stop := context.WithTimeout(t.Context(), time.Second)
	defer stop()
	if err := x.Serve(ctx, session, time.Minute); !errors.Is(err, ErrLink) || d.executed != 0 {
		t.Fatalf("connection spanned sleep: %v; sent %d commands", err, d.executed)
	}
}

// Rechecking a pairing can wait on settings. A command can expire
// between leaving its queue and reaching the device.
type sleepOnReview struct {
	fixture
	checks int
}

func (d *sleepOnReview) Revision() string {
	d.checks++
	if d.checks == 2 {
		now = func() time.Time { return asleep(time.Now(), -time.Hour) }
	}
	return d.version
}

func TestPressThatExpiresDuringTheLastIdentityCheckIsNotSent(t *testing.T) {
	x, b, target, _, _ := setup(t)
	if err := x.Start(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	d := &sleepOnReview{fixture: *target}
	x.targets[0].Device = d
	t.Cleanup(func() { now = time.Now })
	m := Message{Topic: topic(t, b, "/power/set"), At: now(), Payload: "ON"}
	if err := x.Receive(t.Context(), b, m); !errors.Is(err, ErrRefused) || d.executed != 0 {
		t.Fatalf("write after expiry: %d, error: %v", d.executed, err)
	}
}
