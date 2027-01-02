package caster

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os/exec"
	"slices"

	"github.com/eyadsibai/rimokon/core/internal/shared/webserve"
)

// Speakers take sound that has no length for a radio station: there's no place to jump to in it, and maybe no pause. So
// converted sound whose length is known goes to them as a file, though there's none: each part that they ask for is
// converted then. That works as every frame of this MP3 has as many bytes as any other, and doesn't need the one before.
const (
	frameBytes   = 960   // 320 kbit/s at 48 kHz (Target.sound)
	frameSeconds = 0.024 // 1152 samples
)

// asFile is the same sound as a file of this many seconds. ffmpeg adds silence where there's less of it than that.
func (c *Conversion) asFile(length float64) *Conversion {
	f := *c
	f.frames = int64(math.Ceil(length / frameSeconds))
	f.Audio = append(slices.Clone(c.Audio), "-af", "apad", "-reservoir", "0", "-write_xing", "0", "-id3v2_version", "0")
	return &f
}

// isFile is whether it's that: not a stream, which the TV gets from a place on as it's converted.
func (c *Conversion) isFile() bool { return c != nil && c.frames > 0 }

// piece passes on only so many bytes of what's written to it, after the first few. Then it's full (errCut).
type piece struct {
	to         io.Writer
	skip, left int64
}

func (p *piece) Write(b []byte) (int, error) {
	drop := min(p.skip, int64(len(b)))
	p.skip -= drop
	b = b[drop:]
	n, err := p.to.Write(b[:min(int64(len(b)), p.left)])
	if p.left -= int64(n); err == nil && p.left == 0 {
		err = errCut
	}
	return int(drop) + n, err
}

// serveAsFile converts the part that's asked for.
func (v *Sent) serveAsFile(w http.ResponseWriter, r *http.Request, from string) {
	start, length := webserve.Part(w, r, v.Convert.frames*frameBytes, v.Convert.mime(), "", v.letIn())
	if length == 0 {
		return
	}
	v.asks(from)
	v.sends(w, r, from, func(ctx context.Context, to io.Writer, _ func()) {
		at := float64(start/frameBytes) * frameSeconds
		read := v.server.readRelays(v.Convert)
		_, err := v.Convert.run(ctx, v.server.ffmpegEnv(v.Convert), &piece{to: to, skip: start % frameBytes, left: length}, at, v.server.log)
		read()
		var failed *exec.ExitError
		v.failed.Store(errors.As(err, &failed))
		if v.server.Debug {
			how := "ffmpeg ended before that was all"
			switch {
			case errors.Is(err, errHungUp):
				how = "the speaker hung up"
			case errors.Is(err, errCut):
				how = "that was all"
			}
			v.server.log("INFO", fmt.Sprintf("%d bytes of the sound were asked for, from %d on: %s", length, start, how))
		}
	})
}
