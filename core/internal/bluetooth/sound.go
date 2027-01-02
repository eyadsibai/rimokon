package bluetooth

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/screen"
)

// Sound is this computer's sound server (screen.Pactl). Its outputs are called sinks.
type Sound interface {
	Up(ctx context.Context) (bool, error)
	DefaultSink(ctx context.Context) (string, error)
	Sinks(ctx context.Context) ([]screen.Sink, error)
	Streams(ctx context.Context) ([]screen.Stream, error)
	SetDefault(ctx context.Context, sink string) error
	Move(ctx context.Context, stream, sink string) error
	Volume(ctx context.Context, sink string) (int, error)
	SetVolume(ctx context.Context, sink string, percent int) error
	Muted(ctx context.Context, sink string) (bool, error)
	Mute(ctx context.Context, sink string, on bool) error
}

var errOnWireless = &Lack{"this computer's sound goes to the TV with its wireless screen", "have it here first, with: rimokon screen audio local"}

// output is a device's among the sound server's: bluez_output.AA_BB_CC_DD_EE_FF.1 with PipeWire, and
// bluez_sink.AA_BB_CC_DD_EE_FF.a2dp_sink with PulseAudio.
func output(sinks []screen.Sink, address string) (screen.Sink, bool) {
	for _, s := range sinks {
		if isOutput(s.Name, address) {
			return s, true
		}
	}
	return screen.Sink{}, false
}

func isOutput(sink, address string) bool {
	return overBluetooth(sink) && strings.Contains(digits(sink), digits(address))
}

func overBluetooth(sink string) bool { return strings.HasPrefix(sink, "bluez") }

// digits are an address's, without what stands between them.
func digits(s string) string {
	return strings.NewReplacer(":", "", "_", "", "-", "").Replace(strings.ToLower(s))
}

// has says whether an output is there.
func has(sinks []screen.Sink, name string) bool {
	return name != "" && slices.ContainsFunc(sinks, func(s screen.Sink) bool { return s.Name == name })
}

// on are what plays on an output.
func on(ctx context.Context, s Sound, sink screen.Sink) ([]string, error) {
	streams, err := s.Streams(ctx)
	var ids []string
	for _, st := range streams {
		if st.Sink == sink.Index || st.Sink == sink.Name {
			ids = append(ids, st.ID)
		}
	}
	return ids, err
}

// before is the sound of this computer as it was.
type before struct {
	sink    string
	percent int
	muted   bool
}

// soundNow is an error when the sound can't go anywhere else.
func soundNow(ctx context.Context, s Sound) (before, error) {
	up, err := s.Up(ctx)
	if err != nil {
		return before{}, err
	}
	if !up {
		return before{}, ErrNoServer
	}
	b := before{}
	if b.sink, err = s.DefaultSink(ctx); err != nil {
		return b, err
	}
	if screen.TVSound(b.sink) {
		return b, errOnWireless
	}
	sinks, err := s.Sinks(ctx)
	if err != nil {
		return b, err
	}
	if !has(sinks, b.sink) { // (pactl says @DEFAULT_SINK@, or an output without a use, when there's none)
		b.sink = ""
		return b, nil
	}
	if b.percent, err = s.Volume(ctx, b.sink); err != nil {
		return b, err
	}
	b.muted, err = s.Muted(ctx, b.sink)
	return b, err
}

// quiet turns an output down to most, and never up.
func quiet(ctx context.Context, s Sound, sink string, most int) (percent int, err error) {
	if percent, err = s.Volume(ctx, sink); err != nil || percent <= most {
		return percent, err
	}
	return most, s.SetVolume(ctx, sink, most)
}

// take makes an output the default one, and moves there what plays on the one before.
func take(ctx context.Context, s Sound, to, from string) error {
	if err := s.SetDefault(ctx, to); err != nil {
		return errors.New("the sound server didn't take the Bluetooth output as its default (pactl)")
	}
	sinks, err := s.Sinks(ctx)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(sinks, func(x screen.Sink) bool { return x.Name == from })
	if at < 0 {
		return nil
	}
	// What follows the default output has gone with it already (PipeWire, PulseAudio since 14)
	streams, err := on(ctx, s, sinks[at])
	if err != nil {
		return err
	}
	for _, id := range streams {
		if err := s.Move(ctx, id, to); err != nil {
			return errors.New("something that plays couldn't be moved to the Bluetooth output (pactl)")
		}
	}
	return nil
}
