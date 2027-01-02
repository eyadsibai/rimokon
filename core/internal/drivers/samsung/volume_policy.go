package samsung

import (
	"context"
	"errors"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
)

func (s *session) audioTarget(host string) device.AudioTarget {
	return device.AudioTarget{Output: "tv", Info: device.Info{Kind: "samsung", Name: s.d.info.Name, Host: host},
		ConfirmedName: s.d.followed(host), Settings: s.audioSettings}
}

// policyVolume is the level for the volume limits, over DLNA. A level that isn't known says
// nothing about the TV by itself (many answer DLNA only now and then), so what else is known of
// it decides whether it can't be reached: the remote's connection, or else its REST API.
func (s *session) policyVolume(ctx context.Context) (device.Volume, error) {
	host, err := s.d.where(ctx)
	if err != nil {
		return device.Volume{}, err
	}
	vol, err := dlna.VolumeForPolicy(ctx, host)
	if err == nil && vol.Known || ctx.Err() != nil {
		return vol, err
	}
	if s.ch != nil {
		select {
		case <-s.ch.done:
			return vol, s.keyErr(&remoteErr{device.ErrUnreachable, "Connection to remote host was lost."})
		default:
			return vol, err
		}
	}
	if errors.Is(err, dlna.ErrDiscoveryTimeout) {
		if _, ok := s.d.deviceInfo(ctx, host, 3*time.Second); !ok {
			return vol, notReachable(host)
		}
	}
	return vol, err
}

func (s *session) policyKey(ctx context.Context, code string, hold bool, send func() error) error {
	switch code {
	case "KEY_VOLUP", "KEY_VOLDOWN", "KEY_MUTE":
	default:
		return send()
	}
	host, err := s.d.where(ctx)
	if err != nil {
		return err
	}
	target := s.audioTarget(host)
	if code == "KEY_MUTE" {
		said := false
		err := target.ToggleMute(ctx, func(ctx context.Context) (device.Volume, bool, error) {
			vol, err := s.policyVolume(ctx)
			said = err == nil && vol.Known
			return vol, false, err // the key only switches between on and off
		}, func(_, _ bool) error { return send() })
		if !said || hold || !errors.Is(err, device.ErrVolumePolicy) {
			return err
		}
		// Muting works however loud the TV is, when that's what the key would do
		if muted, silent := dlna.GetMute(ctx, host); muted || silent != nil {
			return err
		}
		return s.Mute(ctx, true)
	}
	step, points := 1, 1
	if hold {
		points = 0 // The TV decides held-key repeat; there is no safe upper bound.
	}
	if code == "KEY_VOLDOWN" {
		step = -1
	}
	return target.ChangeVolume(ctx, device.VolumeChange{Step: step}, points, s.policyVolume, func(ch device.VolumeChange, _ int, active bool) error {
		if active && ch.Step == 0 {
			return s.d.setVolume(ctx, host, ch.To)
		}
		return send()
	})
}

// Check again only after the channel opens and the key has been paced. A
// pairing delay or the key gap can cross a quiet-hour boundary. A TV repeats
// a held key itself, so an unbounded increase/toggle cannot be authorized
// for any output with quiet hours even when the window is not active yet.
func (s *session) checkAudioKey(ctx context.Context, cmd, code string) error {
	if code != "KEY_VOLUP" && code != "KEY_MUTE" {
		return nil
	}
	host, err := s.d.where(ctx)
	if err != nil {
		return err
	}
	target := s.audioTarget(host)
	if cmd == "Press" {
		if err := s.checkHeldAudioKey(ctx, code); err != nil {
			return err
		}
	}
	if code == "KEY_MUTE" {
		return target.CheckUnmuteRetry(ctx, s.policyVolume)
	}
	return target.CheckVolumeRetry(ctx, device.VolumeChange{Step: 1})
}

func (s *session) checkHeldAudioKey(ctx context.Context, code string) error {
	if code != "KEY_VOLUP" && code != "KEY_MUTE" {
		return nil
	}
	host, err := s.d.where(ctx)
	if err != nil {
		return err
	}
	limited, err := s.audioTarget(host).HasQuietHours(ctx)
	if err != nil {
		return err
	}
	if limited {
		return device.Wrap(device.ErrCantDo, "volume limit: can't safely hold this key with quiet hours configured", device.ErrVolumePolicy)
	}
	return nil
}
