package rooms

import (
	"cmp"
	"slices"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// groups are the rooms that play together, by their ids. The room that leads a group is its first.
type groups [][]string

// with is the group that a room is in, nil for a room that isn't in the system.
func (g groups) with(id string) []string {
	for _, group := range g {
		if slices.Contains(group, id) {
			return group
		}
	}
	return nil
}

// leads is whether others follow the room.
func (g groups) leads(id string) bool {
	group := g.with(id)
	return len(group) > 1 && group[0] == id
}

// step is one change: the room plays along with another one from then on, or on its own (to is "").
type step struct{ room, to string }

// after is how the groups are once that's done. When the room that led a group leaves it, the next one leads.
func (g groups) after(s step) groups {
	var out groups
	alone := true
	for _, group := range g {
		group = without(group, []string{s.room})
		if s.to != "" && slices.Contains(group, s.to) {
			group, alone = append(group, s.room), false
		}
		if len(group) > 0 {
			out = append(out, group)
		}
	}
	if alone {
		out = append(out, []string{s.room})
	}
	return out
}

// within is whether all of these are among those.
func within(these, those []string) bool {
	return !slices.ContainsFunc(these, func(id string) bool { return !slices.Contains(those, id) })
}

func same(a, b []string) bool { return len(a) == len(b) && within(a, b) }

// without are these but for those.
func without(these, those []string) []string {
	return slices.DeleteFunc(slices.Clone(these), func(id string) bool { return slices.Contains(those, id) })
}

// followersFirst has those that lead others come last: by then nobody may follow them any more.
func (g groups) followersFirst(ids []string) []string {
	rank := func(id string) int {
		if g.leads(id) {
			return 1
		}
		return 0
	}
	ids = slices.Clone(ids)
	slices.SortStableFunc(ids, func(a, b string) int { return cmp.Compare(rank(a), rank(b)) })
	return ids
}

// together is what changes for these rooms to play together, and no others with them, and which of them leads. The
// largest group that has only rooms of these stays as it is, and the others join it. When there's none, the first
// room leaves its group for that. A room that isn't among these is never told anything.
func (g groups) together(named []string) (leader string, steps []step) {
	leader = named[0]
	size := 0
	for _, id := range named {
		if group := g.with(id); len(group) > size && within(group, named) {
			leader, size = group[0], len(group)
		}
	}
	now := g
	do := func(s step) { steps, now = append(steps, s), now.after(s) }
	if size == 0 {
		do(step{leader, ""})
	}
	for _, id := range g.followersFirst(named) {
		if slices.Contains(now.with(id), leader) {
			continue
		}
		if now.leads(id) { // what becomes of those that follow it, if it joined another one, isn't written down
			do(step{id, ""})
		}
		do(step{id, leader})
	}
	return leader, steps
}

// Room is a speaker of a cast, and the room that it is.
type Room struct {
	ID      string               `json:"id"`
	Speaker device.SpeakerConfig `json:"speaker"`
}

// record is what was changed for a cast, so that it can be put back.
type record struct {
	Base   string   `json:"base"`   // as the addresses begin that they were given: "192.0.2.5:8765", or "" for none yet
	Rooms  []Room   `json:"rooms"`  // those of the cast
	Before groups   `json:"before"` // the groups that they were in
	Leader string   `json:"leader"` // the one that leads them
	Moved  []string `json:"moved"`  // the rooms whose group was changed, and isn't back yet
	Joined []string `json:"joined"` // those of them that were put with the leader, and were seen there
	Key    string   `json:"key"`    // what somebody has said yes to (Group)
	Doing  string   `json:"doing"`  // the one that's being changed: it may be on its own for now
	From   []string `json:"from"`   // and the group that it was in, while nobody knows whether it still is
	// Earlier is what a speaker that didn't answer has kept of the cast before: it goes back after this one
	Earlier *record `json:"earlier,omitempty"`
}

// names are the speakers whose groups it has changed, and then those of the casts before.
func (r *record) names() (names []string) {
	for ; r != nil; r = r.Earlier {
		for _, room := range r.Rooms {
			if name := called(room.Speaker); !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	return names
}

func (r *record) ids() []string {
	var ids []string
	for _, room := range r.Rooms {
		ids = append(ids, room.ID)
	}
	return ids
}

// grouped are the rooms that it had put together, of those that are there now.
func (r *record) grouped(now groups) []string {
	group := []string{r.Leader}
	if kept := r.Before.with(r.Leader); within(kept, r.ids()) {
		group = slices.Clone(kept)
	}
	for _, id := range r.Joined {
		if !slices.Contains(group, id) {
			group = append(group, id)
		}
	}
	return slices.DeleteFunc(group, func(id string) bool { return id == r.Doing || now.with(id) == nil })
}

// seen notes which rooms are with the one that led them when they're to go back: whoever takes them away from there later
// is somebody else.
func (r *record) seen(now groups) {
	for _, id := range without(r.Moved, r.Joined) {
		if slices.Contains(now.with(r.Leader), id) {
			r.Joined = append(r.Joined, id)
		}
	}
}

// parted is the record, and those of the casts before, when a cast has a room leave its group: who isn't with the one that
// led them then wasn't taken out by somebody else.
func (r *record) parted(now groups, room string) *record {
	if r == nil {
		return nil
	}
	r, gone := r.copy(), []string{room}
	if room == r.Leader {
		gone = now.with(room)
	}
	r.Joined, r.Earlier = without(r.Joined, gone), r.Earlier.parted(now, room)
	return r
}

// forgets is the record without rooms that stay where somebody else has put them: nil when none is left.
func (r *record) forgets(ids []string) *record {
	if r == nil {
		return nil
	}
	r = r.copy()
	r.Moved, r.Earlier = without(r.Moved, ids), r.Earlier.forgets(ids)
	if len(r.Moved) == 0 {
		return r.Earlier
	}
	return r
}

// on is what a group has on, as the room that leads it says.
type on struct {
	whose Whose
	plays bool // now: it isn't paused or stopped
}

// Whose is who has given a group what it has on.
type Whose int

const (
	Nobodys Whose = iota // nothing is on, or something that was stopped
	Ours                 // this cast, stopped or not
	Others
)

// stays are the rooms that aren't put back to where they were.
type stays struct {
	alone []string // the group that they were in has changed: each of them plays on its own then
	taken []string // somebody has put them into another group since, or has taken them out of ours
	used  []string // somebody plays something else there
}

// back is how the rooms that were moved go back to where they were. What somebody has changed since stays as it is.
// has is what each group has on, by the room that leads it.
func (g groups) back(r *record, has map[string]on) (steps []step, but stays) {
	named, grouped := r.ids(), r.grouped(g)
	wanted := r.Before.returned(r.Earlier, nil) // once an earlier cast's are back too: they come after this one's
	with := func(id string) (was, found []string) {
		found = r.Before.with(id)
		return without(found, without(found, wanted.with(id))), found
	}
	goes := map[string]string{} // whom each of them joins: "" for nobody
	for _, id := range r.Moved {
		was, found := with(id)
		is := g.with(id)
		rest := without(was, r.Moved) // those that stayed where they were or are back, but for any that's off now
		rest = slices.DeleteFunc(rest, func(id string) bool { return g.with(id) == nil })
		asTheyWere := func(now []string) bool {
			return len(rest) > 0 && within(rest, now) && (within(now, found) || within(now, wanted.with(id)))
		}
		switch {
		case is == nil || same(is, was) || asTheyWere(is): // it's off, or it's back, or never left
		case same(is, found), r.Earlier != nil && within(is, found) && !within(is, named): // it never left what an earlier cast had left
		case !within(is, named), len(is) == 1 && len(grouped) > 1 && slices.Contains(grouped, id) && has[id].whose != Ours:
			but.taken = append(but.taken, id)
		case r.Base != "" && has[is[0]].whose == Others: // (until they were given anything, it's what the leader had before)
			but.used = append(but.used, id)
		case len(rest) > 0 && asTheyWere(g.with(rest[0])):
			goes[id] = rest[0]
		case len(was) == 1 || within(was, r.Moved) && was[0] == id:
			goes[id] = ""
		case within(was, r.Moved):
			goes[id] = was[0]
		default:
			goes[id] = ""
			but.alone = append(but.alone, id)
		}
	}
	now := g
	do := func(s step) { steps, now = append(steps, s), now.after(s) }
	order := g.followersFirst(r.Moved)
	for _, id := range order {
		if to := goes[id]; slices.Contains(r.Moved, to) { // the one that led them all
			if _, leads := goes[to]; !leads {
				goes[id] = ""
				but.alone = append(but.alone, id)
			}
		}
		was, _ := with(id)
		if to, moves := goes[id]; moves && to == "" && len(now.with(id)) > 1 && !(now.leads(id) && within(now.with(id), was)) {
			do(step{id, ""}) // (but for the one that led them, and has some of them back already)
		}
	}
	for _, id := range order {
		to := goes[id]
		if to == "" || slices.Contains(now.with(id), to) {
			continue
		}
		if now.leads(id) {
			do(step{id, ""})
		}
		do(step{id, to})
	}
	return steps, but
}

// returned is how the groups are once what r and the casts before it have changed is back.
func (g groups) returned(r *record, has map[string]on) groups {
	for r != nil {
		steps, but := g.back(r, has)
		r = r.Earlier.forgets(slices.Concat(but.taken, but.used))
		for _, step := range steps {
			r, g = r.parted(g, step.room), g.after(step)
		}
	}
	return g
}
