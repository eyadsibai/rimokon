package sonos

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// Night sound and speech enhancement, which Sonos's home theatre players have. They're a switch
// each, and a mode is what both are at: so there's always one mode that's on, as with other speakers.
//
// Sonos has no public document for this. GetEQ and SetEQ are in the RenderingControl description
// that a player serves (/xml/RenderingControl1.xml), and their EQTypes are the ones listed at
// https://sonos.svrooij.io/services/rendering-control.html: NightMode, DialogLevel, and on newer
// players SpeechEnhanceEnabled, with DialogLevel for how strong it is.
type mode struct {
	name          string
	night, speech bool
}

var modes = []mode{{"normal", false, false}, {"night_sound", true, false}, {"speech_enhancement", false, true},
	{"night_sound_and_speech", true, true}}

func modeNamed(name string) (mode, bool) {
	i := slices.IndexFunc(modes, func(m mode) bool { return m.name == device.ModeName(name) })
	if i < 0 {
		return mode{}, false
	}
	return modes[i], true
}

// ValidMode says whether it's one of the modes.
func ValidMode(name string) bool {
	_, ok := modeNamed(name)
	return ok
}

// eq is one of the player's switches: false in has when the player refuses to say it.
func (s *Speaker) eq(ctx context.Context, eqType string) (on, has bool, err error) {
	xml, err := s.call(ctx, renderingControl, "GetEQ", []arg{{"InstanceID", "0"}, {"EQType", eqType}})
	var fault *transportFault // the player's own refusal, and not a page of some other kind
	if errors.As(err, &fault) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	n, err := number(xml, "CurrentValue")
	if err == nil && n > 1 {
		err = device.Errorf(device.ErrBadReply, fmt.Sprintf("the speaker says %s is %d, which isn't on or off", eqType, n))
	}
	return n == 1, true, err
}

func (s *Speaker) setEQ(ctx context.Context, eqType string, on bool) error {
	v := "0"
	if on {
		v = "1"
	}
	_, err := s.call(ctx, renderingControl, "SetEQ", []arg{{"InstanceID", "0"}, {"EQType", eqType}, {"DesiredValue", v}})
	return err
}

// switches are what the player is at, and the EQType of its switch for speech.
func (s *Speaker) switches(ctx context.Context) (now mode, speech string, err error) {
	none := device.Errorf(device.ErrCantDo, "this Sonos has no night sound or speech enhancement (its home theatre players do)")
	has := false
	if now.night, has, err = s.eq(ctx, "NightMode"); err != nil {
		return now, "", err
	} else if !has {
		return now, "", none
	}
	for _, speech = range []string{"SpeechEnhanceEnabled", "DialogLevel"} {
		if now.speech, has, err = s.eq(ctx, speech); err != nil || has {
			break
		}
	}
	if err == nil && !has {
		err = none
	}
	i := slices.IndexFunc(modes, func(m mode) bool { return m.night == now.night && m.speech == now.speech })
	return modes[i], speech, err
}

func (s *Speaker) SoundModes(ctx context.Context) (device.SoundModes, error) {
	if _, _, err := s.switches(ctx); err != nil {
		return device.SoundModes{}, err
	}
	names := make([]string, len(modes))
	for i, m := range modes {
		names[i] = m.name
	}
	return device.SoundModes{Names: names, FromSpeaker: true}, nil
}

func (s *Speaker) SoundMode(ctx context.Context) (string, error) {
	now, _, err := s.switches(ctx)
	if err != nil {
		return "", err
	}
	return now.name, nil
}

func (s *Speaker) SetSoundMode(ctx context.Context, name string) (string, error) {
	wanted, ok := modeNamed(name)
	if !ok {
		return "", device.Errorf(device.ErrNoSuchMode, "no such sound mode")
	}
	was, speech, err := s.switches(ctx)
	if err != nil || was == wanted {
		return was.name, err
	}
	if was.night != wanted.night {
		if err := s.setEQ(ctx, "NightMode", wanted.night); err != nil {
			return "", err
		}
	}
	if was.speech != wanted.speech {
		if err := s.setEQ(ctx, speech, wanted.speech); err != nil {
			if was.night != wanted.night && errors.Is(err, device.ErrRefused) { // neither, then
				err = errors.Join(err, s.setEQ(ctx, "NightMode", was.night))
			}
			return "", err
		}
	}
	now, _, err := s.switches(ctx)
	if err == nil && now != wanted {
		err = device.Errorf(device.ErrBadReply, "the speaker took "+strconv.Quote(wanted.name)+", and is still at "+now.name)
	}
	return now.name, err
}
