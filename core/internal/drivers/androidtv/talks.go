package androidtv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/microphone"
	"github.com/eyadsibai/rimokon/core/internal/shared/term"
)

// Talking with a key of a remote held down (#188): the pipe's, which is the app's, and the terminal's. What's said goes
// over a connection of its own (Driver.Talk), beside the remote's.

// voiceHold is the key for it among the pipe's keys that can be held.
const voiceHold = "VOICE"

// talks are one remote's, one after another. One goroutine has them, and takes their news in.
type talks struct {
	run  func(*talk) // has the TV listen, in the background
	news chan talkNews
	now  *talk // the one whose key is down, nil for none
}

type talk struct {
	done chan struct{} // closed once its key is let go
}

// talkNews is that the TV listens now, or else that it's over, and what went wrong.
type talkNews struct {
	of        *talk
	listening bool
	err       error
}

// canTalk says whether a remote has a key for talking: the TV listens, and it can be recorded here.
func (s *session) canTalk() bool { return listens(s.r.State()) && microphone.Here() }

// newTalks are the talks of a remote that ends with ctx, whatever is being said then. tasks are its background work.
func newTalks(ctx context.Context, d *Driver, tasks *sync.WaitGroup) talks {
	news := make(chan talkNews, 4)
	tell := func(n talkNews) {
		select {
		case news <- n:
		case <-ctx.Done():
		}
	}
	return talks{news: news, run: func(now *talk) {
		inBackground(tasks, func() {
			err := microphone.Talk(ctx, d, now.done, func() { tell(talkNews{of: now, listening: true}) })
			if ctx.Err() == nil {
				tell(talkNews{of: now, err: err})
			}
		})
	}}
}

// start is the key being pressed.
func (t *talks) start() {
	t.letGo()
	t.now = &talk{done: make(chan struct{})}
	t.run(t.now)
}

// letGo is the key being let go. What was said last still goes to the TV.
func (t *talks) letGo() {
	if t.now != nil {
		close(t.now.done)
		t.now = nil
	}
}

// down takes news in, and says whether it's about the key that's down. One that's over is over, however long its key
// stays down.
func (t *talks) down(n talkNews) bool {
	is := n.of == t.now
	if is && !n.listening {
		t.now = nil
	}
	return is
}

// A voiceKey is v in the terminal's remote. It's held to talk in a terminal that says when a key is let go. In any other
// it's pressed, and Enter is the end.
type voiceKey struct {
	talks
	out  io.Writer
	held string    // the key as such a terminal names it, "" in any other
	last time.Time // when it came last, with no other key since: it comes again and again while it's held
}

func (v *voiceKey) help(holds bool) {
	how := "Enter when you're done"
	if holds {
		how = "hold it"
	}
	fmt.Fprintf(v.out, "        v talk to the TV (%s)\r\n", how)
}

func (v *voiceKey) press(e term.RemoteKeyEvent) {
	v.held = e.Physical
	v.start()
}

// takes says whether a key that came at this time was about talking only. Every other key ends that, and does what it
// always does.
func (v *voiceKey) takes(e term.RemoteKeyEvent, at time.Time) bool {
	if e.Phase == term.KeyLegacyTap && e.Key == "v" {
		again := at.Sub(v.last) < time.Second
		v.last = at
		return again || v.now != nil
	}
	v.last = time.Time{}
	switch {
	case v.now == nil:
		return false
	case v.held != "" && e.Physical == v.held:
		if e.Phase == term.KeyRelease {
			v.letGo()
		}
		return true
	case e.Phase == term.KeyRelease: // another key's
		return false
	}
	v.letGo()
	return v.held == "" && (e.Key == "\r" || e.Key == "\n")
}

// hear says how talking goes.
func (v *voiceKey) hear(news talkNews) {
	down, says := v.down(news), ""
	switch {
	case errors.Is(news.err, microphone.ErrTap) && v.held != "":
		says = "hold v while you talk"
	case news.err != nil:
		says = news.err.Error()
	case down && news.listening && v.held != "":
		says = "The TV is listening. Let go of v when you're done."
	case down && news.listening:
		says = "The TV is listening. Press Enter when you're done."
	case down:
		says = "The TV has stopped listening."
	default:
		return
	}
	fmt.Fprintf(v.out, "\r\n%s\r\n", says)
}
