//go:build linux || darwin

package sonos

import (
	"slices"
	"strings"
	"sync"
)

// A grouped fixture has distinct rooms and shared topology. Each room keeps its
// own playback state, so a command accidentally sent to a member is observable.
type groupMember struct {
	host, uid, name string
	port            int
	paired          bool // the second speaker of a stereo pair
}

// Group forms one simulated group, with coordinator first. Start all the rooms
// before forming the group. Each advertises identical topology.
func Group(coordinator *Sim, members ...*Sim) {
	rooms := append([]*Sim{coordinator}, members...)
	group := make([]groupMember, 0, len(rooms))
	for _, room := range rooms {
		room.mu.Lock()
		group = append(group, groupMember{room.host, room.uid, room.name, room.port, false})
		room.mu.Unlock()
	}
	for _, room := range rooms {
		room.mu.Lock()
		room.group, room.house = group, nil
		room.mu.Unlock()
	}
}

// Pair makes second the other half of first's room, a stereo pair, as a Sonos marks one: Invisible.
func Pair(first, second *Sim) {
	Group(first, second)
	for _, room := range []*Sim{first, second} {
		room.mu.Lock()
		room.group = []groupMember{room.group[0], room.group[1]}
		room.group[1].paired = true
		room.mu.Unlock()
	}
}

// Household is a system whose rooms group and ungroup as they're asked to.
type Household struct {
	mu     sync.Mutex
	groups [][]groupMember // each with its coordinator first
	before [][]groupMember // what the rooms say for the next late answers, after a change
	late   int
	lag    int
	stuck  bool
}

// House has these rooms be one system, each alone in it. SetAVTransportURI with x-rincon:UID, the uid of a
// group's coordinator, has a room join that group, and BecomeCoordinatorOfStandaloneGroup has it leave: the
// others then go on together without it, whoever led them. What isn't written down anywhere is refused with
// UPnP error 402: joining a room that leads no group, and joining with one that leads others itself.
func House(rooms ...*Sim) *Household {
	h := &Household{}
	for _, room := range rooms {
		room.mu.Lock()
		h.groups = append(h.groups, []groupMember{{room.host, room.uid, room.name, room.port, false}})
		room.house = h
		room.mu.Unlock()
	}
	return h
}

// Put has the rooms with these names be a group, the first one its coordinator, and the others as they were.
func (h *Household) Put(names ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var group []groupMember
	for _, name := range names {
		for _, g := range h.groups {
			if i := slices.IndexFunc(g, func(m groupMember) bool { return m.name == name }); i >= 0 {
				room, rest, _ := h.take(g[i].uid)
				h.groups, group = rest, append(group, room)
				break
			}
		}
	}
	h.groups = append(h.groups, group)
}

// Groups are the names of the rooms in each group, the coordinator first: "Den+Kitchen, Office".
func (h *Household) Groups() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var groups []string
	for _, group := range h.groups {
		var names []string
		for _, room := range group {
			names = append(names, room.name)
		}
		groups = append(groups, strings.Join(names, "+"))
	}
	slices.Sort(groups)
	return strings.Join(groups, ", ")
}

// Lag has the rooms say the groups as they were in this many answers after each change.
func (h *Household) Lag(answers int) { h.mu.Lock(); h.lag = answers; h.mu.Unlock() }

// Stuck has the rooms say yes to a change, and not make it.
func (h *Household) Stuck(stuck bool) { h.mu.Lock(); h.stuck = stuck; h.mu.Unlock() }

func (h *Household) said() [][]groupMember {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.late > 0 {
		h.late--
		return h.before
	}
	return h.groups
}

// take has the room uid out of its group (h.mu held).
func (h *Household) take(uid string) (room groupMember, rest [][]groupMember, next string) {
	for _, group := range h.groups {
		i := slices.IndexFunc(group, func(m groupMember) bool { return m.uid == uid })
		if i < 0 {
			rest = append(rest, group)
			continue
		}
		room = group[i]
		if left := slices.Delete(slices.Clone(group), i, i+1); len(left) > 0 {
			rest = append(rest, left)
			if i == 0 {
				next = left[0].uid
			}
		}
	}
	return room, rest, next
}

func (h *Household) change(groups [][]groupMember) {
	if h.stuck {
		return
	}
	h.before, h.late = h.groups, h.lag
	h.groups = groups
}

func (h *Household) join(uid, coordinator string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	leads := func(who string) int {
		return slices.IndexFunc(h.groups, func(g []groupMember) bool { return g[0].uid == who })
	}
	if leads(coordinator) < 0 || uid == coordinator {
		return false
	}
	if i := leads(uid); i >= 0 && len(h.groups[i]) > 1 {
		return false
	}
	room, groups, _ := h.take(uid)
	for i, group := range groups {
		if group[0].uid == coordinator {
			groups[i] = append(slices.Clone(group), room)
		}
	}
	h.change(groups)
	return true
}

func (h *Household) leave(uid string) (next string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	room, groups, next := h.take(uid)
	h.change(append(groups, []groupMember{room}))
	return next
}

// Track supplies a fixture's position and media metadata as Sonos returns it.
// The three metadata fields hold decoded DIDL-Lite XML (or an empty string).
type Track struct {
	Number, Duration, URI, Position, Metadata string
	MediaURI, MediaMetadata, EventMetadata    string
}

// SetTrack changes the track and source without changing playback state.
func (s *Sim) SetTrack(track Track) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.track = &track
}
