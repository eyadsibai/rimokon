package youtube

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
	"github.com/eyadsibai/rimokon/core/internal/shared/urlopen"
)

// ---------- what a TV's YouTube app plays ----------

var (
	screenIDRe = lazy.Pattern(`<screenId>([^<]+)</screenId>`)
	dialState  = lazy.Pattern(`<state>([^<]*)</state>`)
)

// ReadDIAL is what a TV says of its YouTube app over DIAL: its state ("running", "stopped", ...), and the ID of
// its screen in the lounge, "" when it names none. ok is false for an answer without a state.
func ReadDIAL(xml string) (state, screen string, ok bool) {
	m := dialState.FindStringSubmatch(xml)
	if m == nil {
		return "", "", false
	}
	if s := screenIDRe.FindStringSubmatch(xml); s != nil {
		screen = s[1]
	}
	return m[1], screen, true
}

// followWait is how long the app may take to say what it plays (a var for the tests).
var followWait = 8 * time.Second

// states are the app's, as device.Playing has them.
var states = map[string]string{"1": "playing", "2": "paused", "3": "buffering", "1081": "ad"}

// Followed is a link of its own to the YouTube app on a TV (device.YouTubeApp), which also has it pause, play on and
// jump (device.YouTubeSeeker). It claims no capabilities: a remote that handles autoplay would take it over from the TV.
type Followed struct {
	ctx  context.Context // its end ends the link
	end  context.CancelFunc
	done chan struct{} // closed when the link has ended
	up   atomic.Bool   // the app has taken the link

	sending sync.Mutex   // for q, aid and sent; send holds it through a request of up to 10 s
	q       urlopen.Form // the link's request parameters, while there is one
	aid     int          // the last event received
	sent    int          // commands sent on it

	mu      sync.Mutex
	video   device.Playing // the last it said, at the time at
	at      time.Time
	changed chan struct{} // closed when it says more
}

// Follow links to the app on a screen of the lounge's, as RemoteName (the TV may show that). screen
// gives the screen's ID, "" when the app doesn't run or doesn't name it. The link goes on after ctx, until Close.
func Follow(ctx context.Context, screen func(context.Context) string) *Followed {
	f := &Followed{done: make(chan struct{}), changed: make(chan struct{})}
	f.ctx, f.end = context.WithCancel(context.WithoutCancel(ctx))
	go func() {
		defer close(f.done)
		if id := screen(f.ctx); id != "" {
			f.listen(id)
		}
	}()
	return f
}

// listen hears what the app says, until the link ends.
func (f *Followed) listen(screen string) {
	q, events, err := Bind(f.ctx, screen, "", UUID4())
	if err != nil {
		return
	}
	f.sending.Lock()
	f.q = q
	f.sending.Unlock()
	f.up.Store(true)
	defer func() {
		f.sending.Lock()
		f.q = nil
		f.sending.Unlock()
	}()
	take := func(e Event) bool {
		f.sending.Lock()
		f.aid = e.N
		f.sending.Unlock()
		if f.ctx.Err() == nil {
			f.heard(e.Name, e.Data)
		}
		return true
	}
	for _, e := range events {
		take(e)
	}
	for f.ctx.Err() == nil {
		f.sending.Lock()
		aid := f.aid
		f.sending.Unlock()
		began := time.Now()
		timedOut, err := Stream(f.ctx, q, aid, 120*time.Second, take)
		// Nothing for two minutes is a paused video: it listens again. YouTube also ends a stream every so often,
		// and one that ends at once means that the link is gone.
		if !timedOut && (err != nil || time.Since(began) < 2*time.Second) {
			return
		}
	}
}

