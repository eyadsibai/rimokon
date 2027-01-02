package lg

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/image"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

// ---------- youtube_account: the answer to YouTube's question of who's watching ----------
//
// The setting says which account to choose: 1 is the first from the left, "guest" the button under them. It's done
// before the video is told, as one was once heard behind the question (#149), and a key is pressed only right after
// twice: two screenshots in a row have the question for certain (youtube_question.go), and between them YouTube
// said that it plays nothing, and the TV didn't say otherwise (nothingPlays, #152). In a video the same keys would
// wind it and pause it. Whenever something is in doubt no more keys are pressed, and the people at the TV choose, as
// they do without the setting.

// How long things may take on the TV (the tests shorten them).
var (
	askLoads   = 5 * time.Second        // a YouTube that was just started may ask so much later,
	askAppears = 2 * time.Second        // and one that was there already
	askEvery   = 300 * time.Millisecond // between two looks
	// A real LG had the ring on its new place within a second. Where the sign changes, to YouTube Kids', it's later
	keyShows = 4 * time.Second
	// A screenshot that took longer may show what's gone by now. A real LG took 0.6 s for one, and 9.6 s when it was busy
	lookFresh = 3 * time.Second
	// One that takes longer isn't waited for, as the video waits meanwhile
	lookMost = 5 * time.Second
	// For a connection to the TV, when it has YouTube on already: the video waits meanwhile
	askOpens = 10 * time.Second
	// All of it, another command's turn before it included: after that there's still time for the people there to choose
	askMost = 45 * time.Second
)

// accountError is why no account was chosen, for a person: what it's put in front of says that the video waits.
type accountError string

func (e accountError) Error() string { return string(e) }

const (
	errAccountPlays    = accountError("something plays on the TV already, so no account was chosen")
	errAccountSilent   = accountError("the TV didn't say whether something plays, so no account was chosen")
	errAccountOdd      = accountError("YouTube on the TV didn't do what was expected, so no account was chosen")
	errAccountStill    = accountError("YouTube on the TV still asks who's watching, although OK was pressed")
	errAccountUnseen   = accountError("the TV gives no screenshot, so Rimokon can't choose an account")
	errAccountSaver    = accountError("the TV's screen saver is on, so no account was chosen")
	errAccountKeys     = accountError("the TV refuses keys from this computer, so no account was chosen")
	errAccountSlow     = accountError("the TV took too long, so no account was chosen")
	errAccountUnpaired = accountError("youtube_account needs this computer paired with the TV (rimokon pair)")
)

// errNotAsked is a TV that doesn't ask, or doesn't any more. One that asks in another way looks the same.
var errNotAsked = errors.New("YouTube on the TV doesn't ask who's watching, or not in the way that Rimokon knows")

// chooser is one go at the question on a TV.
type chooser struct {
	tv      *session
	link    *youtube.Link // to the app, which is heard meanwhile
	account string        // the setting
	passed  func() bool   // something else was asked for since

	asked bool // it was there
}

// nothingPlays is nil when it's sure that nothing plays: YouTube on the TV says so, asked now, and a TV that can say
// it doesn't say otherwise. This is the only place that says so (#152).
func (a *chooser) nothingPlays(ctx context.Context) error {
	plays, err := a.link.Plays(ctx)
	if err == nil && !plays {
		plays, err = a.tvPlays(ctx)
	}
	switch {
	case errors.Is(err, youtube.ErrSilent) || errors.Is(err, errNoAnswer):
		return errAccountSilent
	case err != nil:
		return err
	case plays:
		return errAccountPlays
	}
	return nil
}

// whatPlays has the TV say what the app on its screen plays, from webOS 7 on. LG doesn't document it. In
// https://community.openhab.org/t/160043 an LG said starting, loaded, playing and paused while a film was on, and had
// no app in its list for none. Older ones answered 404. Home Assistant goes by it too, and takes unloaded for idle.
const whatPlays = "ssap://com.webos.media/getForegroundAppInfo"

var whatPlaysWait = 3 * time.Second

