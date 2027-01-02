package sonos

import (
	"cmp"
	"context"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// Groups: the rooms that play together follow one of them, the coordinator.
//
// Sonos has no public document for this. Both actions are in the AVTransport description that a player serves
// (/xml/AVTransport1.xml), and https://sonos.svrooij.io/services/av-transport.html says what they do:
// SetAVTransportURI with x-rincon: and another player's UID groups the player with that one, and
// BecomeCoordinatorOfStandaloneGroup has it leave its group and be a single player again.

// They're variables for the tests.
var (
	groupWait  = 5 * time.Second // for the system to say that a group changed
	groupAgain = 250 * time.Millisecond
	whoWait    = 2 * time.Second // for another speaker to say who it is, when its address doesn't tell
)

var errNotListed = device.Errorf(device.ErrBadReply, "the Sonos group topology doesn't have this speaker")

func visible(members []topologyMember) (rooms []topologyMember) {
	for _, m := range members {
		if m.Invisible != "1" {
			rooms = append(rooms, m)
		}
	}
	return rooms
}

func (s *Speaker) Group(ctx context.Context, others []device.Speaker) (device.SpeakerGroup, error) {
	groups, err := s.topology(ctx)
	if err != nil {
		return device.SpeakerGroup{}, transportError(err)
	}
	me, err := s.locate(ctx, groups)
	if err != nil {
		return device.SpeakerGroup{}, transportError(err)
	}
	if me.group == nil {
		return device.SpeakerGroup{}, errNotListed
	}
	g := device.SpeakerGroup{Places: make([]device.GroupPlace, len(others))}
	uids := make([]string, len(others))
	var asked sync.WaitGroup
	asked.Add(len(others))
	for i, o := range others {
		go func() {
			defer asked.Done()
			at := o.(*Speaker).among(ctx, groups)
			uids[i] = at.uid
			switch {
			case at.part:
				g.Places[i] = device.PartOfRoom
			case at.group == me.group:
				g.Places[i] = device.Along
			case at.group != nil:
				g.Places[i] = device.Apart
			}
		}()
	}
	asked.Wait()
	set := map[string]bool{me.uid: true}
	for _, uid := range uids {
		set[uid] = true
	}
	for _, room := range visible(me.group.Members) {
		if !set[room.UID] {
			g.More = append(g.More, Printable(room.Name))
		}
	}
	return g, nil
}

// among is where the speaker is in another one's system: nowhere, when it isn't there or doesn't say who it is.
func (s *Speaker) among(ctx context.Context, groups []topologyGroup) place {
	ctx, cancel := context.WithTimeout(ctx, whoWait)
	defer cancel()
	at, err := s.locate(ctx, groups)
	if err != nil {
		return place{}
	}
	return at
}

func (s *Speaker) Join(ctx context.Context, other device.Speaker) error {
	groups, err := s.topology(ctx)
	if err != nil {
		return transportError(err)
	}
	me, err := s.locate(ctx, groups)
	if err != nil {
		return transportError(err)
	}
	it := other.(*Speaker).among(ctx, groups)
	switch {
	case me.group == nil || it.group == nil || it.group.Coordinator == "":
		return device.NotInOneSystem(s, other)
	case me.uid == it.uid:
		return device.OneSpeaker(s, other)
	case me.part:
		return device.IsPartOfRoom(s)
	case it.part:
		return device.IsPartOfRoom(other)
	case me.group == it.group:
		return nil
	}
	// What becomes of those that follow this one when it joins another isn't written down: so it leaves them first
	if me.group.Coordinator == me.uid && len(visible(me.group.Members)) > 1 {
		if err := s.leave(ctx); err != nil {
			return err
		}
	}
	lead := it.group.Coordinator
	if _, err := s.call(ctx, avTransport, "SetAVTransportURI",
		[]arg{{"InstanceID", "0"}, {"CurrentURI", "x-rincon:" + lead}, {"CurrentURIMetaData", ""}}); err != nil {
		return transportError(err)
	}
	return s.until(ctx, device.NotJoined(s, other), func(at place) bool { return at.group.Coordinator == lead })
}

func (s *Speaker) Leave(ctx context.Context) error {
	groups, err := s.topology(ctx)
	if err != nil {
		return transportError(err)
	}
	me, err := s.locate(ctx, groups)
	switch {
	case err != nil:
		return transportError(err)
	case me.group == nil:
		return errNotListed
	case me.part:
		return device.IsPartOfRoom(s)
	case len(visible(me.group.Members)) == 1:
		return nil
	}
	return s.leave(ctx)
}

func (s *Speaker) leave(ctx context.Context) error {
	if _, err := s.call(ctx, avTransport, "BecomeCoordinatorOfStandaloneGroup", []arg{{"InstanceID", "0"}}); err != nil {
		return transportError(err)
	}
	return s.until(ctx, device.NotLeft(s), func(at place) bool { return len(visible(at.group.Members)) == 1 })
}

// until asks the system for its groups until this speaker is where it should be: a player says yes before then.
func (s *Speaker) until(ctx context.Context, not error, there func(place) bool) error {
	waiting, cancel := context.WithTimeout(ctx, groupWait)
	defer cancel()
	for {
		groups, err := s.topology(waiting)
		var at place
		if err == nil {
			at, err = s.locate(waiting, groups)
		}
		if err == nil && at.group != nil && there(at) {
			return nil
		}
		select {
		case <-waiting.Done():
			return cmp.Or(ctx.Err(), not) // it may be given up
		case <-time.After(groupAgain):
		}
	}
}
