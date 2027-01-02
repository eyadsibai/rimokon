package caster

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
)

// What a DLNA TV is given by a message, a test pattern or a presented page: a clip of our own, shown by a command
// that waits for it, not by the service.

// clipTries is how many times a TV is offered a clip that it refuses, clipGap apart. A real LG refused one just
// after it had stopped the one before, and took many others the same way (2027-01-02).
const (
	clipTries = 3
	clipGap   = 700 * time.Millisecond
)

// giveClip has give offer a TV a clip. free is asked before it's offered again: an error is that somebody else's
// video is on it now, which is left alone.
func giveClip(ctx context.Context, give, free func(context.Context) error) error {
	for try := 1; ; try++ {
		asked := time.Now()
		err := give(ctx)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		why := dlna.Why(err)
		logAnswer(clipLog(), "Load", why, asked)
		if try == clipTries || !dlna.Answered(err) {
			return &notTaken{why}
		}
		if !pause(ctx, clipGap) {
			return ctx.Err()
		}
		if err := free(ctx); err != nil {
			return err
		}
	}
}

// playClip has a TV play the clip that it took. Its answer is only for the log, as an LG may answer an error and
// play (dlna.Player.Play): the caller looks at what it does then.
func playClip(ctx context.Context, p *dlna.Player) error {
	asked, why := time.Now(), ""
	if err := p.Play(ctx, 60*time.Second); err != nil {
		why = dlna.Why(err)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	logAnswer(clipLog(), "Play", why, asked)
	return nil
}

// logLoad has the log say what a Cast device answered to the load of a clip, which has it play too.
func logLoad(asked time.Time, err error) {
	why := ""
	if err != nil {
		why = withoutLinks(err.Error())
	}
	logAnswer(clipLog(), "Load", why, asked)
}

// refusedWith is what a TV answered as it refused a clip, to end a message with: "" when that isn't known.
func refusedWith(err error) string {
	var not *notTaken
	if errors.As(err, &not) {
		return " (" + not.why + ")"
	}
	return ""
}

// clipLog writes in the caster's own log, with CAST_DEBUG (nil without), as the service does of its videos.
func clipLog() func(level, line string) {
	if os.Getenv("CAST_DEBUG") != "1" {
		return nil
	}
	return func(_, line string) {
		if os.MkdirAll(stateDir(), 0o700) != nil {
			return
		}
		log, err := os.OpenFile(filepath.Join(stateDir(), "daemon.log"), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
		if err != nil {
			return
		}
		defer log.Close()
		(&serviceLog{w: log}).own(line)
	}
}