// tvPlays says whether the TV has sound or a picture from the app on its screen, whatever YouTube says: a video was
// once heard behind the question, and YouTube wasn't clear about it (#149). An older TV refuses to say.
func (a *chooser) tvPlays(ctx context.Context) (bool, error) {
	said, err := a.tv.tv.callWithin(ctx, whatPlays, nil, whatPlaysWait)
	var refused tvError
	if errors.As(err, &refused) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	apps, listed := said.Get("foregroundAppInfo").([]any)
	if !listed { // it answers in a way that isn't known
		return false, errNoAnswer
	}
	return slices.ContainsFunc(apps, func(app any) bool {
		state := jsonv.AsObject(app).Get("playState")
		return state != "paused" && state != "unloaded" // any word that isn't known may be one for playing
	}), nil
}

// ----- choosing, as a part of playing a video -----

// chooseAccount chooses the account that the TV's settings name, if YouTube asks who's watching. loading is an
// app that was just started, and may ask later. What's in the way is said with the hint, and left to the people at
// the TV. Once is enough: asked again, they went back, say from an account that wants a code.
func (w *youtubeWait) chooseAccount(ctx context.Context, link *youtube.Link, loading bool) {
	if w.d.conf.account == "" || w.d.conf.elsewhere() || w.looked {
		return
	}
	w.looked = true
	in, cancel := context.WithTimeout(ctx, youtube.Paced(askMost))
	defer cancel()
	asked, err := w.answer(in, link, loading)
	if err != nil && asked && in.Err() != nil && ctx.Err() == nil {
		err = errAccountSlow
	}
	switch {
	case err == nil:
		chose := "chose " + config.AccountWords(w.d.conf.account)
		logAccount("INFO", chose, "")
		w.say(chose + " in YouTube on the TV")
	case errors.As(err, &w.theirs):
		if asked { // else it's said if the video waits
			w.waits()
		}
	case errors.Is(err, errNotAsked):
		logAccount("DEBUG", err.Error(), "")
	default:
		logAccount("DEBUG", "couldn't look at the TV", err.Error())
	}
}

// logAccount has it all in the log too, as the remotes say only that the video waits.
func logAccount(level, safe, message string) {
	rimokonlog.LogSafe("rimokon", level, "lg: youtube_account: "+safe, message)
}

// answer does it, and says whether the TV asked.
func (w *youtubeWait) answer(ctx context.Context, link *youtube.Link, loading bool) (asked bool, err error) {
	// Another command may be at it. Once it's done the question has gone, or the ring is somewhere else
	unlock, err := config.LockState(ctx, accountLock(w.host))
	if err != nil {
		return false, err
	}
	defer unlock()
	s, err := w.open(ctx)
	if errors.Is(err, device.ErrNotPaired) {
		return false, errAccountUnpaired
	} else if err != nil {
		return false, err
	}
	defer s.Close()
	a := chooser{tv: s, link: link, account: w.d.conf.account, passed: w.turn.passed}
	err = a.choose(ctx, loading)
	return a.asked, err
}

func accountLock(host string) string {
	return fmt.Sprintf("lg-account-%x.lock", sha256.Sum256([]byte(host)))
}

// open is a session with the TV, which it never pairs for. Without youtube_account nobody asked for one, so the TV
// must have taken this computer's key lately: for one that it has forgotten it shows its prompt (peekTV).
func (w *youtubeWait) open(ctx context.Context) (*session, error) {
	if w.d.conf.account == "" {
		if key, err := w.d.conf.keyFile(); err != nil || !keyRecentlyTaken(key, w.host) {
			return nil, device.ErrNotPaired
		}
	}
	in, cancel := context.WithTimeout(ctx, askOpens)
	defer cancel()
	s, err := w.d.connectAt(in, w.host, device.PairNever)
	if err != nil {
		return nil, err
	}
	return s.(*session), nil
}

// ----- the keys -----

