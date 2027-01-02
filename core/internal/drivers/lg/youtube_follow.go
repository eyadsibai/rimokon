package lg

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/py"
	"github.com/eyadsibai/rimokon/core/internal/shared/urlopen"
	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

// followWait is how long the TV's YouTube app may take to say what it plays (a var for the tests).
var followWait = 8 * time.Second

// followed is a link of its own to the TV's YouTube app (device.YouTubeApp): the remote's
// standing one (youtubeLink) goes on beside it.
type followed struct {
	link *youtubeLink
	done chan struct{} // the link has ended
	end  context.CancelFunc

	mu      sync.Mutex
	video   device.Playing // the last it said, at the time at
	at      time.Time
	changed chan struct{} // closed when it says more
}

// FollowYouTube links to the YouTube app on the TV (device.YouTubeFollower).
func (d *Driver) FollowYouTube(ctx context.Context) (device.YouTubeApp, error) {
	host, err := d.conf.findHost()
	if err != nil {
		return nil, err
	}
	f := &followed{done: make(chan struct{}), changed: make(chan struct{})}
	f.link = newYoutubeLink(host, f.heard)
	f.link.device = youtube.UUID4()
	f.link.ctx, f.end = context.WithCancel(context.WithoutCancel(ctx))
	go func() {
		defer close(f.done)
		f.link.follow()
	}()
	return f, nil
}

func (f *followed) heard(_ *youtubeLink, name string, data any) {
	d := py.AsObject(data)
	if name != "nowPlaying" && name != "onStateChange" || d == nil {
		return
	}
	secs := func(key string) time.Duration {
		at, ok := pyFloat(strOr(d, key, "0"))
		if !ok || !(at >= 0 && at < 1e6) {
			return 0
		}
		return time.Duration(at * float64(time.Second))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if name == "nowPlaying" || strOr(d, "videoId", "") != "" {
		f.video.ID = strOr(d, "videoId", "")
	}
	f.video.App, f.video.State = "YouTube", ytStates[strOr(d, "state", "")]
	f.video.Position, f.at = secs("currentTime"), time.Now()
	if n := secs("duration"); n > 0 {
		f.video.Duration = n
	}
	close(f.changed)
	f.changed = make(chan struct{})
}

// Now waits for the app's first word on it, which comes with the link.
func (f *followed) Now(ctx context.Context) (*device.Playing, error) {
	return f.until(ctx, func(p device.Playing) bool { return p.State == "ad" || p.ID != "" && p.State != "" })
}

// until is what it plays once it's as asked, nil when it isn't in time. An app whose link has ended says nothing of a
// pause or an end any more, so what it said last is no answer.
func (f *followed) until(ctx context.Context, is func(device.Playing) bool) (*device.Playing, error) {
	late := time.NewTimer(followWait)
	defer late.Stop()
	for {
		if f.ended() {
			return nil, errNoWord
		}
		f.mu.Lock()
		p, at, changed := f.video, f.at, f.changed
		f.mu.Unlock()
		if is(p) {
			if p.State == "playing" {
				p.Position += time.Since(at)
			}
			return &p, nil
		}
		select {
		case <-changed:
		case <-late.C:
			if !f.link.up() {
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

func (f *followed) ended() bool {
	select {
	case <-f.done:
		return true
	default:
		return false
	}
}

// Pause pauses it over the link, and waits for the app to say that it has.
func (f *followed) Pause(ctx context.Context) error {
	if !f.link.send("pause", nil) {
		return device.Errorf(device.ErrRefused, "the TV's YouTube app didn't take the pause")
	}
	p, err := f.until(ctx, func(p device.Playing) bool { return p.State == "paused" })
	if err == nil && p == nil {
		err = errors.New("the TV's YouTube app didn't say that it paused")
	}
	return err
}

// Seek takes the video to that time over the link, and waits for the app to say that it's there (device.YouTubeSeeker).
func (f *followed) Seek(ctx context.Context, to time.Duration) error {
	f.mu.Lock()
	ad := f.video.State == "ad"
	f.mu.Unlock()
	if ad { // it has a clock of its own
		return device.Errorf(device.ErrCantDo, "an ad plays on the TV; try again after it")
	}
	if !f.link.send("seekTo", urlopen.Form{"newTime", strconv.FormatInt(int64(to/time.Second), 10)}) {
		return device.Errorf(device.ErrRefused, "the TV's YouTube app didn't take the jump")
	}
	p, err := f.until(ctx, func(p device.Playing) bool {
		return p.State != "ad" && p.Position > to-seekNear && p.Position < to+seekNear
	})
	if err == nil && p == nil {
		err = errors.New("the TV's YouTube app didn't say that it jumped")
	}
	return err
}

// seekNear is how far from where it was told to go the app may say it is, once it's there.
const seekNear = 5 * time.Second

func (f *followed) Close() error {
	f.link.stop()
	f.end()
	select {
	case <-f.done:
	case <-time.After(time.Second): // still at its first requests, which have limits of their own
	}
	return nil
}
