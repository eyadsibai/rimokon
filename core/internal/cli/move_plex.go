package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/caster"
	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/library"
	"github.com/eyadsibai/rimokon/core/internal/shared/plex"
)

// A move of what Plex plays. The film goes on at the same second in the second TV's Plex app, when Rimokon knows the app on both
// TVs (rimokon plex bind). When the second one's can't be told to play, Rimokon casts the film there from its server. When it
// isn't known what plays, Rimokon opens the app, and says that it does no more.

// Waits of a move with Plex (vars for the tests).
var (
	plexPauses = 8 * time.Second  // for the first TV to say that it's paused
	plexStarts = 25 * time.Second // for the film to play on the second
	plexCasts  = 75 * time.Second // the same for a cast, which may have to convert it
	plexBack   = 6 * time.Second  // for the first TV to play again after that failed
	plexLook   = 300 * time.Millisecond
)

// plexNear is how close to its place the film must start on the second TV.
const plexNear = time.Second

// plexMove is a film on its way from one TV's Plex app.
type plexMove struct {
	*movePair
	b      *beam
	app    *plex.Remote // the first TV's
	server *library.Server
	film   library.Row
	was    plex.Now      // what played when it was asked first
	at     time.Duration // where the first TV was paused
	paused bool          // by this move, or it was told so at least
	holds  bool          // it said that it's paused
	broke  bool          // the second TV's app says that it couldn't play what it had before
}

// errStays is why what plays can't go on on the second TV, as the end of a sentence. Nothing was done to either TV.
type errStays struct {
	error
	plays bool // something does play in the first TV's Plex app
}

func (e errStays) Unwrap() error { return e.error }

// movePlex moves what the first TV's Plex app plays, and where that can't be done, the app alone.
func (b *beam) movePlex(ctx context.Context, m *movePair, s device.Session, app movedApp, off bool) (string, error) {
	said, err := b.moveFilm(ctx, m, app, off)
	if why := (errStays{}); errors.As(err, &why) {
		app.only = why.Error()
		return m.app(ctx, s, app, off)
	}
	return said, err
}

// moveUnseen moves what's on a TV that can't say what's on its screen: the film in its Plex app, when that was tied to it, or else
// the video in its YouTube app.
func (b *beam) moveUnseen(ctx context.Context, m *movePair, off bool) (said string, err error) {
	from, why := m.from.tv, errStays{}
	if p, _ := plex.Bound(from); p != nil {
		app := movedApp{name: "Plex", known: apps.Find("Plex")}
		if said, err = b.moveFilm(ctx, m, app, off); !errors.As(err, &why) {
			return said, err
		}
		if why.plays {
			b.logErr = library.LogText(why)
			return "", fmt.Errorf("what Plex plays on %s can't be moved: %w", from, why)
		}
	}
	if f, ok := m.from.drv.(device.YouTubeFollower); ok {
		said, err = m.youtube(ctx, f, off)
	} else {
		err = fmt.Errorf("Rimokon casts nothing to %s, and that TV can't say what's on its screen", from)
	}
	if err != nil && why.error != nil && ctx.Err() == nil {
		err = fmt.Errorf("%w. Its Plex app has no film to move either: %w", err, why)
		b.logErr = library.LogText(err)
	}
	return said, err
}

// moveFilm moves the film that the first TV's Plex app plays: to the app on the second one, or as a cast.
func (b *beam) moveFilm(ctx context.Context, m *movePair, app movedApp, off bool) (said string, err error) {
	defer func() {
		if why := (errStays{}); err != nil && ctx.Err() == nil && !errors.As(err, &why) {
			b.logErr = cmp.Or(b.logErr, library.LogText(err))
		}
	}()
	f, a, err := b.plexPlays(ctx, m)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", errStays{err, f != nil}
	}
	if err := m.free(ctx); err != nil {
		return "", err
	}
	to, why := f.there(ctx, a, app)
	var taken errTaken
	switch {
	case ctx.Err() != nil:
		return "", ctx.Err()
	case errors.As(why, &taken):
		return "", why
	case to != nil:
		return f.inApp(ctx, to, off)
	}
	if tv := m.to.saved(); takesVideo(tv) {
		return f.cast(ctx, tv, why, off)
	}
	return "", errStays{fmt.Errorf("%w, and that TV takes no video from Rimokon", why), true}
}

