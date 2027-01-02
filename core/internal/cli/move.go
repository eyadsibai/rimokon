package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/caster"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	rundir "github.com/eyadsibai/rimokon/core/internal/shared/runtime"
)

const moveUsage = `usage: rimokon -t =FROM move =TO [--off]
Go on watching on another TV: what Rimokon casts, with its queue, a video in
the TV's YouTube app, a film in its Plex app, or another app.
Use exact saved names. The second TV must be on and idle. The first keeps
playing until the second one plays. --off then turns the first one off.
A film in Plex is paused first. It goes on at that second in the other TV's
Plex app, once each of them is known: rimokon plex bind TV. With only the
first one known, Rimokon casts the film to the other TV from its server.
What's in another app goes on from the app's own list there.
An HDMI input or a TV channel can't be moved.
`

func (b *rimokon) movePlayback(ctx context.Context, args []string) int {
	if len(args) == 1 && helpFlag(args) != "" {
		fmt.Fprint(b.stdout, moveUsage)
		return 0
	}
	off := false
	if i := slices.Index(args, "--off"); i >= 0 {
		off, args = true, slices.Delete(slices.Clone(args), i, i+1)
	}
	if len(args) != 1 || !b.explicitTVSet || b.explicitSpSet || !strings.HasPrefix(b.explicitTV, "=") || !strings.HasPrefix(args[0], "=") {
		return b.die(strings.TrimSpace(moveUsage))
	}
	from, to := b.explicitTV[1:], args[0][1:]
	if !config.IsName(from) || !config.IsName(to) || from == to {
		return b.die("move needs two different TVs by their exact saved names")
	}
	// A second move can also see an idle destination while the first
	// waits for an app or an ad. Claim both names without waiting: a
	// delayed command could move something else after the first finishes.
	dir, err := rundir.Dir("cast")
	if err != nil {
		return b.failed(err)
	}
	for _, tv := range []string{from, to} {
		release, err := rundir.LockContext(ctx, filepath.Join(dir, "move-"+tv+".lock"), 0)
		if errors.Is(err, rundir.ErrBusy) {
			return b.die("another move is in progress on " + tv)
		}
		if err != nil {
			return b.failed(err)
		}
		defer release()
	}
	var source *movePair
	if off {
		if source, err = b.offSource(from); err != nil {
			return b.failed(err)
		}
	}
	fmt.Fprintf(b.stdout, "Moving playback from %s to %s…\n", from, to)
	return b.stoppablyThen(ctx, holdForCleanUp, func(ctx context.Context) int {
		for _, name := range []string{from, to} {
			if p, err := caster.ControlPresentation(ctx, "status"); err == nil && slices.Contains(p.TVs, name) {
				return b.die(name + " shows a presentation; end it with: rimokon present stop")
			}
		}
		var note string
		var err error
		if on, inApp := caster.On(from); on && !inApp {
			if note, err = caster.MovePlayback(ctx, from, to); err == nil && off {
				note, err = source.movedCast(ctx, note)
			}
		} else {
			note, err = b.moveApp(ctx, from, to, off)
		}
		switch {
		case err != nil && ctx.Err() != nil && errors.Is(err, ctx.Err()):
			return 1 // how it ends says that it was stopped
		case err != nil:
			return b.failed(err)
		}
		fmt.Fprintln(b.stdout, note)
		return 0
	})
}
