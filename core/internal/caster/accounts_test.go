package caster

import (
	"context"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

// A TV's own YouTube app can keep a video waiting: an LG that's off is turned on first, and then its YouTube may
// ask who's watching (#152). That TV's line says so meanwhile, and the others play. A stop ends the wait.
func TestWhatAVideoWaitsForInATVsYouTube(t *testing.T) {
	const link = "https://www.youtube.com/watch?v=dQw4w9WgXcQ"
	w, to := newWall(t, "lg lg", "old dlna")
	w.prep.visit = nowhere
	w.prep.resolve = func(context.Context, string, *Encoder) (*Link, error) {
		return &Link{Title: "A song", Info: Info{Streams: []Stream{}}}, nil
	}
	w.tvs["lg"].late = make(chan bool)
	lines, ends, stopped := make(chan string), make(chan bool), make(chan bool)
	w.finder.youtube = func(ctx context.Context, _, _ string, said func(string)) bool {
		for {
			select {
			case line := <-lines:
				said(line)
			case took := <-ends:
				return took
			case <-ctx.Done():
				close(stopped)
				return false
			}
		}
	}
	says := func(message string, waits any) {
		t.Helper()
		w.until(message, func() bool { return text(w.row("lg").Get("message")) == message })
		if row := w.row("lg"); row.Get("waits_for") != waits {
			t.Errorf("%q: it waits for %v, not %v", message, row.Get("waits_for"), waits)
		}
	}

	w.do("play", to, link)
	w.states("lg connecting", "old playing")
	says("Opening YouTube…", nil)
	lines <- "rimokon: " + youtube.Waking
	says("Waking the TV…", youtube.ForTV)
	for range 2 { // the second is taken once the first has been heard
		lines <- "rimokon: something else"
	}
	says("Waking the TV…", youtube.ForTV)
	lines <- "rimokon: " + youtube.Waiting
	says("Waiting for its YouTube app; if it asks who's watching, pick an account", youtube.ForAccount)
	w.states("lg connecting", "old playing")
	ends <- true
	says("In its YouTube app", nil)
	w.states("lg playing", "old playing")

	w.do("play", to, link)
	lines <- "rimokon: " + youtube.Waiting
	says("Waiting for its YouTube app; if it asks who's watching, pick an account", youtube.ForAccount)
	ends <- false // nobody chose one: it's cast to the TV
	says("Finding the TV…", nil)
	w.tvs["lg"].late <- true
	w.states("lg playing", "old playing")
	says("", nil)

	w.do("play", to, link)
	lines <- "rimokon: " + youtube.Waiting
	says("Waiting for its YouTube app; if it asks who's watching, pick an account", youtube.ForAccount)
	w.do("stop", nil)
	<-stopped
	w.states("lg stopped", "old stopped")
	says("", nil)
}

// It's waited for longer than rimokon youtube goes on: that gives up by itself.
func TestATVsYouTubeIsWaitedForLongEnough(t *testing.T) {
	if youtubeTime < youtube.Most+10*time.Second {
		t.Errorf("a video has %v, and the command up to %v", youtubeTime, youtube.Most)
	}
}
