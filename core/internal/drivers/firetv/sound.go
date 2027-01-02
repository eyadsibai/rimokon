package firetv

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// The volume. A TV set with Fire OS, or a stick that plays on a Bluetooth speaker, has a level of its own. Otherwise a
// stick gives its sound at one level to the TV or soundbar it's plugged into, and passes the volume keys on to that:
// only that device knows how loud it is.

func noLevel() error {
	return device.Errorf(device.ErrCantDo, "the Fire TV doesn't know the volume: the TV or soundbar it's plugged into plays the sound. vol up and vol down work")
}

// AudioDestination is what plays its sound, for the volume limits.
func (s *session) AudioDestination() device.AudioTarget {
	return device.AudioTarget{LockHost: s.reached(), Output: "tv", Info: device.Info{Kind: kind, Name: s.d.cfg.Name, Host: s.host},
		Settings: s.audioSettings}
}

// WarnOnInvalidConfig has rimokon pipe told when config.toml can't be read (device.SettingsWarner).
func (s *session) WarnOnInvalidConfig(w io.Writer, prefix string) {
	s.audioSettings.WarnOnInvalidConfig(w, prefix)
}

// limited says whether anything may limit the volume.
func (s *session) limited(ctx context.Context) bool {
	settings, err := s.AudioDestination().SettingsSnapshot()
	return err != nil || device.Limited(ctx, settings)
}

// heard is the TV's sound now.
func (s *session) heard(ctx context.Context) (sound, error) {
	r, err := s.ask(ctx, soundLine, commandWait)
	if err != nil {
		return sound{level: -1}, err
	}
	return soundFrom(textfmt.DecodeReplace(r.Out)), nil
}

// Volume is the level, in the TV's own steps.
func (s *session) Volume(ctx context.Context) (device.Volume, error) {
	now, err := s.heard(ctx)
	if err == nil && now.level < 0 && !now.muted {
		err = noLevel()
	}
	return now.volume(), err
}

// takesLevel says whether a TV can be told a level. Android has a command for it since 9. Android 14's answers as before,
// and does nothing when it comes over ADB. So that one goes to a level by the volume keys, as those before 9 do.
func takesLevel(api int) bool { return api >= android9 && api < android14 }

// SetVolume presses a volume key as often as Step says, or sets the level, where the TV has one.
func (s *session) SetVolume(ctx context.Context, change device.VolumeChange) error {
	points := 0 // what a key adds to the level, when the TV can be given one
	if change.Step == 0 || change.Step > 0 && s.limited(ctx) {
		now, err := s.heard(ctx)
		if err != nil {
			return err
		}
		if now.level < 0 && change.Step == 0 {
			return noLevel()
		}
		if now.top > 0 && change.Step == 0 && change.To > now.top {
			return device.Errorf(device.ErrCantDo, fmt.Sprintf("this Fire TV's volume goes from 0 to %d", now.top))
		}
		api, err := s.level(ctx)
		if err != nil {
			return err
		}
		if now.level >= 0 && takesLevel(api) {
			points = 1
		}
	}
	return s.AudioDestination().ChangeVolume(ctx, change, points, s.Volume, func(change device.VolumeChange, _ int, _ bool) error {
		if change.Step != 0 {
			return s.send(ctx, steps(change.Step)...)
		}
		return s.setLevel(ctx, change.To)
	})
}

// steps are the volume keys for some steps up or down.
func steps(by int) []int {
	code, n := volumeUp, by
	if by < 0 {
		code, n = volumeDown, -by
	}
	keys := make([]int, min(n, mostKeys))
	for i := range keys {
		keys[i] = code
	}
	return keys
}

// setLevel sets the level, or goes there by the volume keys on a TV that can't be told one. Then it looks whether it got
// there.
func (s *session) setLevel(ctx context.Context, to int) error {
	api, err := s.level(ctx)
	if err != nil {
		return err
	}
	run, press := s.do, s.send
	for round := 0; ; round++ {
		now, err := s.heard(ctx)
		switch {
		case err != nil:
			return err
		case now.level < 0: // it plays somewhere else by now
			return noLevel()
		case now.level == to && (!now.muted || to == 0):
			return nil
		case round == 4: // as many keys as it takes from one end to the other, if it has 100 steps
			return device.Wrap(device.ErrCantDo, "the Fire TV didn't take that volume", device.ErrRefused)
		}
		switch {
		case takesLevel(api) && api >= android11:
			_, err = run(ctx, "cmd media_session volume --show --stream 3 --set "+strconv.Itoa(to), commandWait)
		case takesLevel(api):
			_, err = run(ctx, "media volume --show --stream 3 --set "+strconv.Itoa(to), commandWait)
		case now.level == to: // muted, and there's no way but past it
			err = press(ctx, volumeUp, volumeDown)
		default:
			err = press(ctx, steps(to-now.level)...)
		}
		if err != nil {
			return err
		}
		run, press = s.ask, s.also // what it takes to get there belongs to the first
	}
}

// Mute turns the sound off or on, of the Fire TV itself: a stick can't mute the TV that it's plugged into.
func (s *session) Mute(ctx context.Context, on bool) error {
	return s.AudioDestination().MuteVolumeWithFallback(ctx, on, s.Volume, func(int, bool) error {
		now, err := s.heard(ctx)
		switch {
		case err != nil:
			return err
		case !now.muteKnown:
			return device.Errorf(device.ErrBadReply, "the Fire TV doesn't say whether it's muted, and its mute key turns the sound on as well as off. "+
				"To press it: "+s.d.run("tv key MUTE"))
		case now.muted == on:
			return nil
		}
		if err := s.send(ctx, muteKey); err != nil {
			return err
		}
		for range 5 {
			if now, err = s.heard(ctx); err != nil || now.muted == on {
				return err
			}
			if !sleep(ctx, lookAgain) {
				return ctx.Err()
			}
		}
		return device.ErrUnconfirmed
	}, nil)
}

// toggleMute is the mute key, within the volume limits.
func (s *session) toggleMute(ctx context.Context) error {
	return s.AudioDestination().ToggleMute(ctx, func(ctx context.Context) (device.Volume, bool, error) {
		now, err := s.heard(ctx)
		return now.volume(), now.muteKnown, err
	}, func(bool, bool) error { return s.send(ctx, muteKey) })
}

// lookAgain is how long after a key the TV is asked again what came of it. It's a variable for the tests.
var lookAgain = 300 * time.Millisecond

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
