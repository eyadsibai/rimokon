package lg

import (
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/py"
)

func TestFollowYouTubeReportsAnAdEvenWithoutAVideoID(t *testing.T) {
	prior := followWait
	followWait = 50 * time.Millisecond
	t.Cleanup(func() { followWait = prior })
	f := &followed{changed: make(chan struct{})}
	f.heard(nil, "nowPlaying", py.NewObject().Set("state", "1081"))
	here, err := f.Now(t.Context())
	if err != nil || here == nil || here.State != "ad" || here.ID != "" {
		t.Fatalf("an ad without an ID: %+v, %v", here, err)
	}
}

// followApp is a link to the YouTube app of a TV here, whose lounge answers each listen with the next of these.
func followApp(t *testing.T, listens ...func(http.ResponseWriter, *http.Request)) (*fakeLounge, device.YouTubeApp) {
	t.Helper()
	fastYoutube(t)
	serveDIAL(t, &fakeDIAL{running: true, screen: "scr"})
	f := &fakeLounge{streams: listens}
	serveLounge(t, f)
	d := &Driver{conf: tvConf{name: "den", host: "127.0.0.1"}, port: "3001"}
	app, err := d.FollowYouTube(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close() })
	return f, app
}

// says is the app's word on its video.
func says(n int, state string, at int) []any {
	return ev(n, "nowPlaying", map[string]any{"videoId": askedVideo, "state": state, "currentTime": strconv.Itoa(at), "duration": "600"})
}

// What the app said last isn't what plays there once its link has ended: nobody hears of a pause or an end any more.
func TestFollowYouTubeHasNoWordOnceItsLinkHasEnded(t *testing.T) {
	gone := make(chan struct{})
	_, app := followApp(t, func(w http.ResponseWriter, r *http.Request) {
		send(w, says(3, "1", 40))
		select {
		case <-gone: // the link is gone: the stream ends at once
		case <-r.Context().Done():
		}
	})
	p, err := app.Now(t.Context())
	if err != nil || p == nil || p.ID != askedVideo || p.Position < 40*time.Second {
		t.Fatalf("while its link is up: %+v, %v", p, err)
	}
	close(gone)
	waitUntil(t, "an error for a link that has ended", func() bool {
		p, err = app.Now(t.Context())
		return err != nil
	})
	if p != nil || !errors.Is(err, device.ErrNoAnswer) {
		t.Errorf("%+v, %v", p, err)
	}
}

// A jump goes to the app over its link, and is done once the app says that it's there.
func TestFollowYouTubeJumps(t *testing.T) {
	told := make(chan struct{})
	f, app := followApp(t, func(w http.ResponseWriter, r *http.Request) {
		send(w, says(3, "1", 40))
		select {
		case <-told:
			send(w, says(4, "3", 40), says(5, "1", 301))
		case <-r.Context().Done():
		}
		<-r.Context().Done()
	})
	f.onSend = func(loungeSent) { close(told) }
	if p, err := app.Now(t.Context()); err != nil || p == nil {
		t.Fatal(p, err)
	}
	if err := app.(device.YouTubeSeeker).Seek(t.Context(), 300*time.Second); err != nil {
		t.Fatal(err)
	}
	if got := f.sends(); len(got) != 1 || got[0].command != "seekTo" || got[0].newTime != "300" {
		t.Errorf("sent %+v", got)
	}
	if p, err := app.Now(t.Context()); err != nil || p.State != "playing" || p.Position < 301*time.Second || p.Position > 310*time.Second {
		t.Errorf("after it: %+v, %v", p, err)
	}
}

// An ad has a clock of its own: there's no jump in it. One that the app never speaks of again isn't taken as done.
func TestFollowYouTubeDoesNotJumpBlindly(t *testing.T) {
	prior := followWait
	followWait = 200 * time.Millisecond
	t.Cleanup(func() { followWait = prior })
	for _, c := range []struct{ state, want string }{
		{"1081", "an ad plays on the TV; try again after it"},
		{"1", "the TV's YouTube app didn't say that it jumped"},
	} {
		f, app := followApp(t, hold(says(3, c.state, 40)))
		if p, err := app.Now(t.Context()); err != nil || p == nil {
			t.Fatal(p, err)
		}
		if err := app.(device.YouTubeSeeker).Seek(t.Context(), 300*time.Second); err == nil || err.Error() != c.want {
			t.Errorf("state %s: %v", c.state, err)
		}
		if sent := len(f.sends()); sent != 1 && c.state == "1" || sent != 0 && c.state == "1081" {
			t.Errorf("state %s: sent %d", c.state, sent)
		}
	}
}