// plexPlays is the film that the first TV's Plex app says it plays. The error is why that isn't known, as the end of a sentence:
// with a plexMove when something does play.
func (b *beam) plexPlays(ctx context.Context, m *movePair) (*plexMove, *plex.Account, error) {
	from := m.from.tv
	a, err := plex.Load()
	if err != nil {
		return nil, nil, errors.New("Rimokon isn't signed in to Plex (rimokon plex login)")
	}
	f := &plexMove{movePair: m, b: b}
	f.app, err = m.from.plexRemote(ctx, a, m.from.saved(), true)
	if err != nil {
		return nil, nil, fmt.Errorf("%s can't be asked what it plays: %w", from, err)
	}
	if f.app == nil {
		return nil, nil, fmt.Errorf("Rimokon doesn't know the Plex app on %s (rimokon plex bind %s)", from, from)
	}
	if f.was, err = f.app.Now(ctx); err != nil {
		return nil, nil, fmt.Errorf("%s didn't say what it plays: %w", from, err)
	}
	if f.was.Idle() {
		return nil, nil, fmt.Errorf("nothing plays in it on %s", from)
	}
	if f.was.Key == "" {
		return f, nil, fmt.Errorf("what %s plays isn't a film or an episode of a Plex server", from)
	}
	if f.server, err = m.from.plexServer(f.was.Server); err != nil {
		return f, nil, err
	}
	film, one, err := f.server.Film(ctx, f.was.Key)
	if err != nil {
		return f, nil, fmt.Errorf("the film's server doesn't answer: %w", err)
	}
	if !one {
		return f, nil, errors.New("the film is in several files, where a place in it isn't the same everywhere")
	}
	f.film = film
	return f, a, nil
}

// errTaken is a second TV that somebody else uses.
type errTaken struct{ error }

// there is the second TV's Plex app, open and with nothing on but the same film paused, as a move leaves it. The error is why it
// can't be told to play, as the end of a sentence, or that it's taken.
func (f *plexMove) there(ctx context.Context, a *plex.Account, app movedApp) (*plex.Remote, error) {
	name := f.to.tv
	if !device.About(f.to.kind).OpensApps {
		return nil, fmt.Errorf("Rimokon can't open apps on %s", name)
	}
	p, err := plex.Bound(name)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, fmt.Errorf("Rimokon doesn't know the Plex app on %s (rimokon plex bind %s)", name, name)
	}
	if p.Account != a.Whose() {
		return nil, fmt.Errorf("the Plex app on %s was tied to it with another account (rimokon plex bind %s)", name, name)
	}
	var to *plex.Remote
	front := f.showsPlex(ctx, app)
	if front {
		to, err = f.to.plexRemote(ctx, a, f.to.saved(), true)
	}
	if to == nil && ctx.Err() == nil { // it isn't open, or not the one on the screen
		if to, err = f.opensPlex(ctx, a, app); to == nil {
			return nil, fmt.Errorf("the Plex app on %s didn't answer: %w", name, err)
		}
	}
	if to == nil {
		return nil, ctx.Err()
	}
	if !to.Player.Does("playback") {
		return nil, fmt.Errorf("the Plex app on %s can't be told to play something", name)
	}
	now, err := to.Now(ctx)
	if err != nil {
		return nil, fmt.Errorf("the Plex app on %s didn't say what it plays: %w", name, err)
	}
	if left := now.State == "paused" && now.Same(f.was); !now.Idle() && !left {
		return nil, errTaken{fmt.Errorf("%s already has something on in Plex; stop it first", name)}
	}
	f.broke = now.State == "error"
	return to, nil
}

