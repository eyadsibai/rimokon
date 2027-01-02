// Package rooms has the speakers of one system play together for a cast, and puts their groups back after it (#139).
//
// What it changes is written down first, so that the next service can put it back after a crash. Only what it has changed
// itself is put back, and only where nobody has changed it since. A room that wasn't named is never told anything.
package rooms

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/follow"
)

// Wish is where a cast is to play.
type Wish struct {
	Named []device.SpeakerConfig
	All   bool                   // those of them that can: one that's off is left out
	Known []device.SpeakerConfig // all that are set up, for what their rooms are called here
	Yes   string                 // what was said yes to: a Preview's Key, or Anything
}

// House changes which rooms play together, one cast at a time.
type House struct {
	log  func(level, line string)
	file string        // where the record is kept
	busy chan struct{} // held while it changes the speakers, or finds out what there is to change

	mu    sync.Mutex
	rec   *record   // what's to be put back after the cast: nil for nothing
	bases []string  // as the addresses begin that this service has given to speakers
	stay  int       // the newest cast's number
	over  bool      // that one is, so the record is to be put back
	next  time.Time // not before then
	tries int       // so far, one after the other
	ends  context.CancelFunc
}

const (
	startsAgain = 3 * time.Second // after a crash: the command that started this service may be for the same rooms
	triesAgain  = time.Minute     // and then after twice as long each time, up to half an hour
)

var (
	errChanged = errors.New("somebody is changing the speakers' groups right now: try again")
	errNewer   = errors.New("another cast came")
)

// Open has what an earlier service has left to put back. From a record that can't be read nobody knows what that is.
func Open(file string, log func(level, line string)) *House {
	h := &House{log: log, file: file, busy: make(chan struct{}, 1)}
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return h
	}
	rec := &record{}
	if err == nil {
		err = json.Unmarshal(data, rec)
	}
	for r := rec; err == nil && r != nil; r = r.Earlier {
		if len(r.Rooms) == 0 || len(r.Moved) == 0 || r.Leader == "" {
			err = errors.New("it isn't whole")
		}
	}
	if err != nil {
		log("WARN", "can't tell which speakers' groups an earlier cast has changed: "+file+": "+err.Error())
		os.Remove(file) // if it can't be removed either, the next record takes its place
		return h
	}
	h.rec, h.over, h.next = rec, true, time.Now().Add(startsAgain)
	return h
}

// Left are the names of the speakers whose groups an earlier service has left changed, in the record at file.
func Left(file string) []string {
	rec := &record{}
	if data, err := os.ReadFile(file); err != nil || json.Unmarshal(data, rec) != nil {
		return nil
	}
	return rec.names()
}

func called(c device.SpeakerConfig) string { return cmp.Or(c.Name, c.Host) }

func (h *House) lock(ctx context.Context) error {
	select {
	case h.busy <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *House) unlock() { <-h.busy }

func (h *House) record() *record {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rec
}

// keep writes down what's to be put back: nil for nothing any more.
func (h *House) keep(rec *record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.write(rec)
}

// write is keep for one who holds h.mu.
func (h *House) write(rec *record) error {
	if rec == nil {
		if err := os.Remove(h.file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	} else {
		data, err := json.Marshal(rec)
		if err == nil {
			err = config.WritePrivateSynced(h.file, data)
		}
		if err != nil {
			return fmt.Errorf("can't write down which speakers play together: %w", err)
		}
	}
	h.rec = rec
	return nil
}

// gives remembers how the addresses begin that a cast gives to speakers, to know its sound by. The next service has it
// from the record, when there's one of this cast to these rooms.
func (h *House) gives(base string, named []string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !slices.Contains(h.bases, base) {
		h.bases = append(h.bases, base)
	}
	if h.rec == nil || h.rec.Base == base || !same(h.rec.ids(), named) {
		return nil
	}
	rec := h.rec.copy()
	rec.Base = base
	return h.write(rec)
}

// Arrive is a new cast to speakers, in place of any before it: the number it has from then on.
func (h *House) Arrive() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ends != nil { // the new one sees to the groups
		h.ends()
	}
	h.stay++
	h.over, h.tries = false, 0
	return h.stay
}

// Owes is whether groups wait to be put back: an earlier service left them, or it didn't work.
func (h *House) Owes() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.owes()
}

