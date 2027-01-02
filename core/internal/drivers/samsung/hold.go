package samsung

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

// Holding a key down: the TV is told when it's pressed and when it's let go, and repeats it meanwhile by
// itself, as it does for its own remote.

// longPressKeys are those that a remote may hold down: the arrows, and the keys whose long press does something
// else. Not the volume's, whose steps must each be within the volume limits, and no power key.
var longPressKeys = []device.Key{"UP", "DOWN", "LEFT", "RIGHT", "ENTER", "HOME", "BACK"}

// To let go of a key on another connection, the TV is asked first whether it's on. One that doesn't say so in time may
// be on all the same, and has the rest of the time still.
const (
	standbyWait = time.Second
	letGoWait   = 3 * time.Second
)

// HoldKey is rimokon key --hold (device.KeyHolder).
func (d *Driver) HoldKey(ctx context.Context, key device.Key, duration time.Duration) error {
	d.tighten()
	s := &session{d: d, mode: device.PairIfNeeded, audioSettings: device.KeptAudioSettings()}
	defer s.Close()
	code := keyCode(string(key))
	return s.policyKey(ctx, code, true, func() error {
		return s.holdKey(ctx, code, duration)
	})
}

func (s *session) holdKey(ctx context.Context, code string, duration time.Duration) error {
	if err := s.checkHeldAudioKey(ctx, code); err != nil {
		return err
	}
	held, err := s.keyDown(ctx, code)
	if err != nil {
		return s.keyErr(err)
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	cut := false
	select {
	case <-timer.C:
	case <-ctx.Done():
	case <-held.Lost:
		cut = true
	}
	switch err := held.Up(); { // also once it's interrupted
	case err != nil: // it may still be down
		return err
	case ctx.Err() != nil:
		return ctx.Err()
	case cut:
		return device.Errorf(device.ErrUnreachable, "the connection to the TV closed, so Rimokon let go of the key early")
	}
	return nil
}

func canHold(code string) bool {
	return slices.ContainsFunc(longPressKeys, func(k device.Key) bool { return keyCode(string(k)) == code })
}

// LongPressKeys are the keys for KeyDown (device.LongPresser).
func (s *session) LongPressKeys() []device.Key { return longPressKeys }

// KeyDown presses a key that a remote holds down (device.LongPresser).
func (s *session) KeyDown(ctx context.Context, k device.Key) (device.Held, error) {
	code := keyCode(string(k))
	if !canHold(code) {
		return device.Held{}, device.Unsupported("hold that remote key")
	}
	held, err := s.keyDown(ctx, code)
	return held, s.keyErr(err)
}

// keyDown presses a key and leaves it down. It has let go of it after an error: the TV may have had the press.
func (s *session) keyDown(ctx context.Context, code string) (device.Held, error) {
	endSignals := device.HoldSignals()
	c, err := s.sendKey(ctx, "Press", code)
	if errors.Is(err, errClosed) { // the TV hung up just now, and has nothing of this key
		s.drop()
		c, err = s.sendKey(ctx, "Press", code)
	}
	if c == nil || errors.Is(err, errClosed) {
		endSignals()
		return device.Held{}, err
	}
	s.held = code
	up := sync.OnceValue(func() error {
		defer endSignals()
		return s.keyUp(ctx, c)
	})
	if err := s.arrived(ctx, err); err != nil {
		up()
		return device.Held{}, err
	}
	return device.Held{Up: up, Lost: c.done}, nil
}

// keyUp lets go of the key that's held, pressed on c, also once ctx is done. When that connection is gone it's
// let go on another: nobody has seen yet whether a TV lets a key go by itself then.
func (s *session) keyUp(ctx context.Context, c *channel) error {
	if s.letGo(c) == nil {
		return nil
	}
	s.drop()
	ctx = pair.ByItself(context.WithoutCancel(ctx))
	if in, ok := s.d.deviceInfo(ctx, s.d.now(), standbyWait); ok && !poweredOn(in.dev) {
		s.held = "" // it takes no keys now, and repeats none
		return nil
	}
	ctx, cancel := route.WithTimeout(ctx, s.d.now(), letGoWait)
	defer cancel()
	if s.open(ctx); s.held != "" { // open lets go of it
		return device.ErrStillHeld
	}
	return nil
}

// letGo tells the TV, on c, that the key that's held is up again. If it can't, the key stays noted, and the next
// connection tells the TV first.
func (s *session) letGo(c *channel) error {
	select {
	case <-c.done: // what's written to a connection that the TV has left can still seem to go
		return errClosed
	default:
	}
	time.Sleep(keyGap - time.Since(s.lastKey)) // sooner, the TV may miss it
	err := c.link.Release(func() error { return c.send(remoteKey("Release", s.held)) })
	s.lastKey = time.Now()
	if err != nil {
		return err
	}
	ctx, cancel := route.WithTimeout(context.Background(), s.d.now(), 2*keypress.Wait)
	defer cancel()
	if err := c.link.Arrived(ctx); err != nil {
		return err
	}
	s.held = ""
	return nil
}
