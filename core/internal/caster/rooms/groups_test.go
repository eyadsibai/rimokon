package rooms

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// of reads groups as they're written here, each room a letter and the one that leads first: "AB C".
func of(text string) (g groups) {
	for _, group := range strings.Fields(text) {
		g = append(g, strings.Split(group, ""))
	}
	return g
}

func (g groups) String() string {
	var all []string
	for _, group := range g {
		all = append(all, strings.Join(group, ""))
	}
	slices.Sort(all)
	return strings.Join(all, " ")
}

func (s step) String() string {
	if s.to == "" {
		return s.room
	}
	return s.room + ">" + s.to
}

func said(steps []step) string {
	var all []string
	for _, s := range steps {
		all = append(all, s.String())
	}
	return strings.Join(all, " ")
}

// asSets is who plays with whom, whoever leads them.
func (g groups) asSets() string {
	var sets groups
	for _, group := range g {
		sets = append(sets, slices.Sorted(slices.Values(group)))
	}
	return sets.String()
}

func TestWhatChangesForRoomsToPlayTogether(t *testing.T) {
	for _, tc := range []struct{ now, named, leads, steps, then string }{
		{"A", "A", "A", "", "A"},
		{"A B C", "A", "A", "", "A B C"},
		{"A B C", "AB", "A", "B>A", "AB C"},
		{"A B C", "BA", "B", "A>B", "BA C"},
		{"AB C", "AB", "A", "", "AB C"},              // they do so already, whichever was named first
		{"AB C", "BA", "A", "", "AB C"},              // and the one that leads them goes on doing so
		{"AB C", "ABC", "A", "C>A", "ABC"},           // the group stays, and the others join it
		{"AB C", "CAB", "A", "C>A", "ABC"},           // the same
		{"AB CDE", "ABCDE", "C", "B>C A>C", "CDEBA"}, // the largest one stays; A goes last, as B follows it
		{"AB C", "B", "B", "B", "A B C"},             // out of a group with a room that wasn't named
		{"AB C", "A", "A", "A", "A B C"},             // B goes on without the one that led it
		{"ABC D", "BD", "D", "B>D", "AC DB"},         // D is alone, so it leads
		{"ABC DE", "BE", "B", "B E>B", "AC D BE"},    // both are in a group with others
		{"ABC DE", "AD", "A", "A D D>A", "AD BC E"},  // D leads E, so it leaves first
		{"ABC DEF", "ADE", "A", "A E>A D D>A", "AED BC F"},
	} {
		g := of(tc.now)
		leads, steps := g.together(strings.Split(tc.named, ""))
		then := g
		for _, s := range steps {
			then = then.after(s)
		}
		if leads != tc.leads || said(steps) != tc.steps || then.asSets() != of(tc.then).asSets() {
			t.Errorf("%s, for %s: %s leads, %q, then %s; want %s, %q, %s", tc.now, tc.named, leads, said(steps), then, tc.leads, tc.steps, tc.then)
		}
		if g.String() != of(tc.now).String() {
			t.Errorf("%s was changed to %s", tc.now, g)
		}
	}
}

// taken is a record of a cast to these rooms, and the groups after the first n of its steps. With half, the next one
// is under way.
func taken(now groups, named []string, n int, half bool) (*record, groups) {
	leader, steps := now.together(named)
	r := &record{Base: "192.0.2.5:8765", Before: now, Leader: leader}
	for _, id := range named {
		r.Rooms = append(r.Rooms, Room{ID: id})
	}
	g := now
	for i, s := range steps {
		if i == n && !half || i > n {
			return r, g
		}
		if r.Doing = s.room; !slices.Contains(r.Moved, s.room) {
			r.Moved = append(r.Moved, s.room)
		}
		if i < n {
			if g = g.after(s); s.to != "" && i < n-1 { // (the last one isn't written down yet)
				r.Joined = append(r.Joined, s.room)
			}
		}
	}
	if n > len(steps) {
		r.Doing = ""
	}
	return r, g
}