// choose finds the question, goes to the account, or to the button for a guest, and presses OK on it.
func (a *chooser) choose(ctx context.Context, loading bool) error {
	if err := a.inFront(ctx); err != nil {
		return err
	}
	hearing, stop := context.WithCancel(ctx)
	heard := make(chan struct{})
	go func() {
		defer close(heard)
		a.link.Listen(hearing)
	}()
	defer func() {
		stop()
		<-heard
	}()
	q, err := a.find(ctx, loading)
	if err != nil {
		return err
	}
	if a.account == config.Guest {
		if err := a.toGuest(ctx, q); err != nil {
			return err
		}
		return a.enter(ctx, func(shot *image.Shot) bool { _, still := q.below(shot); return still })
	}
	want, err := strconv.Atoi(a.account)
	if err != nil {
		return err
	}
	if q, err = a.toFirst(ctx, q); err != nil {
		return err
	}
	if err := a.toAccount(ctx, q, want); err != nil {
		return err
	}
	return a.enter(ctx, func(shot *image.Shot) bool { _, still := readQuestion(shot); return still })
}

// most is more than YouTube's row has: what goes on for longer isn't understood.
const most = 20

// toFirst goes to the first account.
func (a *chooser) toFirst(ctx context.Context, q question) (question, error) {
	for range most {
		if q.left == empty {
			return q, nil
		}
		next, moved, err := a.step(ctx, q, "LEFT")
		switch {
		case err != nil:
			return q, err
		case !moved && q.left == taken: // there's one more, and it won't go there
			return q, errAccountOdd
		case !moved:
			return q, nil
		}
		q = next
	}
	return q, errAccountOdd
}

// toAccount goes from the first account to number want.
func (a *chooser) toAccount(ctx context.Context, q question, want int) error {
	for at := 1; ; at++ {
		if !q.account { // "Add account", the last of the row
			if q.places[1].taken { // or it isn't: in Arabic the row may begin on the right
				return errAccountOdd
			}
			return fewerAccounts(at-1, want)
		}
		if at == want {
			return nil
		}
		next, moved, err := a.step(ctx, q, "RIGHT")
		if err != nil {
			return err
		}
		if !moved {
			return errAccountOdd
		}
		q = next
	}
}

func fewerAccounts(has, want int) error {
	what := fmt.Sprintf("only %d accounts", has)
	switch has {
	case 0:
		what = "no account"
	case 1:
		what = "only one account"
	}
	return accountError(fmt.Sprintf("YouTube on the TV has %s, and youtube_account is %d", what, want))
}

// step presses LEFT or RIGHT, and returns the question as it is then, and whether the ring went there. It's pressed
// once more if nothing moves: a TV loses a key now and then. But the first may only be late. Then the second moves the
// ring as well, as long after the first as it was pressed after it, and that's waited for.
func (a *chooser) step(ctx context.Context, q question, key string) (question, bool, error) {
	way := 1
	if key == "LEFT" {
		way = -1
	}
	first := time.Now()
	for again := false; ; again = true {
		apart := time.Since(first)
		if err := a.press(ctx, key); err != nil {
			return q, false, err
		}
		next, err := settles(ctx, a, q, readQuestion, question.same)
		if err != nil {
			return q, false, err
		}
		switch went, sure := q.moved(next); {
		case sure && went == way && again:
			return next, true, a.rests(ctx, next, apart)
		case sure && went == way:
			return next, true, nil
		case !sure || went != 0: // somebody has the TV's remote in hand, say
			return q, false, errAccountOdd
		case again:
			return q, false, nil
		}
	}
}

// rests is nil if the question is still the same after this time.
func (a *chooser) rests(ctx context.Context, q question, wait time.Duration) error {
	if err := sleepCtx(ctx, wait); err != nil {
		return err
	}
	if still, err := twice(ctx, a, q, readQuestion, question.same); still || err != nil {
		return err
	}
	return errAccountOdd
}

// toGuest goes down to the button for a guest, over the gear if the ring is on an account. As in step, a key that does
// nothing is pressed once more.
func (a *chooser) toGuest(ctx context.Context, q question) error {
	where := func(shot *image.Shot) (under, bool) {
		if still, asks := readQuestion(shot); asks && q.same(still) {
			return theRow, true
		}
		return q.below(shot)
	}
	lost := false
	for at := theRow; at != theGuest; {
		if err := a.press(ctx, "DOWN"); err != nil {
			return err
		}
		next, err := settles(ctx, a, at, where, func(a, b under) bool { return a == b })
		switch {
		case err != nil:
			return err
		case next < at || next == at && lost:
			return errAccountOdd
		case next == at:
			lost = true
		}
		at = next
	}
	return nil
}

