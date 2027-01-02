package screen

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
)

var percents = lazy.Pattern(`(\d+)%`)

// Volume is an output's volume in percent: its loudest channel's.
func (p Pactl) Volume(ctx context.Context, sink string) (int, error) {
	r := p.run(ctx, "get-sink-volume", sink)
	loudest := -1
	for _, m := range percents.FindAllStringSubmatch(r.out, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil {
			loudest = max(loudest, n)
		}
	}
	if !r.ok() || loudest < 0 {
		return 0, failure("couldn't read the volume of a sound output (pactl)")
	}
	return loudest, nil
}

// SetVolume sets all of an output's channels.
func (p Pactl) SetVolume(ctx context.Context, sink string, percent int) error {
	if !p.run(ctx, "set-sink-volume", sink, fmt.Sprintf("%d%%", percent)).ok() {
		return failure("couldn't set the volume of a sound output (pactl)")
	}
	return nil
}

// Muted says whether an output is.
func (p Pactl) Muted(ctx context.Context, sink string) (bool, error) {
	r := p.run(ctx, "get-sink-mute", sink)
	said, ok := strings.CutPrefix(strings.TrimSpace(r.out), "Mute: ")
	if !r.ok() || !ok || said != "yes" && said != "no" {
		return false, failure("couldn't ask whether a sound output is muted (pactl)")
	}
	return said == "yes", nil
}

// Mute has an output play nothing, or play again.
func (p Pactl) Mute(ctx context.Context, sink string, on bool) error {
	to := "0"
	if on {
		to = "1"
	}
	if !p.run(ctx, "set-sink-mute", sink, to).ok() {
		return failure("couldn't mute a sound output, or play it again (pactl)")
	}
	return nil
}

// TVSound says whether an output is the one that the wireless screen's sound goes to the TV by.
func TVSound(sink string) bool { return ours(sink) }
