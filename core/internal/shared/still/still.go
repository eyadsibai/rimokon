// Package still makes a silent clip of one picture, for a TV to show for a while: a message, a presented page or a
// solid test pattern.
//
// It's made to play for that long, not to be held by Pause: a real LG had its screen saver over a paused clip after 2
// to 2.5 minutes (2027-01-02), and other TVs have one too.
package still

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Silence and SilenceCodec are FFmpeg's arguments for a sound track of silence. A real LG writes over the foot of a
// video without one, for some seconds, that it has no sound.
var (
	Silence      = []string{"-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo"}
	SilenceCodec = []string{"-c:a", "aac", "-b:a", "32k"}
)

// Clip is a clip to make, as an MP4.
type Clip struct {
	FFmpeg    string   // the program
	Env       []string // its environment, nil for ours
	Dir, File string
	Input     []string // FFmpeg's arguments to read the picture, at two frames a second, which a real LG plays
	Filters   string   // what's done to the picture, if anything
	Lasts     time.Duration
}

// piece is the most that's encoded. A longer clip repeats it, which takes a second instead of twenty for an hour.
const piece = 5 * time.Minute

// Make makes it. The picture is read and converted once: for each frame, a phone's photo took over ten seconds. Each
// frame has the same quality (-qp): by default, the picture only got sharp over the first ten or so.
func (c Clip) Make(ctx context.Context) error {
	first, lasts := c.File, min(c.Lasts, piece)
	if c.Lasts > piece {
		first = "piece-" + c.File
		defer os.Remove(filepath.Join(c.Dir, first))
	}
	seconds, frames := fmt.Sprint(lasts.Seconds()), fmt.Sprint(2*lasts.Seconds())
	err := c.run(ctx, slices.Concat([]string{"-filter_threads", "1"}, c.Input, Silence,
		[]string{"-t", seconds, "-map", "0:v:0", "-map", "1:a:0", "-sn", "-dn", "-map_metadata", "-1"}, SilenceCodec,
		[]string{"-vf", strings.TrimPrefix(c.Filters+",format=yuv420p,loop=loop=-1:size=1", ","),
			"-c:v", "libx264", "-preset", "ultrafast", "-qp", "18", "-g", frames, "-color_range", "tv", "-pix_fmt", "yuv420p",
			"-threads", "1", "-movflags", "+faststart", first}))
	if err != nil || first == c.File {
		return err
	}
	return c.run(ctx, []string{"-stream_loop", "-1", "-i", first, "-t", fmt.Sprint(c.Lasts.Seconds()), "-c", "copy", "-movflags", "+faststart", c.File})
}

func (c Clip) run(ctx context.Context, args []string) error {
	cmd := exec.CommandContext(ctx, c.FFmpeg, append([]string{"-y", "-nostdin", "-v", "error"}, args...)...)
	cmd.Dir, cmd.Env = c.Dir, c.Env
	cmd.WaitDelay = time.Second
	return cmd.Run()
}