// enter presses OK, once, and waits until the question has gone: still says whether it's on a screenshot. A second
// OK could land in what comes after it. One that the TV took late may still have chosen the account.
func (a *chooser) enter(ctx context.Context, still func(*image.Shot) bool) error {
	if err := a.press(ctx, "ENTER"); err != nil {
		return err
	}
	gone := 0
	for end := time.Now().Add(youtube.Paced(2 * keyShows)); gone > 0 || time.Now().Before(end); {
		if err := sleepCtx(ctx, youtube.Paced(askEvery)); err != nil {
			return err
		}
		shot, err := a.shot(ctx)
		if err != nil {
			return nil // it's pressed, and the video will show what became of it
		}
		if gone++; still(shot) {
			gone = 0
		}
		if gone == 2 {
			return nil
		}
	}
	return errAccountStill
}

// press presses a key. One that the network can't deliver now never comes: later there may be something else on the
// screen.
func (a *chooser) press(ctx context.Context, key string) error {
	k := keypress.New(func(string) {}).At(key, time.Now())
	defer k.Done()
	return keysRefused(a.tv.rawKey(k.In(ctx), key))
}

func keysRefused(err error) error {
	if errors.Is(err, device.ErrRefused) {
		return errAccountKeys
	}
	return err
}

// ----- looking -----

// twice looks once more for what a screenshot had. In between it sees that nothing else was asked for since, that
// YouTube is in front, and that nothing plays. true is a question that stands still, and a key may be pressed on it
// now: what the keys go over is open by then, as that may take seconds, and the people at the TV may choose meanwhile.
func twice[T any](ctx context.Context, a *chooser, first T, read func(*image.Shot) (T, bool), same func(a, b T) bool) (bool, error) {
	if a.passed() {
		return false, errNotAsked
	}
	if err := keysRefused(a.tv.openKeys(ctx)); err != nil {
		return false, err
	}
	if err := a.inFront(ctx); err != nil {
		return false, err
	}
	if err := a.nothingPlays(ctx); err != nil {
		return false, err
	}
	asked := time.Now()
	shot, err := a.shot(ctx)
	if err != nil {
		return false, err
	}
	if now, asks := read(shot); !asks || !same(first, now) {
		return false, nil
	}
	if time.Since(asked) > lookFresh {
		return false, errAccountSlow
	}
	return true, nil
}

// find waits until the question stands still on the screen. errNotAsked is one that isn't there: once the
// screen is full of something else, or after a while in the dark.
func (a *chooser) find(ctx context.Context, loading bool) (question, error) {
	wait, looks := askAppears, 1
	if loading {
		wait, looks = askLoads, 2 // an app's first page may come just before it
	}
	others := 0
	for end := time.Now().Add(youtube.Paced(wait)); ; {
		late := !time.Now().Before(end)
		shot, err := a.shot(ctx)
		if err != nil {
			return question{}, err
		}
		q, asks := readQuestion(shot)
		switch {
		case asks:
			a.asked = true
			if still, err := twice(ctx, a, q, readQuestion, question.same); still || err != nil {
				return q, err
			}
			if late {
				return q, errAccountOdd
			}
		case a.covered(ctx):
			return question{}, errAccountSaver
		case isFull(shot):
			others++
		}
		if others == looks || late {
			return question{}, errNotAsked
		}
		if err := sleepCtx(ctx, youtube.Paced(askEvery)); err != nil {
			return question{}, err
		}
	}
}

