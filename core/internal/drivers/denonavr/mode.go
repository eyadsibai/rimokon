package denonavr

import (
	"context"
	"errors"
	"net"
	"slices"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// modes are what the MS command takes, from Denon's "AVR control protocol" for the AVR-X1100W to
// X7200W (Ver. 06, 2015), pages 9 to 13, and STANDARD from the older one for the AVR-X2000/E400
// (Ver. 03, 2013), page 13. A receiver has no command that lists its own, and the tables show that
// some models have fewer: AURO3D, for one, is an upgrade.
var modes = []string{"MOVIE", "MUSIC", "GAME", "AUTO", "DIRECT", "PURE DIRECT", "STEREO", "MCH STEREO", "STANDARD", "DOLBY DIGITAL",
	"DTS SURROUND", "ROCK ARENA", "JAZZ CLUB", "MONO MOVIE", "MATRIX", "VIDEO GAME", "VIRTUAL", "WIDE SCREEN", "SUPER STADIUM",
	"CLASSIC CONCERT", "AURO3D", "AURO2DSURR"}

// sorts are the modes for which the receiver picks one of its own by what's playing, and says that
// one (Ver. 06, pages 9 to 13: DOLBY DIGITAL can become DOLBY D+DS).
var sorts = []string{"MOVIE", "MUSIC", "GAME", "AUTO", "STANDARD", "DOLBY DIGITAL", "DTS SURROUND"}

// ValidMode says whether MS takes the mode.
func ValidMode(name string) bool {
	_, err := device.ModeNamed(name, modes)
	return err == nil
}

func (s *Speaker) SoundModes(context.Context) (device.SoundModes, error) {
	return device.SoundModes{IDs: modes}, nil
}

func (s *Speaker) SoundMode(ctx context.Context) (now string, err error) {
	err = s.withConn(ctx, func(c *connection) error {
		now, err = c.query("MS", validLabel)
		return err
	})
	return now, err
}

func (s *Speaker) SetSoundMode(ctx context.Context, name string) (now string, err error) {
	mode, err := device.ModeNamed(name, modes)
	if err != nil {
		return "", err
	}
	is := func(says string) bool { return says == mode || says == "DSD "+mode } // DIRECT's, page 9
	sort := slices.Contains(sorts, mode)
	err = s.withConn(ctx, func(c *connection) error {
		if now, err = c.query("MS", validLabel); err != nil || !sort && is(now) {
			return err
		}
		confirms := is
		if sort {
			confirms = validLabel
		}
		now, err = c.exchange("MS"+mode, "MS", confirms)
		if errors.Is(err, device.ErrNoAnswer) {
			return device.Errorf(device.ErrRefused, "the receiver didn't take that sound mode; this model may not have it")
		}
		if err == nil && sort { // its first answer can be the mode it was at (page 2, F): it's asked again
			now, err = c.query("MS", validLabel)
		}
		return err
	})
	if !sort && err == nil {
		now = mode
	}
	return now, err
}

// IP Control gives no serial number. Report the address
// of the receiver that answered.
func (s *Speaker) ActivityPeer(ctx context.Context) (string, error) {
	var host string
	err := s.withConn(ctx, func(c *connection) error {
		if _, err := c.query("MS", validLabel); err != nil {
			return err
		}
		var err error
		host, _, err = net.SplitHostPort(c.raw.RemoteAddr().String())
		return err
	})
	return host, err
}
