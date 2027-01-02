package rooms

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// Preview is what a cast to these speakers would change. Nothing is changed for it.
func (h *House) Preview(ctx context.Context, w Wish) (*Preview, error) {
	if err := h.lock(ctx); err != nil { // what's being changed now is over first
		return nil, err
	}
	defer h.unlock()
	s, err := h.look(ctx, w)
	if err != nil {
		return nil, err
	}
	return h.preview(ctx, s, h.asBefore(ctx, s))
}

// asBefore is how the groups are for a new cast: those of an earlier one go back first. What a speaker that doesn't answer
// keeps of them by then is nobody's, and not to be asked about.
func (h *House) asBefore(ctx context.Context, s *seen) groups {
	rec := h.record()
	if rec == nil || rec.stands(s) {
		return s.groups
	}
	var moved []string
	for r := rec; r != nil; r = r.Earlier {
		moved = append(moved, r.Moved...)
	}
	has, _ := h.has(ctx, s, moved)
	return s.groups.returned(rec, has)
}

// stands is whether the rooms of a wish play together for an earlier cast already.
func (r *record) stands(s *seen) bool {
	_, steps := s.groups.together(s.named)
	return same(r.ids(), s.named) && len(steps) == 0
}

// preview is what changes when the groups are like this by then.
func (h *House) preview(ctx context.Context, s *seen, now groups) (*Preview, error) {
	leader, steps := now.together(s.named)
	p := &Preview{Rooms: s.called(s.named), Leaves: []Leaving{}, Stops: []string{}, Without: append([]string{}, s.without...),
		Leads: s.at[leader].Info().Host, Addresses: s.addresses()}
	p.Groups = len(steps) > 0
	for _, group := range now {
		if those := without(group, s.named); len(those) > 0 && len(those) < len(group) {
			p.Leaves = append(p.Leaves, Leaving{s.called(without(group, those)), s.called(those)})
		}
	}
	has, errs := h.has(ctx, s, s.named)
	var stops []string
	for _, id := range s.named {
		lead := s.groups.with(id)[0]
		if err := errs[lead]; err != nil && slices.Contains(s.named, lead) {
			return nil, err
		}
		if on := has[lead]; on.plays && on.whose == Others {
			stops = append(stops, id)
		}
	}
	p.Stops = append(p.Stops, s.called(stops)...)
	if p.Groups {
		p.groups = key(s.named, now, nil)
	}
	if p.Groups || len(stops) > 0 {
		p.Key = key(s.named, now, stops)
	}
	return p, nil
}

// Take has the speakers play together, and nobody else with them. When that changes something that nobody has said yes
// to, nothing is changed, and the error is an *Asks. Whatever comes of it, Leave is for the end.
func (h *House) Take(ctx context.Context, stay int, w Wish) (*Group, error) {
	if err := h.lock(ctx); err != nil {
		return nil, err
	}
	defer h.unlock()
	if !h.newest(stay) {
		return nil, errNewer
	}
	s, err := h.look(ctx, w)
	if err != nil {
		return nil, err
	}
	rec := h.record()
	stands := rec != nil && rec.stands(s)
	now := h.asBefore(ctx, s)
	p, err := h.agreed(ctx, s, now, w.Yes) // by what plays there before any room goes back to others, which may play something
	if err != nil {
		return nil, err
	}
	if rec != nil && !stands { // an earlier cast's groups: they go back before new ones are made
		back := h.restore(ctx)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if back.Err != nil { // the new one comes first, and what's left goes back after it
			h.log("WARN", "the groups of "+textfmt.And(h.Names())+" aren't all back before another cast: "+back.Err.Error())
		}
		if s, err = h.look(ctx, w); err != nil {
			return nil, err
		}
		if then := h.asBefore(ctx, s); key(s.named, then, nil) != key(s.named, now, nil) { // somebody has changed them since
			if p, err = h.agreed(ctx, s, then, w.Yes); err != nil {
				return nil, err
			}
		}
	}
	leader, steps := s.groups.together(s.named)
	if !stands && len(steps) > 0 {
		rec = &record{Before: s.groups, Leader: leader, Key: p.groups, Earlier: h.record()}
		if rec.Earlier != nil { // which rooms are together there is this one's doing from now on
			rec.Earlier = rec.Earlier.copy()
			rec.Earlier.Joined = nil
		}
		for _, id := range s.named {
			rec.Rooms = append(rec.Rooms, Room{ID: id, Speaker: s.configs[id]})
		}
		for _, step := range steps {
			if err := h.step(ctx, s, rec, step); err != nil {
				return nil, err
			}
		}
		rec.Doing, rec.From = "", nil
		if err := h.keep(rec.copy()); err != nil {
			return nil, err
		}
	}
	g := &Group{Key: p.groups, h: h, named: s.named, names: p.Rooms, seen: s, lead: leader}
	if stands {
		g.Key = rec.Key
	}
	return g, nil
}

