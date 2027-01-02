package androidtv

import (
	"context"
	"errors"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/drivers/androidtv/remotev2"
)

// Talking to the TV (#188), which was tried on the simulator only.
var (
	offerWait = 3 * time.Second        // for the TV to listen, once it's asked: androidtvremote2 gives it 2
	lastWait  = 2 * time.Second        // for the last of the sound to get to the TV
	heardWait = 2 * time.Second        // for the TV to make out the last words, before the connection goes
	quitWait  = 500 * time.Millisecond // for the TV to be told that it's over, when Rimokon is stopped
)

// Talk has the TV listen to what's said here (device.Talker), on a connection of its own: one that asked for voice
// starts that with the SEARCH key, which is a key like any other on the rest.
func (d *Driver) Talk(ctx context.Context, sound <-chan []byte, listening func()) error {
	s, err := d.openFor(ctx, true)
	if err != nil {
		return err
	}
	defer s.Close()
	switch st := s.r.State(); {
	case !st.On:
		return device.Errorf(device.ErrOff, "the TV is in standby. Turn it on first: "+d.rimokon("on"))
	case !listens(st):
		return device.Unsupported("listen to what you say")
	}
	var first []byte
	select {
	case said, more := <-sound:
		if !more {
			return nil
		}
		first = said
	case <-s.r.Done():
		return s.lost(s.r.Err())
	case <-ctx.Done():
		return ctx.Err()
	}
	v, err := s.listen(ctx)
	if err != nil {
		return err
	}
	listening()
	err = v.Send(first)
	if err == nil {
		err = s.pass(ctx, v, sound)
	}
	return s.talked(ctx, err)
}

// listens says whether the TV offers to take what's said to this computer. Not every TV of the kind does.
func listens(st remotev2.State) bool { return st.Offers&remotev2.FeatureVoice != 0 }

// listen has the TV start to listen.
func (s *session) listen(ctx context.Context) (*remotev2.Voice, error) {
	wait, cancel := context.WithTimeout(ctx, offerWait)
	defer cancel()
	v, err := s.r.StartVoice(wait)
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return nil, device.Wrap(device.ErrNoAnswer, "the TV didn't start to listen. Try again, or try the microphone of its own remote", err)
	}
	return v, s.talked(ctx, err)
}

// pass sends sound on until it's over, or the TV has heard enough.
func (s *session) pass(ctx context.Context, v *remotev2.Voice, sound <-chan []byte) error {
	defer context.AfterFunc(ctx, func() { v.Hurry(quitWait) })()
	for {
		select {
		case said, more := <-sound:
			if !more {
				return s.finish(ctx, v)
			}
			if err := v.Send(said); err != nil {
				return err
			}
		case <-v.Over():
			return v.Err()
		case <-ctx.Done():
			v.Cancel() // (the connection goes next, which ends it too)
			return ctx.Err()
		}
	}
}

// finish sends the last of the sound, and waits until the TV has it and had time to make it out.
func (s *session) finish(ctx context.Context, v *remotev2.Voice) error {
	v.Hurry(lastWait)
	if err := v.End(); err != nil {
		return err
	}
	wait, cancel := context.WithTimeout(ctx, lastWait)
	defer cancel()
	if err := s.r.Link().Arrived(wait); err != nil {
		return remotev2.ErrClosed
	}
	over, cancel := context.WithTimeout(ctx, heardWait)
	defer cancel()
	select {
	case <-s.r.Done(): // it has all of it
	case <-over.Done():
	}
	if err := v.Err(); errors.Is(err, remotev2.ErrVoiceRefused) {
		return err
	}
	return nil
}

// talked is how talking to the TV went, in the driver's words: a TV that has heard enough is no failure.
func (s *session) talked(ctx context.Context, err error) error {
	switch {
	case err == nil || errors.Is(err, remotev2.ErrVoiceOver):
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, remotev2.ErrVoiceRefused):
		return device.Wrap(device.ErrRefused, "the TV refused to listen. Is another remote talking to it?", err)
	}
	return s.lost(err)
}
