package lg

import (
	"context"
	"errors"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
)

// Sound over Bluetooth (device.BluetoothPlayer): the TV takes a connection, and plays what comes over it,
// while it shows Sound Share.

const soundShareName = "Sound Share"

func (s *session) BluetoothShown(ctx context.Context) (shown bool, now string, err error) {
	if s.saysOff(ctx) {
		return false, "", device.Errorf(device.ErrOff, "the TV is off")
	}
	now, err = s.screenID(ctx)
	return now == apps.SoundShare, now, err
}

// saysOff is whether the TV says that it's in standby, where it answers and opens nothing, or on its way to
// another state.
func (s *session) saysOff(ctx context.Context) bool {
	p, err := s.tv.callWithin(ctx, "ssap://com.webos.service.tvpower/power/getPowerState", nil, screenWait)
	if err != nil {
		return false
	}
	state, _ := p.Get("state").(string)
	processing, _ := p.Get("processing").(string)
	return state != "" && !powerOn(state) || processing != ""
}

// OpenBluetooth shows Sound Share. It notes nothing for rimokon close, which has its own way out of it
// (LeaveScreen): who opened it here knows what was on before.
func (s *session) OpenBluetooth(ctx context.Context) error {
	if err := s.Reopen(ctx, apps.SoundShare); err != nil {
		return err
	}
	s.awaitScreen(ctx, func(id string) bool { return id == apps.SoundShare })
	return nil
}

// awaitScreen waits for what the TV was told to show: it answers first, and a real LG shows it up to 0.7 s
// later. One that takes longer, or doesn't say what it shows, isn't waited for.
func (s *session) awaitScreen(ctx context.Context, is func(id string) bool) {
	ctx, cancel := context.WithTimeout(ctx, screenWait)
	defer cancel()
	for {
		if id, err := s.screenID(ctx); err != nil || is(id) {
			return
		}
		if sleepCtx(ctx, 150*time.Millisecond) != nil {
			return
		}
	}
}

// BluetoothName is the TV's name over UPnP, like "[LG] webOS TV OLED55C1PVA". LG's manuals have the same form
// for the name that a phone sees over Bluetooth. That both are always the same wasn't tried on a real TV.
func (s *session) BluetoothName(ctx context.Context) (name string, err error) {
	for _, st := range []string{"urn:lge-com:service:webos-second-screen:1", dlna.AVT} {
		if name, err = dlna.FriendlyName(ctx, s.tv.host, st); err == nil {
			return name, nil
		}
	}
	return "", err
}

// LeaveBluetooth opens was, the app or input from before, unless the TV has left Sound Share by now, or is off.
func (s *session) LeaveBluetooth(ctx context.Context, was string) error {
	now, err := s.screenID(ctx)
	if err != nil || now != apps.SoundShare || s.saysOff(ctx) {
		return err
	}
	if err := s.leaveSoundShare(ctx, was); err != nil {
		return err
	}
	// What's next on the TV mustn't be covered by what was opened here
	s.awaitScreen(ctx, func(id string) bool { return id != apps.SoundShare })
	return nil
}

func (s *session) leaveSoundShare(ctx context.Context, was string) error {
	if input := s.ActivityInput(was); input != "" {
		return s.SetInput(ctx, device.Input{ID: input})
	}
	if was != "" {
		return s.Reopen(ctx, was)
	}
	// A real C1 (webOS 6) refuses this, and then the person has to choose
	_, err := s.tv.callWithin(ctx, "ssap://system.launcher/close", map[string]any{"id": apps.SoundShare}, screenWait)
	var refusal tvError
	if errors.As(err, &refusal) && closeDenied(refusal) {
		return device.Errorf(device.ErrRefused, chooseInput)
	}
	return typed(err)
}
