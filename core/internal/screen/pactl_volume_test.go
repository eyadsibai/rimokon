package screen

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// What pactl says of an output's volume, as PipeWire 1.4's does (its channels may differ), and what it's told.
func TestVolumeOfAnOutput(t *testing.T) {
	const even = `Volume: front-left: 45875 /  70% / -9.29 dB,   front-right: 45875 /  70% / -9.29 dB\n        balance 0.00`
	ctx, p := context.Background(), Pactl{}
	for _, c := range []struct {
		says string
		want int
		ok   bool
	}{
		{even, 70, true},
		{strings.Replace(even, "front-right: 45875 /  70%", "front-right: 65536 / 100%", 1), 100, true},
		{"Volume: mono: 0 /   0% / -inf dB", 0, true},
		{"", 0, false},
		{"FAIL", 0, false},
	} {
		says(t, "pactl get-sink-volume out="+c.says)
		if got, err := p.Volume(ctx, "out"); got != c.want || (err == nil) != c.ok {
			t.Errorf("%q: %d, %v", c.says, got, err)
		}
	}
	for said, want := range map[string]string{"Mute: yes": "true", "Mute: no": "false", "": "no answer", "Mute: perhaps": "no answer", "FAIL": "no answer"} {
		says(t, "pactl get-sink-mute out="+said)
		got := "no answer"
		if muted, err := p.Muted(ctx, "out"); err == nil && muted {
			got = "true"
		} else if err == nil {
			got = "false"
		}
		if got != want {
			t.Errorf("%q: muted %s, want %s", said, got, want)
		}
	}

	ran := says(t)
	for _, err := range []error{p.SetVolume(ctx, "out", 35), p.Mute(ctx, "out", true), p.Mute(ctx, "out", false)} {
		if err != nil {
			t.Error(err)
		}
	}
	told := ran()
	for i := range told {
		told[i], _, _ = strings.Cut(told[i], " [") // (the desktop's variables)
	}
	if want := []string{"pactl set-sink-volume out 35%", "pactl set-sink-mute out 1", "pactl set-sink-mute out 0"}; !slices.Equal(told, want) {
		t.Errorf("pactl was told %q, want %q", told, want)
	}
	says(t, "pactl set-sink=FAIL")
	if p.SetVolume(ctx, "out", 35) == nil || p.Mute(ctx, "out", true) == nil {
		t.Error("what pactl refused is taken as done")
	}
}
