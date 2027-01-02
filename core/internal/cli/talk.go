package cli

import (
	"context"
	"fmt"
	"os"
	"syscall"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/microphone"
	"github.com/eyadsibai/rimokon/core/internal/shared/term"
)

// talk is rimokon voice: the TV listens to what's said to this computer until Enter, or for half a minute at most
// (#188). A terminal can't tell when a key is let go, unless it's asked to and can (rimokon remote).
func (c *command) talk(ctx context.Context, args []string) int {
	t, ok := c.drv.(device.Talker)
	if !ok {
		return c.say(device.Unsupported("listen to what you say"))
	}
	if len(args) > 0 {
		c.usage(c.voice().usage("voice"))
		return 2
	}
	if w, ok := c.drv.(device.Prompter); ok {
		w.PromptTo(c.stderr)
	}
	// The TV is told that it's over, and the microphone let go, before a signal ends it
	ctx, catching := untilSignalWithCleanUp(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer catching.stop()
	done, typed := make(chan struct{}), onTerminal(os.Stdin)
	if typed {
		defer onEnter(func() { close(done) })()
	}
	isDone := func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	}
	err := microphone.Talk(ctx, t, done, func() {
		switch {
		case !typed:
			fmt.Fprintln(c.stdout, "The TV is listening, for half a minute at most.")
		case !isDone():
			fmt.Fprintln(c.stdout, "The TV is listening. Press Enter when you're done.")
		}
	})
	catching.last()
	switch {
	case ctx.Err() != nil:
		return c.stopped(ctx)
	case err != nil:
		return c.say(err)
	case typed && !isDone(): // it was too long, or the TV has heard enough
		fmt.Fprintln(c.stdout, "The TV has stopped listening.")
	}
	return 0
}

// onEnter calls then once Enter is pressed, or the input ends, unless release is called before.
func onEnter(then func()) (release func()) {
	in, release := term.Interruptible(os.Stdin)
	go func() {
		for b := []byte{0}; ; {
			n, err := in.Read(b)
			if err == os.ErrClosed {
				return
			}
			if n == 0 || err != nil || b[0] == '\n' {
				then()
				return
			}
		}
	}()
	return release
}
