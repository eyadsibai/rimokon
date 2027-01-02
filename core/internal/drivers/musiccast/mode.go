package musiccast

import (
	"context"
	"fmt"
	"net/url"
	"slices"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/drivers/speaker"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// Sound programs, from Yamaha's specification (Rev. 1.10): sound_program_list in getFeatures (4.2,
// page 9), sound_program in getStatus (5.1, page 35) and setSoundProgram (5.8, page 40).

// programs are the zone's, as it writes them.
func (s *Speaker) programs(ctx context.Context) ([]string, error) {
	features, err := s.get(ctx, "system/getFeatures")
	if err != nil {
		return nil, err
	}
	zoneList, err := s.list(features.Get("zone"), "zone")
	if err != nil {
		return nil, err
	}
	for _, v := range zoneList {
		z := jsonv.AsObject(v)
		if z.Get("id") != any(s.zone) {
			continue
		}
		list, err := s.list(z.Get("sound_program_list"), "sound_program_list")
		if err != nil {
			return nil, err
		}
		var programs []string
		for _, v := range list {
			if id, ok := v.(string); ok && validProgram(id) {
				programs = append(programs, id)
			}
		}
		if len(programs) > 0 {
			return programs, nil
		}
	}
	return nil, speaker.Fail(device.ErrCantDo, fmt.Sprintf("this zone (%s) has no sound programs (MusicCast)", s.zone), nil)
}

// validProgram says whether id is written as the ones the specification lists (page 95): it's
// printed on a terminal.
func validProgram(id string) bool {
	return id != "" && len(id) <= 64 && !slices.ContainsFunc([]rune(id), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-')
	})
}

// program is the one the zone is at, as it writes it.
func (s *Speaker) program(ctx context.Context) (string, error) {
	status, err := s.get(ctx, s.zone+"/getStatus")
	if err != nil {
		return "", err
	}
	id, _ := status.Get("sound_program").(string)
	if !validProgram(id) {
		return "", speaker.Fail(device.ErrBadReply, s.host+" answered getStatus without a sound program (MusicCast)", nil)
	}
	return id, nil
}

func (s *Speaker) SoundModes(ctx context.Context) (device.SoundModes, error) {
	ctx, cancel, err := s.begin(ctx)
	if err != nil {
		return device.SoundModes{}, err
	}
	defer cancel()
	programs, err := s.programs(ctx)
	return device.SoundModes{Names: device.ModeNames(programs), FromSpeaker: true}, err
}

func (s *Speaker) SoundMode(ctx context.Context) (string, error) {
	ctx, cancel, err := s.begin(ctx)
	if err != nil {
		return "", err
	}
	defer cancel()
	now, err := s.program(ctx)
	return device.ModeName(now), err
}

func (s *Speaker) SetSoundMode(ctx context.Context, name string) (string, error) {
	ctx, cancel, err := s.begin(ctx)
	if err != nil {
		return "", err
	}
	defer cancel()
	programs, err := s.programs(ctx)
	if err != nil {
		return "", err
	}
	id, ok := device.ModeNamed(name, programs)
	if !ok {
		return "", speaker.Fail(device.ErrNoSuchMode, "no such sound program (MusicCast)", nil)
	}
	now, err := s.program(ctx)
	if err != nil || now == id {
		return device.ModeName(now), err
	}
	if _, err := s.get(ctx, s.zone+"/setSoundProgram?program="+url.QueryEscape(id)); err != nil {
		return "", err
	}
	if now, err = s.program(ctx); err != nil {
		return "", err
	}
	if now != id {
		return "", speaker.Fail(device.ErrBadReply, fmt.Sprintf("%s took %s, and is still at %s (MusicCast)", s.host, device.ModeName(id), device.ModeName(now)), nil)
	}
	return device.ModeName(now), nil
}