func (h *House) owes() bool { return h.rec != nil && h.over && h.ends == nil }

// Due is whether that is to be tried by itself now.
func (h *House) Due(now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.owes() && !now.Before(h.next)
}

// Names are the speakers whose groups are changed now.
func (h *House) Names() []string { return h.record().names() }

// ---------- what's there ----------

// room is a speaker that can play with others.
type room interface {
	device.Speaker
	device.SpeakerCaster
}

// seen is what a system of speakers says of itself, and which of its rooms were named.
type seen struct {
	groups  groups
	named   []string        // in the order they were named
	at      map[string]room // the rooms that can be asked
	names   map[string]string
	configs map[string]device.SpeakerConfig // of the named ones
	without []string                        // the names of those that aren't there
}

// open has the speakers that were named, where each of them is now.
func open(ctx context.Context, named []device.SpeakerConfig) ([]device.SpeakerConfig, []device.Speaker, []error) {
	configs, speakers, errs := slices.Clone(named), make([]device.Speaker, len(named)), make([]error, len(named))
	var all sync.WaitGroup
	all.Add(len(named))
	for i := range configs {
		go func() {
			defer all.Done()
			if configs[i], errs[i] = follow.Speaker(ctx, configs[i], true); errs[i] != nil {
				return
			}
			if speakers[i], errs[i] = device.OpenSpeaker(configs[i]); errs[i] != nil {
				return
			}
			if _, ok := speakers[i].(room); !ok {
				errs[i] = device.Errorf(device.ErrCantDo, "Rimokon can't play anything on "+called(configs[i]))
			}
		}()
	}
	all.Wait()
	return configs, speakers, errs
}

// lateBy is how much later than another the speakers that were named before it may answer.
const lateBy = time.Second

// system is what the first of them that there is says. They're all asked at once, and one that's off doesn't hold up the
// others: but in a home with two systems it's the same one each time.
func system(ctx context.Context, speakers []device.Speaker) (device.SpeakerSystem, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	systems, errs := make([]device.SpeakerSystem, len(speakers)), make([]error, len(speakers))
	answers := make(chan int, len(speakers))
	for i, sp := range speakers {
		go func() {
			systems[i], errs[i] = sp.(device.SpeakerCaster).System(ctx, speakers)
			answers <- i
		}()
	}
	answered, first := make([]bool, len(speakers)), len(speakers)
	var late <-chan time.Time
	for slices.Contains(answered[:first], false) {
		select {
		case i := <-answers:
			if answered[i] = true; errs[i] == nil && i < first {
				first = i
				late = cmp.Or(late, time.After(lateBy))
			}
		case <-late:
			return systems[first], nil
		}
	}
	if first == len(speakers) {
		return device.SpeakerSystem{}, cmp.Or(errs...)
	}
	return systems[first], nil
}

// look has what the speakers say of themselves. One that was away for a while goes on saying how the groups were then, so
// it looks again until they all say the same of those that were named.
func (h *House) look(ctx context.Context, w Wish) (*seen, error) {
	for end := time.Now().Add(knownBy); ; {
		s, err := see(ctx, w)
		if err != nil || s.agree(ctx, s.as(s.groups)) || time.Now().After(end) {
			return s, err
		}
		if err := soon(ctx); err != nil {
			return nil, err
		}
	}
}