// agreed is what changes when somebody has said yes to just that. Else the error is an *Asks.
func (h *House) agreed(ctx context.Context, s *seen, now groups, yes string) (*Preview, error) {
	p, err := h.preview(ctx, s, now)
	if err == nil && !p.Allowed(yes) {
		err = &Asks{p}
	}
	return p, err
}

func (h *House) newest(stay int) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return stay == h.stay
}

func (r *record) copy() *record {
	c := *r
	c.Moved, c.Joined = slices.Clone(r.Moved), slices.Clone(r.Joined)
	return &c
}

// step does one of the changes, and writes it down first. Then it looks whether the named rooms are as they should be.
func (h *House) step(ctx context.Context, s *seen, rec *record, do step) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if rec.Doing, rec.From = do.room, s.groups.with(do.room); !slices.Contains(rec.Moved, do.room) {
		rec.Moved = append(rec.Moved, do.room)
	}
	if err := h.keep(rec.copy()); err != nil {
		return err
	}
	want := s.groups.after(do)
	if err := s.does(ctx, do); err != nil {
		if ctx.Err() == nil && !errors.Is(err, device.ErrNoAnswer) { // it said no, so it still is
			rec.From = nil
			err = errors.Join(err, h.keep(rec.copy()))
		}
		return err
	}
	if err := s.until(ctx, s.as(want)); err != nil {
		return err
	}
	if !s.as(want)(s.groups) {
		return errChanged
	}
	if do.to != "" {
		rec.Joined = append(rec.Joined, do.room)
	}
	return nil
}

// as is whether the named rooms are in the groups that are wanted.
func (s *seen) as(want groups) func(now groups) bool {
	return func(now groups) bool {
		return !slices.ContainsFunc(s.named, func(id string) bool { return !same(now.with(id), want.with(id)) })
	}
}

func (s *seen) does(ctx context.Context, do step) error {
	this := s.at[do.room]
	if this == nil {
		return device.Errorf(device.ErrBadReply, "the speakers don't say where "+s.names[do.room]+" is")
	}
	if do.to == "" {
		return this.Leave(ctx)
	}
	other := s.at[do.to]
	if other == nil {
		return device.Errorf(device.ErrBadReply, "the speakers don't say where "+s.names[do.to]+" is")
	}
	return this.Join(ctx, other)
}

// Leave is for a cast that's over: the groups are put back, unless another cast to speakers has come since. What can't be
// put back now, or not before ctx is done, is put back later (Due).
func (h *House) Leave(ctx context.Context, stay int) *Back {
	h.mu.Lock()
	if stay != h.stay {
		h.mu.Unlock()
		return &Back{}
	}
	h.over, h.next = true, time.Time{}
	h.mu.Unlock()
	return h.Return(ctx)
}

