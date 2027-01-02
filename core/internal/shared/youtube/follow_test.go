package youtube

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

func TestFollowYouTubeReportsAnAdEvenWithoutAVideoID(t *testing.T) {
	prior := followWait
	followWait = 50 * time.Millisecond
	t.Cleanup(func() { followWait = prior })
	f := &Followed{changed: make(chan struct{})}
	f.heard("nowPlaying", jsonv.NewObject().Set("state", "1081"))
	here, err := f.Now(t.Context())
	if err != nil || here == nil || here.State != "ad" || here.ID != "" {
		t.Fatalf("an ad without an ID: %+v, %v", here, err)
	}
}

// plays is the app's word on its video, as the lounge has it.
func plays(state string, at int) string {
	return fmt.Sprintf(`[[3,["nowPlaying",{"videoId":"dQw4w9WgXcQ","state":"%s","currentTime":"%d","duration":"600"}]]]`, state, at)
}

// anApp is a link to the YouTube app of a TV here. The lounge passes on what comes on says, until that's closed: then
// the link has ended. told gets what the app is told.
func anApp(t *testing.T) (link *Followed, says chan string, told chan url.Values) {
	t.Helper()
	says, told = make(chan string, 8), make(chan url.Values, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		say := func(events string) {
			fmt.Fprintf(w, "%d\n%s\n", len(events), events)
			w.(http.Flusher).Flush()
		}
		switch rid := r.URL.Query().Get("RID"); {
		case r.PostForm.Has("screen_ids"):
			io.WriteString(w, `{"screens": [{"loungeToken": "tok"}]}`)
		case rid == "1":
			say(`[[0,["c","SID1"]],[1,["S","GS1"]]]`)
		case rid == "rpc":
			for {
				select {
				case events, up := <-says:
					if !up {
						return
					}
					say(events)
				case <-r.Context().Done():
					return
				}
			}
		default:
			told <- r.PostForm
		}
	}))
	was := Lounge
	Lounge = srv.URL
	link = Follow(t.Context(), func(context.Context) string { return "screen" })
	t.Cleanup(func() { link.Close(); srv.Close(); Lounge = was })
	return link, says, told
}

// What the app said last isn't what plays there once its link has ended: nobody hears of a pause or an end any more.
func TestFollowYouTubeHasNoWordOnceItsLinkHasEnded(t *testing.T) {
	link, says, _ := anApp(t)
	says <- plays("1", 40)
	if p, err := link.Now(t.Context()); err != nil || p == nil || p.ID != "dQw4w9WgXcQ" || p.Position < 40*time.Second {
		t.Fatalf("while its link is up: %+v, %v", p, err)
	}
	close(says)
	<-link.done
	if p, err := link.Now(t.Context()); p != nil || !errors.Is(err, device.ErrNoAnswer) {
		t.Errorf("%+v, %v", p, err)
	}
}

// An app that plays nothing says so by saying nothing. One that no link could be made to in time hasn't said that.
func TestFollowYouTubeWithoutALinkIsNotAnAppThatPlaysNothing(t *testing.T) {
	prior := followWait
	followWait = 200 * time.Millisecond
	t.Cleanup(func() { followWait = prior })
	quiet, _, _ := anApp(t)
	for !quiet.up.Load() {
		time.Sleep(time.Millisecond)
	}
	if p, err := quiet.Now(t.Context()); p != nil || err != nil {
		t.Errorf("an app that plays nothing: %+v, %v", p, err)
	}
	slow := Follow(t.Context(), func(ctx context.Context) string { <-ctx.Done(); return "" })
	defer slow.Close()
	if p, err := slow.Now(t.Context()); p != nil || !errors.Is(err, device.ErrNoAnswer) {
		t.Errorf("one without a link yet: %+v, %v", p, err)
	}
}