// showsPlex says whether Plex is on the second TV's screen; true as well for a TV that can't say.
func (f *plexMove) showsPlex(ctx context.Context, app movedApp) bool {
	if !device.About(f.to.kind).SaysApp {
		return true
	}
	s, err := f.to.session(ctx)
	if err != nil {
		return false
	}
	defer s.Close()
	fg, err := s.Foreground(ctx)
	return err == nil && app.is(fg.ID, f.to.kind)
}

// opensPlex opens Plex on the second TV, and waits until it answers there.
func (f *plexMove) opensPlex(ctx context.Context, a *plex.Account, app movedApp) (to *plex.Remote, err error) {
	id, err := f.appThere(ctx, app)
	if err != nil {
		return nil, err
	}
	if err := f.opens(ctx, app, id); err != nil {
		return nil, err
	}
	err = errors.New("it didn't open")
	wait(ctx, moveOpens, moveLook, func(look context.Context) bool {
		if !f.showsPlex(look, app) {
			return false
		}
		r, e := f.to.plexRemote(look, a, f.to.saved(), true)
		if r != nil {
			to, err = r, nil
		} else if e != nil && look.Err() == nil {
			err = e
		}
		return to != nil
	})
	return to, err
}

// wait looks every so often until something is so, for a while at most, and says whether it was.
func wait(ctx context.Context, most, every time.Duration, is func(context.Context) bool) bool {
	ctx, cancel := context.WithTimeout(ctx, most)
	defer cancel()
	for ctx.Err() == nil {
		if is(ctx) {
			return true
		}
		select {
		case <-ctx.Done():
		case <-time.After(every):
		}
	}
	return false
}

// pause pauses the first TV, and waits until it says so: where it says that it is then is the film's place.
func (f *plexMove) pause(ctx context.Context) error {
	from := f.from.tv
	now, err := f.app.Now(ctx)
	if err == nil && now.State == "buffering" {
		wait(ctx, plexPauses, plexLook, func(look context.Context) bool {
			if n, e := f.app.Now(look); e == nil {
				now = n
			}
			return now.State != "buffering"
		})
	}
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		return fmt.Errorf("%s didn't say what it plays now: %w", from, err)
	case !now.Same(f.was):
		return fmt.Errorf("%s went on to something else meanwhile, so nothing was moved", from)
	case now.State != "playing" && now.State != "paused":
		return fmt.Errorf("%s is still loading the film; try again when it plays", from)
	}
	f.from.pressed("PAUSE") // also when it's paused already: a call would have it play on
	if now.State == "paused" {
		f.at = now.At
		return nil
	}
	f.paused = true
	var unsure plex.Unsure
	if err := f.app.Pause(ctx); err != nil && !errors.As(err, &unsure) && ctx.Err() == nil {
		f.paused = false
		return fmt.Errorf("%s didn't pause, so nothing was moved: %w", from, err)
	}
	other := false
	is := wait(ctx, plexPauses, plexLook, func(look context.Context) bool {
		now, err := f.app.Now(look)
		if err != nil {
			return false
		}
		f.at, other = now.At, !now.Same(f.was)
		return now.State == "paused" || other
	})
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case other:
		f.paused = false
		return fmt.Errorf("%s went on to something else meanwhile, so nothing was moved", from)
	case !is:
		return fmt.Errorf("%s didn't say that it's paused, so nothing was moved", from)
	}
	f.holds = true
	return nil
}

// back has the first TV go on, if this move paused it and it's still at the same film. It says how that ended. One that was
// told to pause and hasn't yet may still do it: it's watched for a while.
func (f *plexMove) back(ctx context.Context) string {
	from := f.from.tv
	if !f.paused {
		return from + " is as it was"
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), plexBack)
	defer cancel()
	said, told, plays, other := false, false, false, false
	wait(ctx, plexBack, plexLook, func(look context.Context) bool {
		now, err := f.app.Now(look)
		if err != nil {
			return false
		}
		said, other = true, !now.Same(f.was)
		plays = !other && now.State == "playing"
		if now.State == "paused" && !other && !told { // only then: some apps have one button for both
			told = true
			f.app.Resume(look)
		}
		return other || plays && (told || f.holds)
	})
	switch {
	case plays:
		return from + " goes on"
	case other:
		return from + " went on to something else"
	case !said:
		return fmt.Sprintf("%s doesn't say how it is now. If the film is paused there, go on with: rimokon -t =%s play", from, from)
	}
	return fmt.Sprintf("%s is paused; to go on there: rimokon -t =%s play", from, from)
}

