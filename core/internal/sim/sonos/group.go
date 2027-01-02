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
	of              string // for the second speaker of a stereo pair: the first one's uid
}

func (s *Sim) member() groupMember { return groupMember{s.host, s.uid, s.name, s.port, ""} }

// Group forms one simulated group, with coordinator first. Start all the rooms
// before forming the group. Each advertises identical topology.
func Group(coordinator *Sim, members ...*Sim) {
	rooms := append([]*Sim{coordinator}, members...)
	group := make([]groupMember, 0, len(rooms))
	for _, room := range rooms {
		room.mu.Lock()
		group = append(group, room.member())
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
		room.group[1].of = room.group[0].uid
		room.mu.Unlock()
	}
}

// Household is a system whose rooms group and ungroup as they're asked to, and play what they're given.
type Household struct {
	mu      sync.Mutex
	rooms   map[string]*Sim
	sources map[string]*source // what each group plays, by its coordinator's uid
	groups  [][]groupMember    // each with its coordinator first
	before  [][]groupMember    // what the rooms say after a change, each in its next late answers
	late    map[string]int     // by the room's uid
	lag     int
	stuck   bool
}

// House has these rooms be one system, each alone in it. SetAVTransportURI with x-rincon:UID, the uid of a
// group's coordinator, has a room join that group, and BecomeCoordinatorOfStandaloneGroup has it leave: the
// others then go on together without it, whoever led them. What isn't written down anywhere is refused with
// UPnP error 402: joining a room that leads no group, and joining with one that leads others itself.
func House(rooms ...*Sim) *Household {
	h := &Household{rooms: map[string]*Sim{}, sources: map[string]*source{}, late: map[string]int{}}
	for _, room := range rooms {
		room.mu.Lock()
		h.groups = append(h.groups, []groupMember{room.member()})
		h.rooms[room.uid], h.sources[room.uid] = room, queue(room.uid, room.playback)
		room.house = h
		room.mu.Unlock()
	}
	return h
}

// Put has the rooms with these names be a group, the first one its coordinator, and the others as they were: what
// somebody does in the Sonos app.
func (h *Household) Put(names ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var uids []string
	for _, name := range names {
		uids = append(uids, h.called(name))
	}
	alone := func(uid string) {
		room, rest, next := h.take(uid)
		if len(rest) < len(h.groups) { // it's on its own
			return
		}
		h.groups = append(rest, room)
		h.moved(uid, next)
	}
	lead := uids[0]
	if h.coordinator(lead) != lead {
		alone(lead)
	}
	for _, m := range h.with(lead) {
		if !slices.Contains(uids, m.uid) {
			alone(m.uid)
		}
	}
	for _, uid := range uids[1:] {
		if h.coordinator(uid) != lead {
			alone(uid)
			h.follow(uid, lead)
		}
	}
}

// Pair makes the room called second the other half of first's: it goes where that one goes.
func (h *Household) Pair(first, second string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	one, other := h.called(first), h.called(second)
	h.follow(other, one)
	for _, group := range h.groups {
		for i := range group {
			if group[i].uid == other {
				group[i].of = one
			}
		}
	}
}

// Groups are the names of the rooms in each group, the coordinator first: "Den+Kitchen, Office".
func (h *Household) Groups() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var groups []string
	for _, group := range h.groups {
		var names []string
		for _, room := range group {
			if room.of == "" {
				names = append(names, room.name)
			}
		}
		groups = append(groups, strings.Join(names, "+"))
	}
	slices.Sort(groups)
	return strings.Join(groups, ", ")
}

// Lag has each room say the groups as they were in this many of its answers after each change. Every player answers for
// itself, and no document says when it knows. Home Assistant waits up to five seconds after a change, until all of them have
// the new groups (wait_for_groups in homeassistant/components/sonos/speaker.py).
func (h *Household) Lag(answers int) { h.mu.Lock(); h.lag = answers; h.mu.Unlock() }

// Stuck has the rooms say yes to a change, and not make it.
func (h *Household) Stuck(stuck bool) { h.mu.Lock(); h.stuck = stuck; h.mu.Unlock() }

func (h *Household) said(uid string) [][]groupMember {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.late[uid] > 0 {
		h.late[uid]--
		return h.before
	}
	return h.groups
}

// called is the uid of the room with this name.
func (h *Household) called(name string) string {
	for _, group := range h.groups {
		for _, m := range group {
			if m.name == name {
				return m.uid
			}
		}
	}
	panic("the house has no room called " + name)
}

// with are the rooms of uid's group (h.mu held).
func (h *Household) with(uid string) []groupMember {
	for _, group := range h.groups {
		if slices.ContainsFunc(group, func(m groupMember) bool { return m.uid == uid }) {
			return group
		}
	}
	return nil
}

func (h *Household) coordinator(uid string) string {
	if group := h.with(uid); group != nil {
		return group[0].uid
	}
	return uid
}

// take has the room uid out of its group, with the other half of its pair. next leads those that are left, when uid
// led them (h.mu held).
func (h *Household) take(uid string) (room []groupMember, rest [][]groupMember, next string) {
	goes := func(m groupMember) bool { return m.uid == uid || m.of == uid }
	for _, group := range h.groups {
		if !slices.ContainsFunc(group, goes) {
			rest = append(rest, group)
			continue
		}
		var left []groupMember
		for _, m := range group {
			if goes(m) {
				room = append(room, m)
			} else {
				left = append(left, m)
			}
		}
		if len(left) > 0 {
			rest = append(rest, left)
			if group[0].uid == uid {
				next = left[0].uid
			}
		}
	}
	return room, rest, next
}

// follow has the room uid, which leads no other, go into lead's group (h.mu held).
func (h *Household) follow(uid, lead string) {
	room, groups, _ := h.take(uid)
	for i, group := range groups {
		if group[0].uid == lead {
			groups[i] = append(slices.Clone(group), room...)
		}
	}
	h.groups = groups
	if src := h.sources[uid]; src != nil {
		src.ends()
		delete(h.sources, uid)
	}
}

// changes notes what the rooms go on to say for a while. It's false when they're stuck.
func (h *Household) changes() bool {
	if h.stuck {
		return false
	}
	h.before = h.groups
	for uid := range h.rooms {
		h.late[uid] = h.lag
	}
	return true
}

func (h *Household) join(uid, coordinator string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	group := h.with(uid)
	if h.sources[coordinator] == nil || uid == coordinator {
		return false
	}
	if group[0].uid == uid && slices.ContainsFunc(group[1:], func(m groupMember) bool { return m.of != uid }) {
		return false
	}
	if h.changes() {
		h.follow(uid, coordinator)
	}
	return true
}

func (h *Household) leave(uid string) (next string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	room, rest, next := h.take(uid)
	if len(rest) < len(h.groups) || !h.changes() { // it's on its own already, or stuck
		return next
	}
	h.groups = append(rest, room)
	h.moved(uid, next)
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
