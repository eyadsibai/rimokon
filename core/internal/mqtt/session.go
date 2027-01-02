package mqtt

import (
	"context"
	"errors"
	"maps"
	"time"
)

type Will struct {
	Topic, Payload string
	Retained       bool
}

func (x *Bridge) Will() Will {
	return Will{Topic: x.Availability, Payload: "offline", Retained: true}
}

// One session and a bounded handoff. Close must tear down the
// connection without preserving pending work. On unexpected loss it must
// let the broker deliver the will.
type Session interface {
	Bus
	Messages() <-chan Message
	Lost() <-chan struct{}
	Close()
}

var ErrLink = errors.New("MQTT broker disconnected")

// At most one read or write per endpoint. A cancelled read must never
// overwrite the result of a later write.
type observation struct {
	discard bool
	stop    context.CancelFunc
	ready   chan struct{}
	values  map[string]string
}

// A command that goes on being refused is reported this often.
const refusalsApart = 10 * time.Minute

type cycle struct {
	*writes
	waiting []press
	lost    <-chan struct{}
	*Bridge
	ctx    context.Context
	bus    Bus
	active map[int]*observation
	wake   chan struct{}
	born   time.Time         // when Home Assistant last said it's back, and was answered
	again  <-chan time.Time  // when the next answer is due, for one that said so since
	waking map[int]time.Time // the TVs told to turn on, and until when they're looked at more often
	soon   <-chan time.Time  // when the next of those looks is due
}

// Anybody may say that Home Assistant is back. All devices are asked then, and all of the
// discovery is sent: no more often than this.
var birthsApart = 10 * time.Second

// A TV that was told to turn on answers some seconds later. Until it does it's looked at this often, and
// after that long only with the other devices again.
var wakingEach, wakingFor = 3 * time.Second, time.Minute

func (c *cycle) welcome() error {
	if c.again != nil {
		return nil
	}
	if wait := birthsApart - time.Since(c.born); wait > 0 {
		c.again = time.After(wait)
		return nil
	}
	c.born = time.Now()
	if err := c.announce(c.ctx, c.bus); err != nil {
		c.online = false
		return err
	}
	return c.initialRead()
}

// A scene from before a broker restart may still be waking one TV.
// Don't make its old state available again when the other rooms are ready.
func (c *cycle) initialRead() error {
	for i, busy := range c.busy {
		if busy {
			if err := c.report(c.ctx, c.bus, i, nil); err != nil {
				return err
			}
		}
	}
	c.refreshAll()
	return c.publishReady()
}

func (x *Bridge) session(ctx context.Context, b Bus, w *writes) *cycle {
	return &cycle{writes: w, Bridge: x, ctx: ctx, bus: b, active: map[int]*observation{}, wake: make(chan struct{}, 1), waking: map[int]time.Time{}}
}

func (c *cycle) lookSoon() {
	maps.DeleteFunc(c.waking, func(_ int, until time.Time) bool { return time.Now().After(until) })
	if len(c.waking) > 0 && c.soon == nil {
		c.soon = time.After(wakingEach)
	}
}

func (c *cycle) refresh(i int) {
	if c.busy[i] || c.active[i] != nil || c.retired[i] {
		return
	}
	probe, stop := context.WithTimeout(c.ctx, 3*time.Second)
	r := &observation{stop: stop, ready: make(chan struct{})}
	c.active[i] = r
	go func() {
		r.values = c.targets[i].Device.Observe(probe)
		if probe.Err() != nil {
			r.values = nil
		}
		close(r.ready)
		// The loop drains all completed reads. One wakeup covers them all.
		select {
		case c.wake <- struct{}{}:
		default:
		}
	}()
}

func (c *cycle) refreshAll() {
	for i := range c.targets {
		if len(c.targets[i].Fields) > 0 {
			c.refresh(i)
		}
	}
}

func (c *cycle) interrupt(i int) {
	if r := c.active[i]; r != nil {
		r.stop()
		<-r.ready
		delete(c.active, i)
	}
}

func (c *cycle) finish() {
	for _, r := range c.active {
		r.stop()
	}
	for _, r := range c.active {
		<-r.ready
	}
}

func (c *cycle) publishReady() error {
	for i, r := range c.active {
		select {
		case <-r.ready:
			c.interrupt(i)
			if r.discard {
				// If the press timed out during cancellation we still owe
				// Home Assistant a reading.
				if len(c.waiting) == 0 {
					c.refresh(i)
				}
				continue
			}
			if err := c.report(c.ctx, c.bus, i, r.values); err != nil {
				c.online = false
				return err
			}
			if r.values["power"] == "ON" {
				delete(c.waking, i)
			}
			if d, ok := c.targets[i].Device.(Shower); ok {
				d.Shown(r.values)
			}
		default:
		}
	}
	if err := c.dispatch(); err != nil {
		return err
	}
	if len(c.active) == 0 {
		return c.changed(c.ctx, c.bus, c.Availability, "online")
	}
	return nil
}

// The three-second age limit is for starting. A reviewed scene has
// the same budget as a timer, including its own wait-tv steps.
func (f entity) limit(payload string) time.Duration {
	switch {
	case f.Component == "scene":
		return 5 * time.Minute
	case f.Key == "power" && payload == "ON":
		return time.Minute
	default:
		return 8 * time.Second
	}
}

// Serve runs a standalone session. Run reuses the slots across reconnects.
func (x *Bridge) Serve(ctx context.Context, s Session, interval time.Duration) error {
	w := newWrites(len(x.targets))
	defer w.join()
	return x.serve(ctx, s, interval, w)
}

func (x *Bridge) serve(ctx context.Context, s Session, interval time.Duration, w *writes) error {
	defer s.Close()
	if interval < 10*time.Second {
		return errors.New("poll at most once per ten seconds")
	}
	defer func() {
		short, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = x.Shutdown(short, s)
	}()
	// The broker can deliver a press as soon as we subscribe, while
	// discovery is still being published. Count a sleep in that gap too.
	clock := clocks{start: now()}
	if err := x.start(ctx, s); err != nil {
		return err
	}
	c := x.session(ctx, s, w)
	c.lost = s.Lost()
	defer c.finish()
	if x.connected != nil {
		x.connected()
	}
	if err := c.initialRead(); err != nil {
		return err
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		if clock.slept() {
			return ErrLink
		}
		select {
		case <-s.Lost():
			return ErrLink
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
			c.refreshAll()
		case <-c.again:
			c.again = nil
			if err := c.welcome(); err != nil {
				return err
			}
		case <-c.soon:
			c.soon = nil
			for i := range c.waking {
				c.refresh(i)
			}
			c.lookSoon()
		case result := <-c.done:
			if err := c.complete(result); err != nil {
				return err
			}
		case <-c.wake:
			if err := c.publishReady(); err != nil {
				return err
			}
		case m, ok := <-s.Messages():
			if !ok {
				return ErrLink
			}
			select {
			case <-s.Lost():
				return ErrLink
			default:
			}
			// What was sent before the computer slept arrives now, and looks new. The
			// next session has other command topics.
			if clock.slept() {
				return ErrLink
			}
			if err := c.enqueue(m); err != nil && !errors.Is(err, ErrRefused) {
				return err
			}
		}
	}
}
