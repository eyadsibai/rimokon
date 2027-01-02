package caster

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/bluetooth"
	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// bluetoothTV is a TV in the settings that plays this computer's sound over Bluetooth once its driver has
// opened the screen for that.
type bluetoothTV struct{ line *config.Dict }

// bluetoothTVOf is the TV of this name, nil for one that isn't set up, or whose driver has no such screen.
func bluetoothTVOf(name string) bluetooth.TV {
	line := tvLine(name)
	if line == nil || device.About(line.Value("kind")).BluetoothScreen == "" {
		return nil
	}
	return &bluetoothTV{line}
}

// now is its line in the settings by now: it may have got another address since (#187).
func (t *bluetoothTV) now() *config.Dict {
	if line := tvLine("=" + t.Label()); line != nil && line.Value("kind") == t.line.Value("kind") {
		return line
	}
	return t.line
}

func (t *bluetoothTV) Label() string { return t.line.Value("name") }

func (t *bluetoothTV) Screen() string { return device.About(t.line.Value("kind")).BluetoothScreen }

// ask connects to the TV for one question. Nobody is there to take a pairing prompt, so it asks for none.
func (t *bluetoothTV) ask(ctx context.Context, do func(device.BluetoothPlayer) error) error {
	d, err := device.Open(driverConfig(t.now()))
	if err != nil {
		return err
	}
	s, err := d.Connect(ctx, device.PairNever)
	if err != nil {
		return t.why(err)
	}
	defer s.Close()
	return t.why(do(s.(device.BluetoothPlayer)))
}

// why is what went wrong with the TV, for a person.
func (t *bluetoothTV) why(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, device.ErrNotPaired):
		return fmt.Errorf("%s isn't paired with Rimokon. Pair it first: rimokon -t %s pair", t.Label(), t.Label())
	case errors.Is(err, device.ErrOff), errors.Is(err, device.ErrUnreachable):
		return device.Wrap(bluetooth.ErrTVOff, t.Label()+" is off, or can't be reached. Turn it on, then try again", err)
	case errors.Is(err, device.ErrNoAnswer): // one that has only just turned on may not yet
		return device.Wrap(bluetooth.ErrTVOff, t.Label()+": "+err.Error(), err)
	}
	return fmt.Errorf("%s: %w", t.Label(), err)
}

// On counts one whose picture is off as off: its screen for Bluetooth has the name to compare, and may ask to allow
// this computer.
func (t *bluetoothTV) On(ctx context.Context) bool {
	return onNow(ctx, t.Label(), t.now().Value("host")) == device.On
}

func (t *bluetoothTV) TurnOn(ctx context.Context) bool {
	if !runRimokon(ctx, t.Label(), "", 15*time.Second, "tv", "on") {
		return false
	}
	runRimokon(ctx, t.Label(), "", 60*time.Second, "wait-tv", "45")
	return true
}

func (t *bluetoothTV) Showing(ctx context.Context) (was string, open bool, err error) {
	err = t.ask(ctx, func(tv device.BluetoothPlayer) (err error) {
		if open, was, err = tv.BluetoothShown(ctx); errors.Is(err, device.ErrOff) {
			return err
		}
		return nil // one that doesn't say what it shows can still be told to show that screen
	})
	return was, open, err
}

func (t *bluetoothTV) Open(ctx context.Context) error {
	return t.ask(ctx, func(tv device.BluetoothPlayer) error {
		if err := tv.OpenBluetooth(ctx); err != nil {
			return fmt.Errorf("it didn't open %s: %w", t.Screen(), err)
		}
		return nil
	})
}

func (t *bluetoothTV) Name(ctx context.Context) (name string, err error) {
	err = t.ask(ctx, func(tv device.BluetoothPlayer) (err error) {
		name, err = tv.BluetoothName(ctx)
		return err
	})
	return name, err
}

func (t *bluetoothTV) Leave(ctx context.Context, was string) error {
	return t.ask(ctx, func(tv device.BluetoothPlayer) error { return tv.LeaveBluetooth(ctx, was) })
}

// bluetoothLimit is the loudest that the sound may start on a TV, or on a device that isn't in the
// settings ("" for tv).
func bluetoothLimit(tv string) func() (percent int, limited bool) {
	return func() (int, bool) {
		s, err := config.Settings()
		if err != nil {
			return 0, false // it's no louder than this computer was
		}
		limits, now := s.VolumeLimits(), time.Now()
		if tv == "" {
			return limits.Lowest(now)
		}
		most, limited := limits.Cap("tv", tv, now)
		// A speaker that's linked to the TV makes its sound
		if speaker, too := limits.Cap("speaker", config.LinkedSpeaker(tvLine(tv)), now); too && (!limited || speaker < most) {
			most, limited = speaker, true
		}
		return most, limited
	}
}