func put(g groups, steps []step) groups {
	for _, s := range steps {
		g = g.after(s)
	}
	return g
}

func TestWhatGoesBack(t *testing.T) {
	for _, tc := range []struct {
		before, named, since, steps, then, but string
		on                                     map[string]on
	}{
		{before: "A B C", named: "AB", since: "AB C", steps: "B", then: "A B C"},
		{before: "AC B", named: "AB", since: "BA C", steps: "A>C", then: "B CA"},
		{before: "CA B", named: "AB", since: "BA C", steps: "A>C", then: "B CA"},
		{before: "AB CDE F", named: "ABCDE", since: "CDEBA F", steps: "A B>A", then: "AB CDE F"},
		{before: "AB CDE F", named: "ABCDE", since: "CDE AB F", steps: "", then: "AB CDE F"},
		{before: "ACD B E", named: "AB", since: "BA CD E", steps: "A>C", then: "CDA B E"},
		// C and D aren't as they were: A is on its own then
		{before: "ACD B E", named: "AB", since: "BA CDE", steps: "A", then: "B A CDE", but: "alone A"},
		{before: "ACD B E", named: "AB", since: "BA C D E", steps: "A", then: "B A C D E", but: "alone A"},
		// D is off by now, and C is there
		{before: "ACD B", named: "AB", since: "BA C", steps: "A>C", then: "B CA"},
		// all that it was with are off
		{before: "AC B", named: "AB", since: "BA", steps: "A", then: "B A", but: "alone A"},
		// somebody has added E to the group of the cast
		{before: "AC B E", named: "AB", since: "BAE C", steps: "", then: "BAE C", but: "taken A"},
		// somebody has taken A out of it, or has put it with E
		{before: "AC B E", named: "AB", since: "B A C E", steps: "", then: "B A C E", but: "taken A"},
		{before: "AC B E", named: "AB", since: "B AE C", steps: "", then: "B AE C", but: "taken A"},
		// somebody has put it back
		{before: "AC B E", named: "AB", since: "B AC E", steps: "", then: "B AC E"},
		// B was taken out. A is where the cast had it, and still has its sound
		{before: "AC BD", named: "AB", since: "A B C D", steps: "A>C", then: "CA B D", but: "taken B", on: map[string]on{"A": {whose: Ours}}},
		// somebody plays something else on them
		{before: "A B C", named: "AB", since: "AB C", steps: "", then: "AB C", but: "used B", on: map[string]on{"A": {whose: Others}}},
		{before: "A B C", named: "AB", since: "AB C", steps: "B", then: "A B C", on: map[string]on{"A": {whose: Ours, plays: true}}},
		// B, which led C, was taken by somebody: C doesn't follow it there
		{before: "BC ADE F", named: "ABCDE", since: "ADEC BF", steps: "C", then: "ADE C BF", but: "alone C; taken B"},
	} {
		named := strings.Split(tc.named, "")
		_, steps := of(tc.before).together(named)
		r, _ := taken(of(tc.before), named, len(steps)+1, false)
		back, but := of(tc.since).back(r, tc.on)
		var stay []string
		for _, s := range []struct {
			what string
			ids  []string
		}{{"alone", but.alone}, {"taken", but.taken}, {"used", but.used}} {
			if len(s.ids) > 0 {
				stay = append(stay, s.what+" "+strings.Join(s.ids, ""))
			}
		}
		then := put(of(tc.since), back)
		if said(back) != tc.steps || strings.Join(stay, "; ") != tc.but || then.asSets() != of(tc.then).asSets() {
			t.Errorf("%s, for %s, since %s: %q, then %s, but %q; want %q, %s, %q", tc.before, tc.named, tc.since, said(back), then, strings.Join(stay, "; "),
				tc.steps, tc.then, tc.but)
		}
	}
}

