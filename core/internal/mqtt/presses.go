package mqtt

import (
	"context"
	"errors"
	"slices"
	"time"
)

// The session loop alone orders presses, reserves devices and publishes.
// Only Set runs in a worker. An accepted scene can outlive a broker
// connection, but a press waiting its turn belongs to that connection.
type press struct {
	field  entity
	msg    Message
	owners []int
}

type reply struct {
	press
	err error
}

// One slot per target, shared across clean sessions of the service. Only
// running actions cross a reconnect; the completion is a request to read
// the actual device again, never to replay the action.
type writes struct {
	busy    []bool
	done    chan reply
	running int
}

func newWrites(n int) *writes {
	return &writes{busy: make([]bool, n), done: make(chan reply, n)}
}

func (w *writes) release(r reply) {
	w.running--
	for _, i := range r.owners {
		w.busy[i] = false
	}
}

func (w *writes) join() {
	for w.running > 0 {
		w.release(<-w.done)
	}
}

const maxWaiting = 8

func (x *Bridge) refuse(f entity, why string) {
	if x.notify == nil || time.Since(x.refused[f.command]) <= refusalsApart {
		return
	}
	x.refused[f.command] = time.Now()
	x.notify(why + ": " + x.targets[f.target].Name + " " + f.Key)
}

func (c *cycle) enqueue(m Message) error {
	if !c.online || c.ctx.Err() != nil {
		return ErrRefused
	}
	if old, ok := c.commands[m.dropped]; ok {
		c.refuse(old, "dropped oldest waiting command")
	}
	if m.Topic == birth && m.Payload == "online" {
		if m.Retained {
			return nil
		}
		return c.welcome()
	}
	f, err := c.command(m)
	if errors.Is(err, ErrReview) {
		if err := c.retire(c.ctx, c.bus, f.target); err != nil {
			return err
		}
		return ErrRefused
	}
	if err != nil {
		if seen, ok := c.commands[m.Topic]; ok {
			c.refuse(seen, "refused command")
		}
		return err
	}
	// The newest slider position takes its own place after intervening
	// presses. A party holding down a button can't take another room's slots.
	n, oldest := 0, -1
	for i, q := range c.waiting {
		if q.field.target != f.target {
			continue
		}
		if f.Key == "volume" && q.field.Key == f.Key {
			c.waiting = slices.Delete(c.waiting, i, i+1)
			break
		}
		if oldest < 0 {
			oldest = i
		}
		n++
	}
	if n == maxWaiting {
		c.refuse(c.waiting[oldest].field, "dropped oldest waiting command")
		c.waiting = slices.Delete(c.waiting, oldest, oldest+1)
	}
	c.waiting = append(c.waiting, press{field: f, msg: m, owners: c.owners(f)})
	return c.dispatch()
}

func (c *cycle) owners(f entity) []int {
	out := []int{f.target}
	t := c.targets[f.target]
	if f.Component == "scene" && len(t.Uses) == 0 {
		// A device without a scene plan may touch any reviewed room.
		for i := range c.targets {
			if i != f.target {
				out = append(out, i)
			}
		}
		return out
	}
	for i, d := range c.targets {
		if i != f.target && slices.Contains(t.Uses, d.Kind+"/"+d.Name) {
			out = append(out, i)
		}
	}
	return out
}

// Earlier presses reserve their place on every device they use. Drain a
// cancelled observation on its wakeup: even a slow socket close must not
// hold up commands for a different TV.
func (c *cycle) dispatch() error {
	if len(c.waiting) == 0 {
		return nil
	}
	blocked := slices.Clone(c.busy)
	waiting := c.waiting[:0]
	for _, p := range c.waiting {
		if c.retired[p.field.target] {
			continue
		}
		if !p.msg.fresh() {
			c.refuse(p.field, "refused command")
			for _, i := range p.owners {
				c.refresh(i)
			}
			continue
		}
		ready := true
		for _, i := range p.owners {
			if blocked[i] {
				ready = false
			}
			blocked[i] = true
			if r := c.active[i]; r != nil {
				r.discard = true
				r.stop()
				ready = false
			}
		}
		if !ready {
			waiting = append(waiting, p)
			continue
		}
		if c.ctx.Err() != nil {
			return c.ctx.Err()
		}
		select {
		case <-c.lost:
			return ErrLink
		default:
		}
		if !c.authorized(p.field.target) {
			if err := c.retire(c.ctx, c.bus, p.field.target); err != nil {
				return err
			}
			continue
		}
		for _, i := range p.owners {
			c.busy[i] = true
		}
		c.running++
		go c.execute(p)
	}
	c.waiting = waiting
	return nil
}

func (c *cycle) execute(p press) {
	f, v := p.field, p.msg.Payload
	// A link loss doesn't undo an action already started. Only service
	// stop or the action's own timeout may cut a reviewed scene short.
	select {
	case <-c.lost:
		c.done <- reply{p, ErrLink}
		return
	default:
	}
	// The final identity check can itself wait on the settings lock.
	// Age the press right up to the write, including a suspend in that gap.
	if !p.msg.fresh() || c.ctx.Err() != nil {
		c.done <- reply{p, ErrRefused}
		return
	}
	ctx, stop := context.WithTimeout(c.ctx, f.limit(v))
	defer stop()
	err := c.targets[f.target].Device.Set(ctx, f.Key, v)
	c.done <- reply{p, err}
}

func (c *cycle) complete(r reply) error {
	c.release(r)
	if r.err != nil && !errors.Is(r.err, ErrLink) {
		why := Because("refused command")
		errors.As(r.err, &why)
		c.refuse(r.field, string(why))
	}
	if errors.Is(r.err, ErrReview) {
		if err := c.retire(c.ctx, c.bus, r.field.target); err != nil {
			return err
		}
	}
	if err := c.dispatch(); err != nil {
		return err
	}
	if r.field.Key == "power" {
		delete(c.waking, r.field.target)
		if r.err == nil && r.msg.Payload == "ON" {
			c.waking[r.field.target] = time.Now().Add(wakingFor)
			c.lookSoon()
		}
	}
	// A failure can mean a lost reply. Ask, even then.
	for _, i := range r.owners {
		c.refresh(i)
	}
	return nil
}