// A pause that is long on its way can be given up, so that it can't come after somebody's Play.
func TestFollowYouTubeGivesUpWhatTakesTooLong(t *testing.T) {
	link, says, told := anApp(t)
	says <- plays("1", 40)
	if _, err := link.Now(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range cap(told) { // from here on YouTube doesn't answer
		told <- nil
	}
	ctx, end := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer end()
	began := time.Now()
	if err := link.Tell(ctx, false); err == nil || time.Since(began) > 5*time.Second {
		t.Errorf("after %s: %v", time.Since(began), err)
	}
	<-told // YouTube may go on
}

// While a video plays the app may have nothing to say for an hour, and its link stays up without a word when the app is
// gone. So it's asked again after a while, and what it said before isn't taken for the answer.
func TestFollowYouTubeAsksAgainAfterAWhile(t *testing.T) {
	prior := followWait
	followWait = 200 * time.Millisecond
	t.Cleanup(func() { followWait = prior })
	link, says, told := anApp(t)
	says <- plays("1", 40)
	for range 2 {
		if p, err := link.Now(t.Context()); err != nil || p == nil || len(told) > 0 {
			t.Fatalf("a fresh word: %+v, %v, and it was told %d things", p, err, len(told))
		}
	}
	for _, c := range []struct {
		what, answer string
		at           time.Duration // less than 0 when nothing plays
		err          error
	}{
		{"it plays on", plays("1", 300), 300 * time.Second, nil},
		{"nothing plays", `[[4,["nowPlaying",{"listId":"RQ"}]]]`, -1, nil},
		{"no answer", "", -1, ErrSilent},
	} {
		link.mu.Lock()
		next := link.changed
		link.mu.Unlock()
		says <- plays("1", 100)
		<-next
		link.mu.Lock()
		link.at = link.at.Add(-2 * time.Minute)
		link.mu.Unlock()
		asked := make(chan string, 1)
		go func() {
			select {
			case sent := <-told:
				asked <- sent.Get("req0__sc")
				if c.answer != "" {
					says <- c.answer
				}
			case <-time.After(5 * time.Second):
				asked <- "nothing"
			}
		}()
		p, err := link.Now(t.Context())
		if command := <-asked; command != "getNowPlaying" {
			t.Errorf("%s: it was told %s", c.what, command)
		}
		if !errors.Is(err, c.err) || (p == nil) != (c.at < 0) || p != nil && (p.Position < c.at || p.Position > c.at+10*time.Second) {
			t.Errorf("%s: %+v, %v", c.what, p, err)
		}
	}
}

// A jump goes to the app over its link, and is done once the app says that it's there.
func TestFollowYouTubeJumps(t *testing.T) {
	link, says, told := anApp(t)
	says <- plays("1", 40)
	if p, err := link.Now(t.Context()); err != nil || p == nil {
		t.Fatal(p, err)
	}
	done := make(chan error, 1)
	go func() { done <- link.Seek(t.Context(), 300*time.Second) }()
	if sent := <-told; sent.Get("req0__sc") != "seekTo" || sent.Get("req0_newTime") != "300" {
		t.Errorf("sent %v", sent)
	}
	says <- plays("3", 40)
	says <- plays("1", 301)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if p, err := link.Now(t.Context()); err != nil || p.State != "playing" || p.Position < 301*time.Second || p.Position > 310*time.Second {
		t.Errorf("after it: %+v, %v", p, err)
	}
}

// An ad has a clock of its own: there's no jump in it. One that the app never speaks of again isn't taken as done, not
// even one back to near where the app said last that it was, a while ago.
func TestFollowYouTubeDoesNotJumpBlindly(t *testing.T) {
	prior := followWait
	followWait = 200 * time.Millisecond
	t.Cleanup(func() { followWait = prior })
	for _, c := range []struct {
		state   string
		ago, to time.Duration
		want    string
		sent    int
	}{
		{"1081", 0, 300 * time.Second, "an ad plays on the TV; try again after it", 0},
		{"1", 0, 300 * time.Second, "the TV's YouTube app didn't say that it jumped", 1},
		{"1", 100 * time.Second, 42 * time.Second, "the TV's YouTube app didn't say that it jumped", 1},
	} {
		link, says, told := anApp(t)
		says <- plays(c.state, 40)
		if p, err := link.Now(t.Context()); err != nil || p == nil {
			t.Fatal(p, err)
		}
		link.mu.Lock()
		link.at = link.at.Add(-c.ago)
		link.mu.Unlock()
		if err := link.Seek(t.Context(), c.to); err == nil || err.Error() != c.want {
			t.Errorf("state %s, %s ago, to %s: %v", c.state, c.ago, c.to, err)
		}
		if sent := len(told); sent != c.sent {
			t.Errorf("state %s, %s ago, to %s: sent %d", c.state, c.ago, c.to, sent)
		}
	}
}
