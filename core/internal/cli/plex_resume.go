package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/exitcode"
	"github.com/eyadsibai/rimokon/core/internal/shared/library"
	"github.com/eyadsibai/rimokon/core/internal/shared/plex"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
	"github.com/eyadsibai/rimokon/core/internal/shared/term"
)

// What was being watched on Plex, and going on with it on a TV: rimokon plex continue and resume.

const (
	plexResumeUsage = "usage: rimokon plex resume [TV] [NUMBER|ID]   (see: rimokon plex continue)"
	plexShown       = 30 // of what was being watched
)

// plexBegun is what was being watched on the Plex servers that are set up, the last watched first.
func (b *rimokon) plexBegun(ctx context.Context) ([]library.Row, error) {
	libs := slices.DeleteFunc(library.AllFrom(b.settings), func(l library.Library) bool { return l.Kind != "plex" })
	if len(libs) == 0 {
		if _, err := plex.Load(); err == nil {
			return nil, errors.New("none of your Plex servers is set up here; see: rimokon plex servers")
		}
		return nil, errors.New("no Plex server is set up; sign in with: rimokon plex login")
	}
	rows, failed := b.askEach(ctx, "continue", libs, "", plexShown)
	if failed != nil && len(rows) == 0 {
		return nil, cmp.Or(ctx.Err(), errors.New("")) // said there
	}
	return rows, ctx.Err()
}

func (b *rimokon) plexContinue(ctx context.Context, args []string) error {
	asJSON := len(args) == 1 && args[0] == "--json"
	if len(args) > 0 && !asJSON {
		return exitcode.Wrong("usage: rimokon plex continue [--json]")
	}
	rows, err := b.plexBegun(ctx)
	if err != nil {
		return err
	}
	if asJSON {
		b.printRows(rows, true)
		return nil
	}
	b.printBegun(rows, true)
	if len(rows) > 0 {
		fmt.Fprintln(b.stdout, "Go on with one of them: rimokon plex resume [TV] NUMBER")
	}
	return nil
}

// plexResume goes on with one of them on a TV, at the second where it was stopped.
func (b *rimokon) plexResume(args []string) int {
	var tv *config.Dict
	var row library.Row
	if err := b.untilStopped(context.Background(), func(ctx context.Context) (err error) {
		tv, row, err = b.plexPicked(ctx, args)
		return err
	}); err != nil {
		return b.libraryEnd(err)
	}
	snapshot, err := config.ReadDispatchSettings()
	if err != nil {
		return b.failed(err)
	}
	b.exportSnapshot(snapshot.Environment, tv)
	at := "from its start"
	if row.Place() > 0 {
		at = "at " + clock(row.Place())
	}
	if !takesVideo(tv) {
		return b.plexOnlyOpens(tv, row, at)
	}
	fmt.Fprintf(b.stdout, "Going on with %s on %s, %s.\n", row.Label(), tv.Value("name"), at)
	return b.casterWords(context.Background(), []string{"cast", "play", "--library", row.ID(), "--at", strconv.Itoa(row.Place())})
}

func clock(secs int) string { return device.Clock(time.Duration(secs) * time.Second) }

// takesVideo says whether cast can send a video to a TV at all.
func takesVideo(tv *config.Dict) bool {
	kind := device.About(tv.Value("kind"))
	return !kind.ControlOnly && !kind.NoNetwork && !route.To(tv.Value("host"), tv.Value("remote")).Remote()
}

// plexOnlyOpens opens the Plex app on a TV that takes no video from cast, and says that it does no more.
func (b *rimokon) plexOnlyOpens(tv *config.Dict, row library.Row, at string) int {
	name := tv.Value("name")
	drv, err := device.Open(tvConfig(name, tv))
	if err != nil {
		return b.failed(err)
	}
	a := apps.Find("Plex")
	c := &command{rimokon: b, drv: drv, tv: name, kind: tv.Value("kind")}
	if kind := device.About(c.kind); !kind.OpensApps || len(a.IDs(c.kind)) == 0 && !kind.ListsApps {
		return b.die(fmt.Sprintf("%s can't play a video that Rimokon sends, and Rimokon can't open its Plex app; try another TV", name))
	}
	return b.stoppably(context.Background(), func(ctx context.Context) int {
		return c.openOnly(ctx, a, fmt.Sprintf("Only opened Plex on %s: that TV takes no video from Rimokon. Go on there with %s, %s.", name, row.Label(), at))
	})
}

// plexPicked is the TV and the video that the command means: it asks which video where there's somebody to ask.
func (b *rimokon) plexPicked(ctx context.Context, args []string) (tv *config.Dict, row library.Row, err error) {
	want, pick := "", ""
	for _, a := range args {
		_, err := strconv.Atoi(a)
		switch isPick := err == nil || strings.Contains(a, ":"); {
		case strings.HasPrefix(a, "-"), isPick && pick != "", !isPick && (want != "" || b.explicitTVSet):
			return nil, row, exitcode.Wrong(plexResumeUsage)
		case isPick:
			pick = a
		default:
			want = a
		}
	}
	if tv, err = config.ResolveTV(cmp.Or(want, b.wantTV), b.settings); err != nil {
		return nil, row, err
	}
	if tv == nil {
		return nil, row, errNoTV
	}
	_, e := term.Get(os.Stdin.Fd())
	asks := pick == "" && e == nil
	if pick == "" && !asks {
		return nil, row, exitcode.Wrong("say which one: rimokon plex resume %s NUMBER   (see: rimokon plex continue)", tv.Value("name"))
	}
	rows, err := b.plexBegun(ctx)
	if err != nil {
		return nil, row, err
	}
	if len(rows) == 0 {
		return nil, row, errors.New("nothing was begun on Plex that isn't finished; cast something else: rimokon library recent")
	}
	if asks {
		b.printBegun(rows, true)
		if pick, err = b.answer(ctx, "Which one? [1] ", false); err != nil {
			return nil, row, errCancelled
		}
		pick = cmp.Or(strings.TrimSpace(pick), "1")
	}
	n, err := strconv.Atoi(pick)
	if err != nil {
		n = 1 + slices.IndexFunc(rows, func(r library.Row) bool { return r.ID() == pick })
		if n == 0 {
			return nil, row, exitcode.Wrong("that isn't in the list of what you were watching (rimokon plex continue)")
		}
	}
	if n < 1 || n > len(rows) {
		return nil, row, exitcode.Wrong("the list has no number %d; see: rimokon plex continue", n)
	}
	return tv, rows[n-1], nil
}