// inApp has the film go on in the second TV's Plex app, and the first TV go on when it doesn't.
func (f *plexMove) inApp(ctx context.Context, to *plex.Remote, off bool) (string, error) {
	queue, err := f.queue(ctx, to)
	if err != nil {
		return "", fmt.Errorf("%w, so nothing was moved", err)
	}
	if err := f.pause(ctx); err != nil {
		return "", f.failed(ctx, err)
	}
	switch err := f.plays(ctx, to, queue); {
	case err == nil:
		return f.moved(ctx, "", off)
	case errors.Is(err, errMaybe): // nothing more is told to either
		return "", fmt.Errorf("%w, so %s stays paused. To go on there: rimokon -t =%s play", err, f.from.tv, f.from.tv)
	default:
		var taken errTaken
		castable := !errors.As(err, &taken) && takesVideo(f.to.saved())
		if err = f.failed(ctx, err); castable && ctx.Err() == nil {
			err = fmt.Errorf("%w. To cast the film to %s instead: rimokon plex resume %s", err, f.to.tv, f.to.tv)
		}
		return "", err
	}
}

// queue is a list with the film alone in it, for an app that plays from one: made before anything is paused.
func (f *plexMove) queue(ctx context.Context, to *plex.Remote) (string, error) {
	if !to.Player.Does("playqueues") {
		return "", nil
	}
	queue, err := f.server.Queue(ctx, f.was.Key)
	if err != nil && ctx.Err() == nil {
		err = fmt.Errorf("the film's server made no list for %s to play (%w)", f.to.tv, err)
	}
	return queue, err
}

// errMaybe is a TV that was told to play, and may: it hasn't said anything since.
var errMaybe = errors.New("was told to play the film and hasn't answered since")

// plays has the second TV's Plex app play the film from its place. The error is why it doesn't, or errMaybe.
func (f *plexMove) plays(ctx context.Context, to *plex.Remote, queue string) error {
	name, sent := f.to.tv, time.Now()
	err := to.Play(ctx, plex.Film{Server: f.was.Server, Address: f.server.URL, Key: f.was.Key, Queue: queue, At: f.at})
	var unsure plex.Unsure
	if err != nil && !errors.As(err, &unsure) && ctx.Err() == nil {
		return fmt.Errorf("%s didn't take the film: %w", name, err)
	}
	last, plays := f.starts(ctx, to, sent)
	switch {
	case plays:
		return nil
	case last == nil && ctx.Err() == nil:
		return fmt.Errorf("%s %w", name, errMaybe)
	}
	err = fmt.Errorf("%s %s", name, f.undo(ctx, to, last))
	if last != nil && !last.Idle() && !last.Same(f.was) {
		err = errTaken{err}
	}
	return cmp.Or(ctx.Err(), err)
}

// moved is what's said once the film plays on the second TV.
func (f *plexMove) moved(ctx context.Context, more string, off bool) (string, error) {
	said, err := f.done(ctx, fmt.Sprintf("%s goes on at %s on %s%s", f.film.Label(), clock(int(f.at.Seconds())), f.to.tv, more), nil, off)
	if err != nil {
		f.b.logErr = "a film moved to another TV, and the first one didn't turn off" // (the log has no titles)
	}
	return said, err
}

// failed is a move that came to nothing, and how the first TV is after it.
func (f *plexMove) failed(ctx context.Context, why error) error {
	how := f.back(ctx)
	if ctx.Err() != nil {
		fmt.Fprintf(f.b.stderr, "Stopped; %s.\n", how)
		return ctx.Err()
	}
	return fmt.Errorf("%w; %s", why, how)
}

