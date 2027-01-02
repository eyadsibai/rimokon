package caster

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
)

// What a DLNA TV is given by a message, a test pattern or a presented page: a clip of our own, shown by a command
// that waits for it, not by the service.

// clipSlow is how long a TV may hold its answer to Play while it doesn't play, until it's given the clip once more.
// A real LG answered within 6 s whenever it played, or played by then and held the answer for over 28 s more; twice it
// held it for 30 s, answered an error, and never played (2027-01-02).
var clipSlow = 8 * time.Second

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
		rimokonlog.LogSafe("cast", "WARN", "the TV refused the clip ("+why+"); giving it once more", "")
		if !pause(ctx, clipGap) {
			return ctx.Err()
		}
		if err := free(ctx); err != nil {
			return err
		}
	}
}

// clipStart is a clip that a TV was told to play. It's not waited for the answer, which says little: an LG may hold it
// for half a minute while it plays, or answer an error and play (dlna.Player.Play). What the TV does is looked at.
type clipStart struct {
	said  atomic.Pointer[toPlay]
	asked time.Time
	twice bool // it was given to the TV once more
}

// play tells the TV to play it. The log has the answer, with RIMOKON_CAST_DEBUG.
func (c *clipStart) play(ctx context.Context, p *dlna.Player) {
	waits, asked, log := &toPlay{none: true}, time.Now(), clipLog()
	c.said.Store(waits)
	c.asked = asked
	ctx = context.WithoutCancel(ctx) // whoever asked for the clip may be done before it's answered
	go func() {
		why := ""
		err := p.Play(ctx, 60*time.Second)
		if err != nil {
			why = dlna.Why(err)
		}
		if err == nil || dlna.Answered(err) {
			c.said.CompareAndSwap(waits, &toPlay{why: why}) // unless it has been told again since
		}
		logAnswer(log, "Play", why, asked)
	}()
}

// hangs is whether a TV that doesn't play yet is to have the clip once more.
func (c *clipStart) hangs() bool {
	said := c.said.Load()
	return said != nil && said.none && !c.twice && time.Since(c.asked) >= clipSlow
}

// onceMore has give hand it to the TV for the second and last time.
func (c *clipStart) onceMore(ctx context.Context, give func(context.Context) error) (bool, error) {
	c.twice = true
	rimokonlog.LogSafe("cast", "WARN", "the TV doesn't play the clip, and hasn't answered Play; giving it once more", "")
	return true, give(ctx)
}

// told ends the words for a clip that didn't start with what the TV answered to Play.
func (c *clipStart) told() string {
	if said := c.said.Load(); said != nil {
		return said.told()
	}
	return ""
}

// untilPlays waits until a TV plays the clip it was given, by what look says of it. again gives it the clip once more
// if its start hangs, and says so.
func untilPlays(ctx context.Context, lg bool, look func(context.Context) (photoState, error), again func(context.Context) (bool, error)) error {
	watch, start := clockWatch{}, time.Now()
	for {
		st, err := look(ctx)
		if err != nil {
			return err
		}
		now := time.Now()
		if watch.news(looked{state: st.state}, st.position, st.known, lg, now, now.Sub(start).Seconds()) {
			return nil
		}
		watch.observe(st.position, now)
		anew, err := again(ctx)
		if err != nil {
			return err
		}
		if anew {
			watch, start = clockWatch{}, time.Now()
		}
		if !pause(ctx, 250*time.Millisecond) {
			return ctx.Err()
		}
	}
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

// clipLog writes in the caster's own log, with RIMOKON_CAST_DEBUG (nil without), as the service does of its videos.
func clipLog() func(level, line string) {
	if os.Getenv("RIMOKON_CAST_DEBUG") != "1" {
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