func see(ctx context.Context, w Wish) (*seen, error) {
	configs, speakers, errs := open(ctx, w.Named)
	var there []device.Speaker
	var which []int // of those that were named
	for i, err := range errs {
		switch {
		case err == nil:
			there, which = append(there, speakers[i]), append(which, i)
		case !w.All && len(errs) > 1:
			return nil, fmt.Errorf("%s: %w", called(configs[i]), err)
		case !w.All:
			return nil, err
		}
	}
	s := &seen{names: map[string]string{}, at: map[string]room{}, configs: map[string]device.SpeakerConfig{}}
	if len(there) == 0 {
		return nil, cmp.Or(errs...)
	}
	system, err := system(ctx, there)
	if err != nil {
		return nil, err
	}
	s.fill(system, w.Known)
	places := make([]device.RoomPlace, len(configs))
	first := -1 // the one that was found first: the others have to be in its system
	for i, place := range system.Places {
		if places[which[i]] = place; place.ID != "" && first < 0 {
			first = which[i]
		}
	}
	for i, place := range places {
		c := configs[i]
		switch {
		case w.All && (place.ID == "" || place.Part):
			s.without = append(s.without, called(c))
			continue
		case first < 0: // it answers, and its own system doesn't have it
			return nil, device.Errorf(device.ErrBadReply, called(c)+" answers, but its system doesn't say that it's there")
		case place.ID == "":
			return nil, device.NotInOneSystem(speakers[first], speakers[i])
		case place.Part:
			return nil, device.IsPartOfRoom(speakers[i])
		case slices.Contains(s.named, place.ID): // it has two names here
			continue
		}
		s.named = append(s.named, place.ID)
		s.at[place.ID], s.configs[place.ID] = speakers[i].(room), c
		if c.Name != "" {
			s.names[place.ID] = c.Name
		}
	}
	if err := s.answers(ctx, w.All); err != nil {
		return nil, err
	}
	if len(s.named) == 0 {
		return nil, device.Errorf(device.ErrNoAnswer, "none of the speakers answers")
	}
	return s, nil
}

// answers leaves out the named rooms that say nothing, or fails for them: the others may still have one in their system
// that's off by now.
func (s *seen) answers(ctx context.Context, all bool) error {
	errs := make([]error, len(s.named))
	var asked sync.WaitGroup
	asked.Add(len(s.named))
	for i, id := range s.named {
		go func() {
			defer asked.Done()
			_, errs[i] = s.at[id].Playing(ctx)
		}()
	}
	asked.Wait()
	var there []string
	for i, id := range s.named {
		switch {
		case errs[i] == nil:
			there = append(there, id)
		case !all && len(s.named) > 1:
			return fmt.Errorf("%s: %w", s.names[id], errs[i])
		case !all:
			return errs[i]
		default:
			s.without = append(s.without, s.names[id])
		}
	}
	s.named = there
	return nil
}

// fill takes what the system says. A room that's set up has its name from there.
func (s *seen) fill(system device.SpeakerSystem, known []device.SpeakerConfig) {
	s.groups = groupsOf(system)
	for _, group := range system.Groups {
		for _, r := range group {
			if sp, ok := r.Speaker.(room); ok && s.at[r.ID] == nil {
				s.at[r.ID] = sp
				for _, c := range known {
					if c.Host == sp.Info().Host && s.names[r.ID] == "" {
						s.names[r.ID] = c.Name
					}
				}
			}
			s.names[r.ID] = cmp.Or(s.names[r.ID], r.Name)
		}
	}
}

func groupsOf(system device.SpeakerSystem) (g groups) {
	for _, group := range system.Groups {
		var ids []string
		for _, r := range group {
			ids = append(ids, r.ID)
		}
		g = append(g, ids)
	}
	return g
}

// again looks at the groups once more, by any of the named rooms.
func (s *seen) again(ctx context.Context) error {
	var ask []device.Speaker
	for _, id := range s.named {
		ask = append(ask, s.at[id])
	}
	system, err := system(ctx, ask)
	if err == nil {
		s.fill(system, nil)
	}
	return err
}