// homes are all kinds of groups of up to six rooms.
func homes(n int, do func(g groups, named []string)) {
	r := rand.New(rand.NewPCG(1, uint64(n)))
	for range n {
		rooms := strings.Split("ABCDEF"[:1+r.IntN(6)], "")
		r.Shuffle(len(rooms), func(i, j int) { rooms[i], rooms[j] = rooms[j], rooms[i] })
		var g groups
		for _, room := range rooms {
			if i := r.IntN(len(g) + 1); i < len(g) {
				g[i] = append(g[i], room)
			} else {
				g = append(g, []string{room})
			}
		}
		r.Shuffle(len(rooms), func(i, j int) { rooms[i], rooms[j] = rooms[j], rooms[i] })
		do(g, rooms[:1+r.IntN(len(rooms))])
	}
}

// Wherever a cast was cut short, the rooms go back to the groups that they were in, and only the named ones are told.
func TestAllGoesBackWhereverItWasCutShort(t *testing.T) {
	homes(5000, func(before groups, named []string) {
		leader, steps := before.together(named)
		end := put(before, steps)
		if got := end.with(leader); !same(got, named) || got[0] != leader {
			t.Fatalf("%s, for %s: %s in the end, led by %s", before, named, end, leader)
		}
		for n := 0; n <= len(steps)+1; n++ {
			for _, half := range []bool{false, true} {
				r, now := taken(before, named, n, half)
				back, but := now.back(r, nil)
				what := fmt.Sprintf("%s, for %s, after %s (%v) %s", before, named, said(steps[:min(n, len(steps))]), half, now)
				if then := put(now, back); then.asSets() != before.asSets() || !reflect.DeepEqual(but, stays{}) {
					t.Fatalf("%s: %s, which is %s, and %+v", what, said(back), then, but)
				}
				if slices.ContainsFunc(back, func(s step) bool { return !slices.Contains(named, s.room) }) {
					t.Fatalf("%s: %s tells a room that wasn't named", what, said(back))
				}
				// and when putting it back is cut short too
				for i := range back {
					again := *r
					now := now
					for j, s := range back[:i+1] {
						again.Doing = s.room
						if j < i {
							again.Joined = without(again.Joined, []string{s.room})
							if now = now.after(s); !slices.ContainsFunc(back[j+1:], func(o step) bool { return o.room == s.room }) {
								again.Moved = without(again.Moved, []string{s.room})
							}
						}
					}
					rest, _ := now.back(&again, nil)
					if then := put(now, rest); then.asSets() != before.asSets() {
						t.Fatalf("%s: back with %s, cut short after %d in %s, and then %s, which is %s", what, said(back), i, now, said(rest), then)
					}
				}
			}
		}
	})
}

// What somebody has changed since stays as it is: no room is taken from others, or put with those that weren't asked.
func TestWhatSomebodyChangedStays(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 7))
	homes(5000, func(before groups, named []string) {
		_, steps := before.together(named)
		rec, now := taken(before, named, len(steps)+1, false)
		var rooms []string
		for _, group := range now {
			rooms = append(rooms, group...)
		}
		for range 1 + r.IntN(2) { // somebody takes a room out, or puts it with another one
			s := step{room: rooms[r.IntN(len(rooms))]}
			if to := rooms[r.IntN(len(rooms))]; to != s.room {
				s.to = to
			}
			now = now.after(s)
		}
		back, _ := now.back(rec, nil)
		then := now
		for _, s := range back {
			if !slices.Contains(named, s.room) {
				t.Fatalf("%s, for %s, since %s: %s tells a room that wasn't named", before, named, now, said(back))
			}
			if !within(then.with(s.room), named) {
				t.Fatalf("%s, for %s, since %s: %s takes %s from others", before, named, now, said(back), s.room)
			}
			if s.to != "" && !within(then.with(s.to), before.with(s.room)) {
				t.Fatalf("%s, for %s, since %s: %s puts %s with others than it was with", before, named, now, said(back), s.room)
			}
			then = then.after(s)
		}
	})
}
