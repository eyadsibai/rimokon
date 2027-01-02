package androidtv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/microphone"
	"github.com/eyadsibai/rimokon/core/internal/shared/term"
)

// Talking with a key of a remote held down (#188): the pipe's, which is the app's, and the terminal's. What's said goes
// over a connection of its own (Driver.Talk), beside the remote's.

// voiceHold is the key for it among the pipe's keys that can be held.
const voiceHold = "VOICE"

// lastTalk is how long the TV still has for what was said last, once the remote has closed: to hear it, and to make it
// out. (The app gives its pipe 5 seconds to end.)
const lastTalk = 4 * time.Second

// talks are one remote's, one after another. One goroutine has them, and takes their news in.
type talks struct {
	run  func(*talk) // has the TV listen, in the background
	stop func()      // ends that, whatever is being said
	news chan talkNews
	now  *talk // the one whose key is down, nil for none
	on   int   // how many aren't over, as far as their news say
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

// canTalk says whether a remote has a key for talking: the TV listens. Without a recorder here the key says what to install.
func (s *session) canTalk() bool { return listens(s.r.State()) }

// newTalks are the talks of a remote that takes their news until ctx ends. tasks are its background work. It calls close
// at its end, and then waits for them.
func newTalks(ctx context.Context, d *Driver, tasks *sync.WaitGroup) talks {
	on, stop := context.WithCancel(context.WithoutCancel(ctx))
	news := make(chan talkNews, 4)
	tell := func(n talkNews) {
		select {
		case news <- n:
		case <-ctx.Done():
		}
	}
	return talks{news: news, stop: stop, run: func(now *talk) {
		inBackground(tasks, func() {
			err := microphone.Talk(on, d, now.done, func() { tell(talkNews{of: now, listening: true}) })
			if on.Err() != nil {
				err = nil // (it was stopped)
			}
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
	t.on++
	t.run(t.now)
}

// letGo is the key being let go. What was said last still goes to the TV.
func (t *talks) letGo() {
	if t.now != nil {
		close(t.now.done)
		t.now = nil
	}
}

// close is the remote's end, which lets go of the key too. why is its error: a TV that's gone hears nothing more.
func (t *talks) close(why error) {
	t.letGo()
	if errors.Is(why, device.ErrUnreachable) {
		t.stop()
		return
	}
	time.AfterFunc(lastTalk, t.stop)
}

// down takes news in, and says whether it's about the key that's down. One that's over is over, however long its key
// stays down.
func (t *talks) down(n talkNews) bool {
	is := n.of == t.now
	if n.listening {
		return is
	}
	t.on--
	if is {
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

// end is the remote's, with the terminal as it was. It says why Rimokon goes on, if it does, and what went wrong with
// talking. A Ctrl-C, which is a signal again, doesn't wait for the TV.
func (v *voiceKey) end(ctx context.Context, why error) {
	v.close(why)
	if ctx.Err() != nil {
		return // (killed, or the terminal is gone)
	}
	gone := errors.Is(why, device.ErrUnreachable)
	for late := time.After(300 * time.Millisecond); v.on > 0; {
		select {
		case news := <-v.news:
			if says := v.says(news); says != "" && !gone { // (that it's gone is said already)
				fmt.Fprintln(v.out, says)
			}
		case <-late:
			if !gone {
				fmt.Fprintln(v.out, "The TV still hears what you said last. Ctrl-C ends it at once.")
			}
		case <-ctx.Done():
			v.stop()
			return
		}
	}
}

// hear says how talking goes, in the raw terminal.
func (v *voiceKey) hear(news talkNews) {
	if says := v.says(news); says != "" {
		fmt.Fprintf(v.out, "\r\n%s\r\n", says)
	}
}

// says is what the person is told, "" for nothing.
func (v *voiceKey) says(news talkNews) string {
	down := v.down(news)
	switch {
	case errors.Is(news.err, microphone.ErrTap) && v.held != "":
		return "hold v while you talk"
	case news.err != nil:
		return news.err.Error()
	case down && news.listening && v.held != "":
		return "The TV is listening. Let go of v when you're done."
	case down && news.listening:
		return "The TV is listening. Press Enter when you're done."
	case down:
		return "The TV has stopped listening."
	}
	return ""
}