func (f *Followed) heard(name string, data any) {
	d := jsonv.AsObject(data)
	if name != "nowPlaying" && name != "onStateChange" || d == nil {
		return
	}
	secs := func(key string) time.Duration {
		at, ok := textfmt.ParseFloat(strOr(d, key))
		if !ok || !(at >= 0 && at < 1e6) {
			return 0
		}
		return time.Duration(at * float64(time.Second))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if name == "nowPlaying" || strOr(d, "videoId") != "" {
		f.video.ID = strOr(d, "videoId")
	}
	f.video.App, f.video.State = "YouTube", states[strOr(d, "state")]
	f.video.Position, f.at = secs("currentTime"), time.Now()
	if n := secs("duration"); n > 0 {
		f.video.Duration = n
	}
	close(f.changed)
	f.changed = make(chan struct{})
}

// askAgain is how old the app's last word may be while it plays. It has nothing more to say until something changes, and
// the link stays up without a word when the app is gone.
const askAgain = time.Minute

// Now waits for the app's first word on it, which comes with the link. An old one it asks for again: ErrSilent is an
// app that doesn't answer then.
func (f *Followed) Now(ctx context.Context) (*device.Playing, error) {
	f.mu.Lock()
	said := f.at
	old := f.video.State != "" && f.video.State != "paused" && time.Since(said) > askAgain
	f.mu.Unlock()
	if old {
		if err := f.send(ctx, "question", "getNowPlaying", nil); err != nil {
			return nil, err
		}
	}
	p, err := f.until(ctx, func(p device.Playing, at time.Time) bool {
		old = old && at == said
		return !old && (p.State == "ad" || p.ID != "" && p.State != "")
	})
	if p == nil && err == nil && old {
		return nil, ErrSilent
	}
	return p, err
}

// until is what it plays once it's as asked, nil when it isn't in time. An app whose link has ended says nothing of a
// pause or an end any more, so what it said last is no answer.
func (f *Followed) until(ctx context.Context, is func(p device.Playing, at time.Time) bool) (*device.Playing, error) {
	late := time.NewTimer(followWait)
	defer late.Stop()
	for {
		if f.ended() {
			return nil, errNoWord
		}
		f.mu.Lock()
		p, at, changed := f.video, f.at, f.changed
		f.mu.Unlock()
		if p.State == "playing" { // on since it said so
			p.Position += time.Since(at)
		}
		if is(p, at) {
			return &p, nil
		}
		select {
		case <-changed:
		case <-late.C:
			if !f.up.Load() {
				return nil, errNoWord
			}
			return nil, nil
		case <-f.done: // as above
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

var errNoWord = device.Errorf(device.ErrNoAnswer, "the TV's YouTube app didn't say what it plays")

func (f *Followed) ended() bool {
	select {
	case <-f.done:
		return true
	default:
		return false
	}
}

// Tell has it play on, or pause. Now says whether it has.
func (f *Followed) Tell(ctx context.Context, play bool) error {
	command := "pause"
	if play {
		command = "play"
	}
	return f.send(ctx, command, command, nil)
}

// send sends it a command, which a message calls what. It gives up when ctx ends, or the link.
func (f *Followed) send(ctx context.Context, what, command string, args urlopen.Form) error {
	f.sending.Lock()
	defer f.sending.Unlock()
	ctx, end := context.WithCancel(ctx)
	defer end()
	defer context.AfterFunc(f.ctx, end)()
	if f.q == nil || f.ctx.Err() != nil || Send(ctx, f.q, f.sent, f.aid, command, args) != nil {
		return device.Errorf(device.ErrRefused, "the TV's YouTube app didn't take the "+what)
	}
	f.sent++
	return nil
}

// Pause pauses it, and waits for the app to say that it has.
func (f *Followed) Pause(ctx context.Context) error {
	if err := f.Tell(ctx, false); err != nil {
		return err
	}
	p, err := f.until(ctx, func(p device.Playing, _ time.Time) bool { return p.State == "paused" })
	if err == nil && p == nil {
		err = errors.New("the TV's YouTube app didn't say that it paused")
	}
	return err
}

// Seek takes the video to that time, and waits for the app to say that it's there.
func (f *Followed) Seek(ctx context.Context, to time.Duration) error {
	f.mu.Lock()
	ad := f.video.State == "ad"
	f.mu.Unlock()
	if ad { // it has a clock of its own
		return device.Errorf(device.ErrCantDo, "an ad plays on the TV; try again after it")
	}
	if err := f.send(ctx, "jump", "seekTo", urlopen.Form{"newTime", strconv.FormatInt(int64(to/time.Second), 10)}); err != nil {
		return err
	}
	p, err := f.until(ctx, func(p device.Playing, _ time.Time) bool {
		return p.State != "ad" && p.Position > to-seekNear && p.Position < to+seekNear
	})
	if err == nil && p == nil {
		err = errors.New("the TV's YouTube app didn't say that it jumped")
	}
	return err
}

// seekNear is how far from where it was told to go the app may say it is, once it's there.
const seekNear = 5 * time.Second

// Close ends the link.
func (f *Followed) Close() error {
	f.end()
	select {
	case <-f.done:
	case <-time.After(time.Second): // still at its first requests, which have limits of their own
	}
	return nil
}