// settles waits after a key until the question stands still, other than it was, or as it was after keyShows. read is
// what a screenshot has of it. One that took long is from when it was asked for: it's no word of how things are later.
func settles[T any](ctx context.Context, a *chooser, was T, read func(*image.Shot) (T, bool), same func(a, b T) bool) (T, error) {
	for end := time.Now().Add(youtube.Paced(keyShows)); time.Since(end) < youtube.Paced(keyShows); {
		if err := sleepCtx(ctx, youtube.Paced(askEvery)); err != nil {
			return was, err
		}
		late := !time.Now().Before(end)
		shot, err := a.shot(ctx)
		if err != nil {
			return was, err
		}
		now, asks := read(shot)
		if asks && (late || !same(was, now)) {
			if still, err := twice(ctx, a, now, read, same); still || err != nil {
				return now, err
			}
		} else if late {
			return was, errNotAsked
		}
	}
	return was, errAccountOdd // it goes on moving
}

// inFront is nil while YouTube is the app on the screen.
func (a *chooser) inFront(ctx context.Context) error {
	p, err := a.tv.tv.callWithin(ctx, "ssap://com.webos.applicationManager/getForegroundAppInfo", nil, 3*time.Second)
	var refused tvError
	switch {
	case errors.As(err, &refused) || errors.Is(err, errNoAnswer):
		return errAccountOdd
	case err != nil:
		return err
	case p.Get("appId") != youtubeApp:
		return errNotAsked
	}
	return nil
}

// covered says whether the TV's screen saver is on, so that nobody sees whether YouTube asks. An arrow would only end
// it, but a key is pressed on the question alone (#152).
func (a *chooser) covered(ctx context.Context) bool {
	p, err := a.tv.tv.callWithin(ctx, "ssap://com.webos.service.tvpower/power/getPowerState", nil, 3*time.Second)
	return err == nil && p.Get("state") == "Screen Saver"
}

// shot is the TV's screen. One that hangs isn't waited for for long, nor once ctx is done: the video may play by then.
func (a *chooser) shot(ctx context.Context) (*image.Shot, error) {
	type taken struct {
		shot *image.Shot
		err  error
	}
	ch := make(chan taken, 1)
	look, cancel := context.WithTimeout(ctx, lookMost)
	defer cancel()
	go func() {
		shot, err := tvScreenshot(func(uri string) (*jsonv.Object, error) { return a.tv.tv.callWithin(look, uri, nil, lookMost) })
		ch <- taken{shot, err}
	}()
	var t taken
	select {
	case t = <-ch:
	case <-look.Done():
		t.err = look.Err()
	}
	var lost errLost
	switch {
	case t.err == nil || errors.As(t.err, &lost):
		return t.shot, t.err
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case look.Err() != nil:
		return nil, errAccountSlow
	}
	return nil, errAccountUnseen
}

// isFull says whether there's a page on the screen: an app that starts shows its sign in the dark.
func isFull(shot *image.Shot) bool {
	lit, all := 0, 0
	for y := 0; y < shot.H; y += 9 {
		for x := 0; x < shot.W; x += 9 {
			if all++; shot.Gray(x, y) > darkShade {
				lit++
			}
		}
	}
	return lit*10 > all
}

// ----- rimokon screen setup offers the setting to people who were asked -----

// notice notes whether it's the question that a video waits for.
func (w *youtubeWait) notice(ctx context.Context) {
	if w.d.conf.name == "" || w.d.conf.account != "" || w.d.conf.elsewhere() || w.d.AskedWho() {
		return
	}
	s, err := w.open(ctx)
	if err != nil {
		return
	}
	defer s.Close()
	a := chooser{tv: s}
	if a.inFront(ctx) != nil {
		return
	}
	shot, err := a.shot(ctx)
	if err != nil {
		return
	}
	if _, asks := readQuestion(shot); asks {
		if err := config.WritePrivate(w.d.conf.askedFile(), nil); err != nil {
			debug(fmt.Sprintf("couldn't note that YouTube asked who's watching: %v", err))
		}
	}
}

// askedFile is the note's, by the TV's name: its address may change, and its table in the settings is what it's about.
// It's beside the TV's key, and goes with that once the TV is forgotten.
func (c tvConf) askedFile() string { return pair.Path("lg", c.name, "asked-who") }

// AskedWho says whether YouTube on the TV was seen asking who's watching (device.AccountChooser).
func (d *Driver) AskedWho() bool {
	_, err := os.Stat(d.conf.askedFile())
	return err == nil
}