// They're variables for the tests.
var (
	knownBy    = 5 * time.Second // for all the rooms to know of a change
	looksAgain = 250 * time.Millisecond
)

// until looks at the groups again once every room of the system has them right: a speaker says yes to a change before it's
// made, and the others know of it later still. When that takes too long, they're what the first of the named ones says.
func (s *seen) until(ctx context.Context, right func(now groups) bool) error {
	for end := time.Now().Add(knownBy); !s.agree(ctx, right) && time.Now().Before(end); {
		if err := soon(ctx); err != nil {
			return err
		}
	}
	return s.again(ctx)
}

func soon(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(looksAgain):
		return nil
	}
}

// agree is whether no room says anything else. One that doesn't answer in time says nothing.
func (s *seen) agree(ctx context.Context, right func(now groups) bool) bool {
	ctx, cancel := context.WithTimeout(ctx, lateBy)
	defer cancel()
	var wrong atomic.Bool
	var asked sync.WaitGroup
	asked.Add(len(s.at))
	for _, sp := range s.at {
		go func() {
			defer asked.Done()
			if system, err := sp.System(ctx, nil); err == nil && !right(groupsOf(system)) {
				wrong.Store(true)
			}
		}()
	}
	asked.Wait()
	return !wrong.Load()
}

// addresses are those of the speakers that were named, as the system has them.
func (s *seen) addresses() (all []string) {
	for _, id := range s.named {
		all = append(all, s.at[id].Info().Host)
	}
	return all
}

func (s *seen) called(ids []string) []string {
	var names []string
	for _, id := range ids {
		names = append(names, s.names[id])
	}
	return names
}

// begins is how an address begins: the computer and the port that it's fetched from, without how.
func begins(address string) string {
	_, rest, _ := strings.Cut(address, "://")
	base, _, _ := strings.Cut(rest, "/")
	return base
}

// gave is whether an address is one that this service has given to speakers, or the one that left the record.
func (h *House) gave(address string) bool {
	base := begins(address)
	h.mu.Lock()
	defer h.mu.Unlock()
	return base != "" && (slices.Contains(h.bases, base) || h.rec != nil && h.rec.Base == base)
}

// has is what each group that has some of these rooms has on. One that can't be asked isn't in it: why is in errs.
func (h *House) has(ctx context.Context, s *seen, ids []string) (has map[string]on, errs map[string]error) {
	has, errs = map[string]on{}, map[string]error{}
	var mu sync.Mutex
	var all sync.WaitGroup
	for _, group := range s.groups {
		lead := group[0]
		if sp := s.at[lead]; sp != nil && slices.ContainsFunc(group, func(id string) bool { return slices.Contains(ids, id) }) {
			all.Add(1)
			go func() {
				defer all.Done()
				_, on, err := h.playing(ctx, sp)
				mu.Lock()
				defer mu.Unlock()
				if err == nil {
					has[lead] = on
				} else {
					errs[lead] = err
				}
			}()
		}
	}
	all.Wait()
	return has, errs
}

// playing is what a room that leads a group plays, and whose that is.
func (h *House) playing(ctx context.Context, sp device.SpeakerCaster) (device.SpeakerPlaying, on, error) {
	p, err := sp.Playing(ctx)
	if err != nil {
		return p, on{}, err
	}
	is := on{plays: p.State == "PLAYING" || p.State == "TRANSITIONING"}
	given := p.Address
	if !h.gave(given) && (is.plays || p.State == "PAUSED_PLAYBACK") { // it may have another address for what it plays
		if given, err = sp.Given(ctx); err != nil {
			return p, on{}, err
		}
	}
	switch {
	case h.gave(given):
		is.whose = Ours
	case is.plays || p.State == "PAUSED_PLAYBACK":
		is.whose = Others
	}
	return p, is, nil
}
