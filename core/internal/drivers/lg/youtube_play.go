package lg

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/runtime"
	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

// ---------- rimokon youtube: a video on the TV, and seeing that it plays ----------

// playWait is how long the video has to start once the TV is on. Until there was a link to the app,
// unknownWait is how long YouTube may not know it (it may still be starting), and unreachedWait how
// long YouTube may not answer this computer. relinkWait is the pause before another link, and lookWait
// the one before each look at the TV (the tests shorten them).
var (
	playWait      = 90 * time.Second
	unknownWait   = 30 * time.Second
	unreachedWait = 15 * time.Second
	relinkWait    = 2 * time.Second
	lookWait      = 10 * time.Second
)

// Why a video didn't start.
var (
	errYTNotStarted = youtubeError{"the TV's YouTube app didn't start the video; if it asks who's watching, " +
		"pick an account and try again"}
	errYTUnknown = youtubeError{"YouTube doesn't find the TV's app; is the TV online?"}
	errYTOff     = youtubeError{"the TV stopped answering before the video started; is it on?"}
	errYTClosed  = youtubeError{"YouTube was closed on the TV before the video started"}
	errYTLeft    = youtubeError{"you left YouTube on the TV, so the video wasn't sent again"}
	errYTAnother = youtubeError{"YouTube on the TV was asked for something else meanwhile"}
)

// PlayYouTube plays a YouTube video (a link, or its id) in the TV's YouTube app, as a
// phone's cast button does: DIAL starts the app and names its screen, and YouTube's
// lounge tells it what to play. A TV that's off is woken first. It ends once the app says
// that the video plays, or by youtube.Most.
func (d *Driver) PlayYouTube(ctx context.Context, link string, say func(string)) error {
	vid, err := youtube.ParseID(link)
	if err != nil {
		return err
	}
	in, cancel := context.WithTimeout(ctx, youtube.Most)
	defer cancel()
	err = d.playYouTube(in, vid, youtube.Start(link), say)
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return errYTNotStarted
	}
	return err
}

// playYouTube is PlayYouTube for a video's id. What was on screen is noted for rimokon close
// before the wait, so a caller that gives up on it can't lose it.
func (d *Driver) playYouTube(ctx context.Context, vid string, start int, say func(string)) error {
	host, err := d.conf.findHost()
	if err != nil {
		return err
	}
	turn := takeYoutubeTurn(host)
	before, err := d.awaitYoutubeTV(ctx, host, true, say)
	if err != nil {
		return err
	}
	noteLaunch(d.conf, youtubeApp, before)
	w := youtubeWait{d: d, host: host, say: say, turn: turn}
	return w.play(ctx, vid, start)
}

// youtubeWait is a video on its way to the TV's YouTube app. Just after it starts, or while it asks
// who's watching, the app doesn't play it, or doesn't say so. The people there choose an account, and
// Rimokon presses no key for them (#152), unless the TV's youtube_account says which
// (youtube_account.go). It says that it waits, and tells the app again until the video plays, as long as
// there's still someone to tell.
type youtubeWait struct {
	d    *Driver
	host string
	say  func(string)
	turn youtubeTurn

	looked   bool         // whether the TV asks who's watching, for its youtube_account
	theirs   accountError // why an account is theirs to choose all the same
	said     bool         // that it waits
	tried    time.Time    // the first link to the app
	linked   bool         // there was one
	unlinked error        // why the last wasn't made
	shown    bool         // YouTube was on the screen
	missed   error        // why there was nobody to tell, at the last look
}

// play has the app play vid from start (seconds), and ends once it does, or says why it didn't.
func (w *youtubeWait) play(ctx context.Context, vid string, start int) error {
	wait, cancel := context.WithTimeout(ctx, youtube.Paced(playWait))
	defer cancel()
	err := w.tellUntil(wait, vid, start)
	switch {
	case err == nil || wait.Err() == nil:
		return err
	case ctx.Err() != nil:
		return ctx.Err()
	case w.missed != nil:
		return w.missed
	case w.unlinked != nil:
		return w.unlinked
	}
	return errYTNotStarted
}

// tellUntil goes on until the app plays the video (nil), there's no use in it any more (why), or ctx
// ends.
func (w *youtubeWait) tellUntil(ctx context.Context, vid string, start int) error {
	for {
		screen, err := youtubeScreen(ctx, w.host, ytDialWait())
		if err != nil && !w.linked {
			return err
		}
		if err == nil { // else a TV that stumbles, or the end of ctx
			if played, err := w.tell(ctx, screen, vid, start); played || err != nil {
				return err
			}
		}
		if err := w.pause(ctx); err != nil {
			return err
		}
	}
}

