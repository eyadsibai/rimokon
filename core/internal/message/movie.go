package message

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/still"
)

// Movie makes the silent clip of a message that's shown for so long. It plays for a minute more, for a TV that
// starts late. It uses only fixed names in a private session directory.
func Movie(ctx context.Context, dir string, opts Options, shown time.Duration) (string, error) {
	frame := filepath.Join(dir, "picture.png")
	if err := Save(ctx, opts, frame); err != nil {
		return "", err
	}
	defer os.Remove(frame)
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	ffmpeg, err := FFmpeg(ctx)
	if err != nil {
		return "", errors.New("the message video needs FFmpeg")
	}
	clip := still.Clip{FFmpeg: ffmpeg, Env: withoutReport(), Dir: dir, File: "message.mp4", Lasts: shown + time.Minute,
		Input: []string{"-threads", "1", "-framerate", "2", "-i", "picture.png"}}
	if err := clip.Make(ctx); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("couldn't make the message video with FFmpeg; check that libx264 is installed")
	}
	return filepath.Join(dir, "message.mp4"), nil
}
