package caster

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/caster/rooms"
	"github.com/eyadsibai/rimokon/core/internal/device"
)

// speakerScreen is the rooms that a queue plays in, for as long as it has them: from one cast to them until that's over
// (rooms.House.Arrive and Leave). All that they're told goes to the one that leads them.
type speakerScreen struct {
	house *rooms.House
	stay  int
	log   func(level, line string)

	taking sync.Mutex // held while they're put together
	mu     sync.Mutex
	to     *speakers
	group  *rooms.Group // nil until then
	along  []string     // the rooms that play along, as of the last look at that
	looks  int

	// of the last look, for place
	at, length time.Duration
	paused     bool // by us: a station may say that it's stopped then
}

const (
	tellWait  = 10 * time.Second // for what somebody asked for
	lookWait  = 4 * time.Second
	leaveWait = 2 * time.Minute // for the groups to go back
	lookAlong = 5               // how many looks go by until it's seen again who plays along
)

func atMost(d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), d)
}

// has are the speakers, and what somebody has said yes to for them.
func (s *speakerScreen) has() *speakers {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.to
}

func (s *speakerScreen) taken() *rooms.Group {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.group
}

// take has the rooms play together, once: whatever somebody changes after that stays as it is.
func (s *speakerScreen) take(ctx context.Context) error {
	s.taking.Lock()
	defer s.taking.Unlock()
	if s.taken() != nil {
		return nil
	}
	to := s.has()
	w, err := to.wish()
	if err != nil {
		return err
	}
	group, err := s.house.Take(ctx, s.stay, w)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.group, s.along = group, group.Names()
	s.to = to.agreed(group.Key) // it was a yes to this, and not to what comes another time
	return nil
}

// names are the rooms that it plays in now.
func (s *speakerScreen) names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.group == nil {
		return s.to.names()
	}
	return s.along
}

// tell has the room that leads them do something, within a time.
func (s *speakerScreen) tell(d time.Duration, do func(ctx context.Context, leader device.SpeakerCaster) error) error {
	group := s.taken()
	if group == nil {
		return errors.New("the speakers don't play together yet")
	}
	ctx, cancel := atMost(d)
	defer cancel()
	return do(ctx, group.Leader())
}

func (s *speakerScreen) load(v handed) error {
	group := s.taken()
	if group == nil {
		return errors.New("the speakers don't play together yet")
	}
	ctx, cancel := atMost(2 * tellWait)
	defer cancel()
	s.paused = false
	err := group.Hand(ctx, device.Sound{URL: v.url, Title: v.title, MIME: v.mime, Live: !v.seekable,
		Length: time.Duration(v.length * float64(time.Second))})
	if err == nil {
		err = group.Leader().Play(ctx)
	}
	return err
}

// stop is for somebody who asked for it. What somebody else plays there by now goes on.
func (s *speakerScreen) stop() { s.stops(true) }

// stopOurs leaves it alone too when they don't say whose it is: there's nothing more of ours for them to fetch.
func (s *speakerScreen) stopOurs() { s.stops(false) }

func (s *speakerScreen) stops(unsure bool) {
	group := s.taken()
	if group == nil {
		return
	}
	ctx, cancel := atMost(tellWait)
	defer cancel()
	s.paused = false
	p, whose, err := group.Playing(ctx)
	if err == nil && (whose != rooms.Ours || p.State == "STOPPED") || err != nil && !unsure {
		return
	}
	if err := group.Leader().Stop(ctx); err != nil {
		s.log("WARN", "the speakers didn't stop: "+err.Error())
	}
}

// others is whether somebody else plays something there.
func (s *speakerScreen) others() bool {
	group := s.taken()
	if group == nil {
		return false
	}
	ctx, cancel := atMost(lookWait)
	defer cancel()
	_, whose, err := group.Playing(ctx)
	return err == nil && whose == rooms.Others
}

// pause stops what can't be paused, as a station may not: it goes on from where it is by then.
func (s *speakerScreen) pause() {
	err := s.tell(tellWait, func(ctx context.Context, leader device.SpeakerCaster) error {
		err := leader.Pause(ctx)
		if errors.Is(err, device.ErrRefused) {
			err = leader.Stop(ctx)
		}
		return err
	})
	if s.paused = err == nil; err != nil {
		s.log("WARN", "the speakers didn't pause: "+err.Error())
	}
}

func (s *speakerScreen) play(time.Duration) {
	s.paused = false
	if err := s.tell(tellWait, func(ctx context.Context, leader device.SpeakerCaster) error { return leader.Play(ctx) }); err != nil {
		s.log("WARN", "the speakers didn't play on: "+err.Error())
	}
}

func (s *speakerScreen) seek(to float64) bool {
	return s.tell(tellWait, func(ctx context.Context, leader device.SpeakerCaster) error {
		return leader.Seek(ctx, time.Duration(to)*time.Second)
	}) == nil
}

func (s *speakerScreen) look() looked {
	group := s.taken()
	if group == nil {
		return looked{state: "?"}
	}
	ctx, cancel := atMost(lookWait)
	defer cancel()
	p, whose, err := group.Playing(ctx)
	s.at, s.length = p.At, p.Length
	if err != nil {
		s.at, s.length = -1, -1
		return looked{state: "?"}
	}
	s.seesAlong(ctx, group)
	switch {
	case whose == rooms.Others:
		return looked{state: "STOPPED", taken: true}
	case whose == rooms.Nobodys:
		return looked{state: "STOPPED"}
	case p.State == "STOPPED" && s.paused:
		return looked{state: "PAUSED_PLAYBACK"}
	}
	return looked{state: p.State}
}

// seesAlong notes who plays along, now and then: somebody may take a room out, or put another one with them.
func (s *speakerScreen) seesAlong(ctx context.Context, group *rooms.Group) {
	if s.looks++; s.looks%lookAlong != 0 {
		return
	}
	along, err := group.Along(ctx)
	if err != nil {
		return // the next time
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Equal(along, s.along) {
		s.log("INFO", "it plays in "+strings.Join(along, ", ")+" now")
		s.along = along
	}
}

func (s *speakerScreen) place() (at float64, known bool, length float64) {
	return max(0, s.at).Seconds(), s.at >= 0, max(0, s.length).Seconds()
}

func (s *speakerScreen) played() toPlay                 { return toPlay{} } // a load plays it, and has its answer
func (s *speakerScreen) plays(context.Context) []string { return nil }      // the player goes by has().formats()
func (s *speakerScreen) answers(context.Context) bool   { return true }

// close gives the rooms back, which puts their groups back (queuePlayer.leave says what came of it).
func (s *speakerScreen) close() { s.leaves(context.Background()) }

func (s *speakerScreen) leaves(ctx context.Context) *rooms.Back { return s.house.Leave(ctx, s.stay) }