// tell links to the app on screen and tells it what to play, again and again: true once it plays.
// false without an error is a link that wasn't made, or ended: link again.
func (w *youtubeWait) tell(ctx context.Context, screen, vid string, start int) (bool, error) {
	if w.tried.IsZero() {
		w.tried = time.Now()
	}
	q, opening, err := youtube.Bind(ctx, screen, "lgtv", "que,dsdtr,atp", "")
	switch {
	case ctx.Err() != nil:
		return false, ctx.Err()
	case w.turn.passed():
		return false, errYTAnother
	case err != nil:
		most, why := linkError(err)
		if w.unlinked = why; !w.linked && time.Since(w.tried) > youtube.Paced(most) {
			return false, why
		}
		return false, nil
	}
	w.linked, w.unlinked = true, nil
	app := youtube.NewLink(q, opening)
	if w.chooseAccount(ctx, app, justLaunched(w.host)); w.turn.passed() { // it may have taken a while
		return false, errYTAnother
	}
	link, end := context.WithCancelCause(ctx)
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		w.watch(link, end)
	}()
	played, err := youtube.PlayOn(link, app, vid, start, w.again)
	end(nil)
	<-watched
	var why youtubeError
	if played || !errors.As(err, &why) && !errors.As(context.Cause(link), &why) {
		return played, nil
	}
	return false, why
}

// again comes before the app is told once more, which must not replace what was asked for since.
func (w *youtubeWait) again() error {
	if w.turn.passed() {
		return errYTAnother
	}
	if !w.said {
		w.waits()
	}
	return nil
}

// waits says that the video waits, and why no account was chosen for the people at the TV if the TV's settings
// name one.
func (w *youtubeWait) waits() {
	w.said = true
	if w.theirs != "" {
		logAccount("WARN", string(w.theirs), "")
		w.say(string(w.theirs) + "; " + youtube.Waiting)
		return
	}
	w.say(youtube.Waiting)
}

// watch looks at the TV now and then while the app is linked to, and ends the link with why once
// there's nobody to tell. What the app says is read meanwhile: a video that starts during a slow look
// isn't told again, which would start it over.
func (w *youtubeWait) watch(link context.Context, end context.CancelCauseFunc) {
	for sleepCtx(link, youtube.Paced(lookWait)) == nil {
		if err := w.look(link); err != nil {
			end(err)
			return
		}
		w.notice(link)
	}
}

// pause comes before another link. An app that was linked to and isn't there isn't started again
// until a second look: the viewer may have closed it.
func (w *youtubeWait) pause(ctx context.Context) error {
	for {
		if err := sleepCtx(ctx, youtube.Paced(relinkWait)); err != nil {
			return err
		}
		if !w.linked {
			return nil
		}
		if err := w.look(ctx); err != nil || w.missed == nil {
			return err
		}
	}
}

// look sees whether there's still a YouTube on the TV to tell. One look may be wrong (a TV that's on
// stumbles now and then, #148): what's missing twice in a row is the end.
func (w *youtubeWait) look(ctx context.Context) error {
	missed := w.missing(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	before := w.missed
	if w.missed = missed; missed != nil && missed == before {
		return missed
	}
	return nil
}

// missing is why there's nobody to tell: the TV doesn't answer, or YouTube isn't on it any more, or
// not on its screen. nil is also a TV that doesn't say what's on its screen.
func (w *youtubeWait) missing(ctx context.Context) error {
	state, _, err := dialYoutubeContext(ctx, w.host, 5*time.Second)
	if err != nil {
		if on, _ := w.d.youtubeTVOn(ctx, w.host, false); on {
			return nil
		}
		return errYTOff
	}
	if state == "stopped" {
		return errYTClosed
	}
	switch app := peekApp(ctx, w.d.conf, w.host); {
	case app == youtubeApp:
		w.shown = true
	case app != "" && app != homeApp && w.shown: // (the home screen may lie over it)
		return errYTLeft
	}
	return nil
}

// linkError is why the app wasn't linked to, for a person, and how long that may last: YouTube answers
// without the TV's app, or can't be reached from this computer.
func linkError(err error) (most time.Duration, why error) {
	var missing youtube.KeyError
	if errors.As(err, &missing) {
		return unknownWait, errYTUnknown
	}
	return unreachedWait, youtubeError{fmt.Sprintf("can't reach YouTube to tell the TV what to play (%v); is this computer online?", err)}
}

// youtubeTurn is the last video or search that was asked for on a TV, by any Rimokon on this computer: in
// the terminal, on the phone page, by an agent. While the TV asks who's watching several videos may wait,
// each telling the app its own again and again. An older one gives way to the last. The note of that stays
// when its command has ended, as the older one may look only then, and would put its video over it.
type youtubeTurn struct{ note, id string }

// takeYoutubeTurn is the turn of what's asked for now. Without a folder for the note it has nobody to
// give way to.
func takeYoutubeTurn(host string) youtubeTurn {
	dir, err := runtime.Dir("rimokon-lg")
	if err != nil {
		return youtubeTurn{}
	}
	t := youtubeTurn{note: filepath.Join(dir, fmt.Sprintf("youtube-%x", sha256.Sum256([]byte(host)))), id: youtube.UUID4()}
	f, err := os.CreateTemp(dir, ".youtube-")
	if err != nil {
		return youtubeTurn{}
	}
	_, err = f.WriteString(t.id)
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(f.Name(), t.note)
	}
	if err != nil {
		os.Remove(f.Name())
		return youtubeTurn{}
	}
	return t
}

// passed says whether something else was asked for since.
func (t youtubeTurn) passed() bool {
	if t.note == "" {
		return false
	}
	id, err := os.ReadFile(t.note)
	return err == nil && string(id) != t.id
}
