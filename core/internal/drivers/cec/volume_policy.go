package cec

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
)

func (s *session) audioTarget() device.AudioTarget {
	info := s.d.info
	// All audio callers have opened and validated the adapter already.
	info.Host, _ = s.d.adapter()
	address, _ := s.d.tvAddress()
	return device.AudioTarget{Output: "tv", Info: info, Channel: strconv.Itoa(address), Settings: s.audioSettings}
}

func (s *session) policyPress(ctx context.Context, name string) error {
	// The adapter can already be held by a pipe/remote. Acquire it
	// before the volume lock in every path to avoid reverse ordering.
	if _, err := s.bus(ctx); err != nil {
		return err
	}
	ctx, cancel := keypress.Until(ctx) // nothing more is asked for a press that's too late
	defer cancel()
	err := s.pressWithin(ctx, name)
	if errors.Is(err, keypress.ErrLate) || err != nil && errors.Is(context.Cause(ctx), keypress.ErrLate) {
		return keypress.ErrLate
	}
	return err
}

func (s *session) pressWithin(ctx context.Context, name string) error {
	send := func() error { return s.press(ctx, []string{name}) }
	code, _ := keyCode(name)
	target := s.audioTarget()
	switch code {
	case 0x41, 0x42:
		step := 1
		if code == 0x42 {
			step = -1
		}
		read := s.Volume
		if _, named := audioKeys[keyName(name)]; !named {
			read = unknownTVVolume
		}
		_, err := target.ChangeVolumeByKeys(ctx, device.VolumeChange{Step: step}, read, s.volumeKeys, func(device.VolumeChange, int, bool) error {
			if err := target.CheckVolumeRetry(ctx, device.VolumeChange{Step: step}); err != nil {
				return err
			}
			return send()
		})
		return err
	case 0x43:
		if _, named := audioKeys[keyName(name)]; !named {
			// A raw code is sent to the TV, not the AVR. CEC cannot
			// establish the TV's own volume or the toggle direction.
			return target.MuteVolume(ctx, false, unknownTVVolume, func(_ int, _ bool) error { return send() })
		}
		return target.ToggleMute(ctx, func(ctx context.Context) (device.Volume, bool, error) {
			b, err := s.bus(ctx)
			if err != nil {
				return device.Volume{}, false, err
			}
			a, ok, err := b.audio(ctx)
			// Without an audio system nobody knows. Then the key mutes, as that can't make it louder
			return device.Volume{Level: a.level, Known: ok, Muted: ok && a.muted}, err == nil, err
		}, func(on, explicit bool) error {
			if explicit {
				return s.mute(ctx, on)
			}
			if err := target.CheckUnmuteRetry(ctx, s.Volume); err != nil {
				return err
			}
			return send()
		})
	case 0x65, 0x66:
		return target.MuteVolume(ctx, code == 0x65, unknownTVVolume, func(_ int, _ bool) error { return send() })
	default:
		return send()
	}
}

// volumeKeys gives use the audio system's keys, for turning it up within a limit.
func (s *session) volumeKeys(ctx context.Context, use func(context.Context, device.VolumeKeys) error) error {
	return use(ctx, volumeKeys{s})
}

type volumeKeys struct{ *session }

// RoundsVolume: the audio system says its level as 0 to 100, whatever its own steps (device.RoundedVolume).
func (volumeKeys) RoundsVolume() {}

// VolumeKey asks for the level until two answers in a row are the same: an audio system may answer
// before it's done with the press.
func (k volumeKeys) VolumeKey(ctx context.Context, from int, up bool) (device.Volume, error) {
	b, err := k.bus(ctx)
	if err != nil {
		return device.Volume{}, err
	}
	end := time.Now().Add(reportWait)
	var last audio
	var ok bool
	err = k.give(ctx, func(ctx context.Context) (err error) {
		last, ok, err = b.volStep(ctx, up)
		return err
	})
	if errors.Is(err, keypress.ErrLate) {
		return device.Volume{}, err
	}
	for err == nil && ok {
		var now audio
		if now, ok, err = b.audio(ctx); err != nil || !ok {
			break
		}
		if time.Now().After(end) {
			return device.Volume{}, nil
		}
		if now.level != from && now.level == last.level {
			return device.Volume{Level: now.level, Known: true, Muted: now.muted}, nil
		}
		last = now
		select {
		case <-ctx.Done():
			return device.Volume{}, ctx.Err()
		case <-time.After(reportEvery):
		}
	}
	if err != nil {
		k.Close() // as press does: the next key opens the adapter again
	}
	return device.Volume{}, err
}

// How long the audio system has to say its level after a press within a limit, and how long that is
// left to settle before it's asked again.
const (
	reportWait  = 2 * time.Second
	reportEvery = 100 * time.Millisecond
)

func unknownTVVolume(context.Context) (device.Volume, error) {
	return device.Volume{}, nil
}
