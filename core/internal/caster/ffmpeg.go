package caster

import (
	"cmp"
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/demomode"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// converting counts the conversions that run: a service that ends waits for theirs to.
var converting atomic.Int32

// run converts the video into w, with ffmpeg in this environment (ffmpegEnv), on the CPU when the
// graphics card's encoder refuses it.
func (c *Conversion) run(ctx context.Context, env []string, w io.Writer, at float64, log func(level, line string)) (wrote int64, err error) {
	if demomode.Active() != nil {
		return 0, demomode.ErrOutside
	}
	converting.Add(1)
	defer converting.Add(-1)
	wrote, err = c.stream(ctx, env, w, at, false, log)
	var failed *exec.ExitError
	if wrote == 0 && c.Fallback != nil && errors.As(err, &failed) { // before anything came out of it
		log("WARN", "hardware encode produced no output; falling back to libx264")
		if c.warnOnFallback {
			log("WARN", noToneMap)
		}
		wrote, err = c.stream(ctx, env, w, at, true, log)
	}
	return wrote, err
}

// stream runs ffmpeg once, its output going to w, and says how much it wrote. There's no error
// when ffmpeg got to the end of the video. Stopped by ctx, by w failing (errHungUp) or by a WAV
// stream that's full (errCut), ffmpeg is killed, and it has gone when this returns.
func (c *Conversion) stream(ctx context.Context, env []string, w io.Writer, at float64, onCPU bool, log func(level, line string)) (wrote int64, err error) {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	cmd := exec.CommandContext(ctx, cmp.Or(c.Program, "ffmpeg"), c.Args(at, onCPU)...)
	cmd.Env, cmd.WaitDelay = env, time.Second
	said := &tail{}
	cmd.Stderr = said
	if c.Mac != nil {
		cmd.Stdin = c.Mac.open(ctx, log)
	}
	if c.WAV {
		w = c.wavFrom(at, w)
	}
	made, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		log("WARN", "ffmpeg can't run")
		return 0, err
	}
	chunk := make([]byte, 1<<16)
	for {
		n, rerr := made.Read(chunk)
		if n > 0 {
			m, werr := w.Write(chunk[:n])
			wrote += int64(m)
			if werr != nil {
				if werr != errCut {
					werr = errHungUp
				}
				stop(werr)
				break
			}
		}
		if rerr != nil {
			break
		}
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return wrote, context.Cause(ctx)
	}
	if errors.Is(err, exec.ErrWaitDelay) { // it ended well; a child of its own hadn't
		err = nil
	}
	if line := said.line(); err != nil && line != "" {
		log("", "ffmpeg: "+withoutLinks(line)) // the relay's address has its key in it
	}
	return wrote, err
}

// tail keeps the end of what's written to it: ffmpeg says last why it failed, and can say a
// great deal before.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	t.buf = t.buf[max(0, len(t.buf)-1<<16):]
	return len(p), nil
}

// line is the last one that says something.
func (t *tail) line() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	lines := strings.Split(textfmt.Strip(textfmt.DecodeIgnore(t.buf)), "\n")
	return textfmt.Strip(lines[len(lines)-1])
}
