package rooms

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
)

// Preview is what a cast changes in the speakers, for somebody to say yes to first.
type Preview struct {
	Key     string    `json:"key"`     // of just this: "" when nothing changes that anybody has to be asked about
	Rooms   []string  `json:"rooms"`   // where the sound is to be
	Groups  bool      `json:"groups"`  // these rooms aren't together now
	Leaves  []Leaving `json:"leaves"`  // the groups that some of them are taken out of
	Stops   []string  `json:"stops"`   // those of them that something plays in now
	Without []string  `json:"without"` // of all speakers, those that can't play along

	Leads     string   `json:"-"` // the address of the speaker that is to lead them
	Addresses []string `json:"-"` // those of all that were named
}

// Leaving is rooms that leave others, which go on without them.
type Leaving struct {
	Rooms []string `json:"rooms"`
	From  []string `json:"from"`
}

// Anything is a yes to whatever changes.
const Anything = "*"

// Allowed is whether that's a yes to this.
func (p *Preview) Allowed(yes string) bool { return p.Key == "" || yes == Anything || yes == p.Key }

// Lines say it, a sentence each.
func (p *Preview) Lines() (lines []string) {
	if p.Key == "" {
		return nil
	}
	if p.Groups && len(p.Rooms) > 1 {
		lines = append(lines, Names(p.Rooms)+" play together until this is over.")
	}
	for _, l := range p.Leaves {
		leave, go_, them := " leaves ", ", which goes on without ", "it."
		if len(l.Rooms) > 1 {
			leave, them = " leave ", "them."
		}
		if len(l.From) > 1 {
			go_ = ", which go on without "
		}
		lines = append(lines, Names(l.Rooms)+leave+Names(l.From)+go_+them)
	}
	switch len(p.Stops) {
	case 0:
	case 1:
		lines = append(lines, "Something else plays in "+p.Stops[0]+" now, and that stops.")
	default:
		lines = append(lines, "Something else plays in "+Names(p.Stops)+" now, and that stops there.")
	}
	return lines
}

// Names are these, as in "den, kitchen and bath".
func Names(names []string) string {
	if last := len(names) - 1; last > 0 {
		return strings.Join(names[:last], ", ") + " and " + names[last]
	}
	return strings.Join(names, "")
}

// Asks is a cast that nobody has said yes to yet.
type Asks struct{ *Preview }

func (a *Asks) Error() string {
	return strings.Join(a.Lines(), " ") + " To go on, add --yes"
}

// key tells one change from every other: by the rooms that were asked for, the groups that they're in now, and where
// something plays. Nobody's yes to one of them counts for another.
func key(named []string, now groups, stops []string) string {
	sorted := func(ids []string) string {
		ids = slices.Clone(ids)
		slices.Sort(ids)
		return strings.Join(ids, "+")
	}
	var all []string
	for _, group := range now {
		all = append(all, sorted(group))
	}
	slices.Sort(all)
	sum := sha256.Sum256(fmt.Appendf(nil, "%q %q %q", sorted(named), all, sorted(stops)))
	return fmt.Sprintf("%x", sum[:6])
}

// Back is what came of putting the groups back.
type Back struct {
	Words []string // what somebody has changed since, and isn't put back: a sentence each
	Err   error    // not all is done: it's tried again
}

func (b stays) words(called func([]string) []string) (words []string) {
	say := func(ids []string, one, more string) {
		switch names := called(ids); len(names) {
		case 0:
		case 1:
			words = append(words, Names(names)+one)
		default:
			words = append(words, Names(names)+more)
		}
	}
	say(b.alone, " plays on its own now, as the group that it was in has changed.",
		" play on their own now, as the groups that they were in have changed.")
	say(b.taken, " stays as it is, as somebody has changed its group since.",
		" stay as they are, as somebody has changed their groups since.")
	say(b.used, " stays in its group, as something else plays there now.",
		" stay together, as something else plays there now.")
	return words
}