// Return puts back what's left to put back, when no cast is on (Due).
func (h *House) Return(ctx context.Context) *Back {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	h.mu.Lock()
	if h.rec == nil || !h.over {
		h.mu.Unlock()
		return &Back{}
	}
	mine := h.ends == nil
	if mine {
		h.ends = cancel // for Arrive
	}
	h.mu.Unlock()
	back := &Back{}
	if back.Err = h.lock(ctx); back.Err == nil {
		if mine { // else it has just been done
			back = h.restore(ctx)
		}
		h.unlock()
	}
	if mine {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.ends, h.next = nil, time.Now().Add(triesAgain<<min(h.tries, 5))
		h.tries++
	}
	return back
}

// restore does it. The speakers are held (h.lock).
func (h *House) restore(ctx context.Context) *Back {
	rec := h.record()
	if rec == nil {
		return &Back{}
	}
	rec = rec.copy()
	w := Wish{All: true}
	for _, room := range rec.Rooms {
		w.Named = append(w.Named, room.Speaker)
	}
	s, err := h.look(ctx, w)
	if err != nil {
		return &Back{Err: err}
	}
	if rec.From != nil { // the last change was given up, and may come yet
		if err := s.until(ctx, func(now groups) bool { return !same(now.with(rec.Doing), rec.From) }); err != nil {
			return &Back{Err: err}
		}
	}
	h.quiet(ctx, s)
	has, _ := h.has(ctx, s, rec.Moved)
	steps, but := s.groups.back(rec, has)
	var failed []string
	now := s.groups
	for i, do := range steps {
		if slices.Contains(failed, do.room) || slices.Contains(but.taken, do.room) {
			continue
		}
		if slices.ContainsFunc(steps[i:], func(o step) bool { return o.room == do.room && slices.Contains(failed, o.to) }) {
			failed = append(failed, do.room) // it waits for the one that it belongs with
			continue
		}
		if !same(s.groups.with(do.room), now.with(do.room)) || !same(s.groups.with(do.to), now.with(do.to)) {
			but.taken, but.alone = append(but.taken, do.room), without(but.alone, []string{do.room}) // right now
			now = s.groups
			continue
		}
		rec.Doing, rec.From = do.room, s.groups.with(do.room)
		if wrong := errors.Join(h.keep(rec.copy()), ctx.Err()); wrong != nil {
			return &Back{Err: wrong}
		}
		rec.Joined = without(rec.Joined, []string{do.room})
		if wrong := s.does(ctx, do); wrong != nil {
			if err, failed = wrong, append(failed, do.room); ctx.Err() != nil {
				return &Back{Err: ctx.Err()}
			}
			if wrong = s.again(ctx); wrong != nil {
				return &Back{Err: wrong}
			}
			now = s.groups
			continue
		}
		if last := !slices.ContainsFunc(steps[i+1:], func(o step) bool { return o.room == do.room }); last {
			rec.Moved = without(rec.Moved, []string{do.room})
		}
		now = now.after(do)
		if wrong := s.until(ctx, s.as(now)); wrong != nil {
			return &Back{Err: wrong}
		}
	}
	back := &Back{Words: but.words(s.called)}
	if len(failed) > 0 {
		rec.Moved, rec.Doing, rec.From = failed, "", nil
		back.Err = errors.Join(err, h.keep(rec))
		return back
	}
	if back.Err = h.keep(rec.Earlier); back.Err == nil && rec.Earlier != nil {
		more := h.restore(ctx)
		back.Words, back.Err = append(back.Words, more.Words...), more.Err
	}
	return back
}

// quiet stops what the cast still plays, as when its service ended without a word. What somebody else plays goes on.
func (h *House) quiet(ctx context.Context, s *seen) {
	has, _ := h.has(ctx, s, s.named)
	for lead, on := range has {
		if on.whose == Ours && on.plays {
			if err := s.at[lead].Stop(ctx); err != nil { // it has no more of it to fetch, so it ends by itself
				h.log("INFO", "the speakers didn't stop: "+err.Error())
			}
		}
	}
}