// starts waits until the second TV plays the film from its place, and its clock moves. An app that starts somewhere else is told
// the place once more. last is what it said last: nil when it hasn't answered since it was told.
func (f *plexMove) starts(ctx context.Context, to *plex.Remote, sent time.Time) (last *plex.Now, plays bool) {
	var before *plex.Now
	sought, failed := false, false
	near := func(n plex.Now) bool { return n.At >= f.at-plexNear && n.At <= f.at+time.Since(sent)+plexNear }
	plays = wait(ctx, plexStarts, plexLook, func(look context.Context) bool {
		now, err := to.Now(look)
		if err != nil {
			return false
		}
		moved := before != nil && now.At > before.At
		last, before = &now, nil
		f.broke = f.broke && now.State == "error" // it may still say so until it has loaded this one
		if now.State == "error" && !f.broke {
			failed = true
		}
		if !now.Same(f.was) || now.State != "playing" {
			return failed
		}
		if !near(now) {
			if !sought {
				sought = true
				to.SeekTo(look, f.at)
			}
			return false
		}
		before = last
		return moved
	})
	return last, plays && !failed
}

// undo ends what the second TV has of the film after it didn't start as it should, and says what was wrong with it. Something
// else that's on there is somebody else's.
func (f *plexMove) undo(ctx context.Context, to *plex.Remote, last *plex.Now) string {
	why := "didn't start the film"
	switch {
	case last == nil:
	case last.State == "error":
		why = "couldn't play the film"
	case last.Same(f.was):
		why = "didn't start the film at its place"
	case !last.Idle():
		return "plays something else now"
	}
	told := false
	ended := wait(context.WithoutCancel(ctx), plexBack, plexLook, func(look context.Context) bool {
		now, err := to.Now(look)
		if err != nil {
			return false
		}
		if over := !now.Same(f.was); over && (told || !now.Idle()) {
			return true
		}
		told = true // also when nothing plays yet: it may still be at loading it
		to.Stop(look)
		return false
	})
	if !ended {
		why += ", and may still have it on"
	}
	return why
}

// cast has Rimokon play the film on the second TV, from its server. why is what's wrong with the TV's own Plex app.
func (f *plexMove) cast(ctx context.Context, tv *config.Dict, why error, off bool) (string, error) {
	name := f.to.tv
	if now := caster.Now(); now.Busy() {
		casts := "something else" // what it casts to may have no name
		if len(now.TVs) > 0 {
			casts = "to " + strings.Join(now.TVs, ", ")
		}
		return "", fmt.Errorf("%w. Rimokon would cast the film to %s, but it casts %s now; stop that first", why, name, casts)
	}
	if err := f.pause(ctx); err != nil {
		return "", f.failed(ctx, err)
	}
	secs := int(f.at.Seconds())
	f.b.exportSelection(tv)
	code := f.b.casterWords(ctx, []string{"cast", "play", "--library", f.film.ID(), "--at", strconv.Itoa(secs)})
	var now caster.Doing
	plays := code == 0 && ctx.Err() == nil && wait(ctx, plexCasts, plexLook, func(context.Context) bool {
		now = caster.Now()
		return now.State != "preparing" && now.State != "starting"
	}) && now.State == "playing" && slices.Contains(now.TVs, name) && now.Source == f.film.Src()
	if !plays && (code == 0 || f.isCast()) {
		f.b.casterWords(context.WithoutCancel(ctx), []string{"cast", "stop"})
	}
	f.b.exportSelection(f.from.saved())
	if !plays {
		if ctx.Err() == nil && now.State == "error" {
			f.b.logErr = "the cast of a film from Plex failed"
			return "", f.failed(ctx, fmt.Errorf("the film couldn't be cast to %s: %s", name, now.Message))
		}
		return "", f.failed(ctx, fmt.Errorf("the film didn't start on %s", name))
	}
	return f.moved(ctx, ". Rimokon casts it there from its server: "+why.Error(), off)
}

// isCast says whether the cast's service has the film on: it may, when Ctrl-C came before it could say so.
func (f *plexMove) isCast() bool {
	now := caster.Now()
	return now.Busy() && now.Source == f.film.Src()
}
