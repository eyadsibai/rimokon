// Package dlnatv is the driver for a TV set up for casting only (kind dlna: any DLNA/UPnP
// renderer), over shared/dlna. It's a port of the bash beam's function for it (dlna_tv),
// which ran the dlna tool: status, vol, mute, unmute and host, said as it said them.
// Everything else such a TV can't do, which beam words as that function did (the dlna voice
// in cli); beam cast is the caster's.
package dlnatv

import (
	"cmp"
	"context"
	"errors"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/shared/follow"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

func init() { device.Register("dlna", device.Kind{New: New, Name: "DLNA", GenericRenderer: true}) }

// Driver is one TV, as set up.
type Driver struct {
	name, host string
	known      *follow.Known // nil for an address given in place of the one saved
	given      bool          // CAST_HOST gives the address saved, or it's pinned: it's never left for another
}

// New is the driver for a TV set up as BEAM_TV_<name>="dlna <host>". CAST_HOST, when set, is
// its address instead (as the bash beam took it).
func New(c device.Config) device.Driver {
	other := config.OtherAddress("dlna")
	d := &Driver{name: c.Name, host: cmp.Or(other, c.Host), given: other != "" || c.Pinned}
	if other == "" || other == c.Host {
		d.known = known(c)
	}
	return d
}

// Info says which TV it drives; Host is the address it reaches (CAST_HOST's, if set).
func (d *Driver) Info() device.Info { return device.Info{Kind: "dlna", Name: d.name, Host: d.host} }

// Host is where the TV is now (device.Locator: rimokon tv host).
func (d *Driver) Host(ctx context.Context) (string, error) {
	if d.host == "" {
		return "", device.NoAddress()
	}
	return d.where(ctx, true)
}

// Connect connects to nothing: DLNA has no connection to hold, and each request finds the
// TV's service again, as the dlna tool did. The TV itself is found first (host.go).
func (d *Driver) Connect(ctx context.Context, mode device.PairMode) (device.Session, error) {
	return d.open(ctx, true)
}

// ConnectForStatus is Connect for what's asked every few seconds: the TV isn't looked for.
func (d *Driver) ConnectForStatus(ctx context.Context) (device.Session, error) {
	return d.open(ctx, false)
}

func (d *Driver) open(ctx context.Context, look bool) (device.Session, error) {
	if d.host == "" {
		return nil, device.NoAddress()
	}
	host, err := d.where(ctx, look)
	if err != nil {
		return nil, err
	}
	s := &session{host: host}
	if d.known != nil && d.known.Moved() {
		s.name = d.name
	}
	return s, nil
}

type session struct {
	// What a TV set up for casting only can't do (Power and Foreground below too).
	device.NoKeys
	device.NoApps
	device.NoInputs

	host string
	name string // the TV's in the settings, when it was followed to host: they may still have the old address
}

func (s *session) Close() error { return nil }

// Status is what dlna_tv said: the TV is on while its player answers (many TVs answer volume
// only while playing), the app is the player's state, lowercased, and the volume as the TV
// says it. A volume it didn't answer is left unanswered: still a TV that answered.
func (s *session) Status(ctx context.Context) (device.Status, error) {
	state, err := dlna.State(ctx, s.host)
	if errors.Is(err, dlna.ErrDiscoveryTimeout) {
		return device.Status{}, device.Wrap(device.ErrUnreachable, "", err)
	}
	if err != nil {
		return device.Status{}, err
	}
	st := device.Status{Power: "Active", App: strings.ToLower(state), Answered: device.Answered{Power: true, App: true}}
	if vol, err := s.Volume(ctx); err == nil {
		st.Volume, st.Answered.Volume = vol, true
	}
	return st, nil
}

// level is the volume the dlna tool printed: its digits, or "?" when the TV didn't say.
func level(text string) device.Volume {
	if text == "?" || !textfmt.IsDigits(text) {
		return device.Volume{}
	}
	n := 0
	for _, r := range text {
		n = min(n*10+textfmt.DigitValue(r), 1<<30)
	}
	return device.Volume{Level: n, Known: true}
}

func (s *session) Volume(ctx context.Context) (device.Volume, error) {
	text, muted, err := dlna.Sound(ctx, s.host)
	if err != nil {
		return device.Volume{}, err
	}
	vol := level(text)
	vol.Muted = muted != nil && *muted // one that doesn't say is taken for a TV with its sound on
	return vol, nil
}

// SetVolume sets a level, held to 0-100. DLNA has no steps: one goes from the level that the TV says.
func (s *session) SetVolume(ctx context.Context, ch device.VolumeChange) error {
	return s.audioTarget().ChangeVolumeViaAbsolute(ctx, ch, 1, s.policyVolume, func(change device.VolumeChange, _ int, _ bool) error {
		if change.Step != 0 {
			now, err := s.policyVolume(ctx)
			if err != nil {
				return err
			}
			if !now.Known {
				return device.Errorf(device.ErrCantDo, "the TV didn't say its volume, so it can't go up or down by a step; try again while it plays something, or give a number")
			}
			change.To = now.Level + change.Step
		}
		return dlna.SetVolume(ctx, s.host, change.To)
	})
}

func (s *session) Mute(ctx context.Context, on bool) error {
	return s.audioTarget().MuteVolume(ctx, on, s.policyVolume, func(_ int, _ bool) error {
		return dlna.SetMute(ctx, s.host, on)
	})
}

// Power: such a TV is on while its player answers, and nothing turns it off over DLNA.
func (s *session) Power(ctx context.Context, on bool) error {
	if !on {
		return device.Unsupported("turn off")
	}
	_, err := dlna.State(ctx, s.host)
	return err
}

// Foreground is in its own words, not NoApps's. What a kind doesn't register isn't asked of it.
func (s *session) Foreground(context.Context) (device.App, error) {
	return device.App{}, device.Unsupported("say what's on screen")
}
func (s *session) audioTarget() device.AudioTarget {
	return device.AudioTarget{Output: "tv", Info: device.Info{Kind: "dlna", Name: s.name, Host: s.host}, ConfirmedName: s.name != ""}
}

func (s *session) policyVolume(ctx context.Context) (device.Volume, error) {
	vol, err := dlna.VolumeForPolicy(ctx, s.host)
	return vol, err
}
