//go:build linux || darwin

package lg

import (
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	lgsim "github.com/eyadsibai/rimokon/core/internal/sim/lg"
	"github.com/eyadsibai/rimokon/core/internal/sim/simtest"
)

// followedTV is a link to what the app on a simulated LG plays.
func followedTV(t *testing.T, opts lgsim.Options) (*lgsim.Sim, device.AppLink) {
	t.Helper()
	simtest.Alone(t)
	ownConfig(t)
	t.Setenv("RIMOKON_LG_HOST", "")
	opts.PromptTime = time.Millisecond
	sim, err := lgsim.Start(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sim.Close() })
	setUp(t, tvConf{name: "living", host: sim.Host()}) // its key is kept for a TV in the settings
	d := New(device.Config{Name: "living", Kind: "lg", Host: sim.Host()}).(*Driver)
	d.PromptTo(io.Discard)
	if s, err := d.Connect(t.Context(), device.PairIfNeeded); err != nil {
		t.Fatal(err)
	} else {
		s.Close()
	}
	link, err := d.FollowApp(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { link.Close() })
	return sim, link
}

func changeTV(t *testing.T, sim *lgsim.Sim, changes map[string]any) {
	t.Helper()
	if err := sim.Set(changes); err != nil {
		t.Fatal(err)
	}
}

func playsNow(t *testing.T, link device.AppLink) *device.Playing {
	t.Helper()
	now, err := link.Now(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return now
}

// tellApp has it play on or pause, and waits until the TV says that it has.
func tellApp(t *testing.T, link device.AppLink, play bool) *device.Playing {
	t.Helper()
	if err := link.Tell(t.Context(), play); err != nil {
		t.Fatal(err)
	}
	var now *device.Playing
	waitUntil(t, "the app has done it", func() bool {
		now = playsNow(t, link)
		return now != nil && now.State == map[bool]string{true: "playing", false: "paused"}[play]
	})
	return now
}

// From webOS 7 on the TV says it of the app on its screen, whichever that is.
func TestWhatTheAppOnAnLGPlays(t *testing.T) {
	sim, link := followedTV(t, lgsim.Options{SaysPlaying: true})
	film := func(state, id string) map[string]any {
		return map[string]any{"app": "netflix", "state": state, "id": id}
	}
	changeTV(t, sim, map[string]any{"app": "netflix"})
	if now := playsNow(t, link); now != nil {
		t.Errorf("Netflix shows its list, and it plays %+v", now)
	}
	changeTV(t, sim, map[string]any{"playing": film("loaded", "_1")})
	if now := playsNow(t, link); now == nil || now.State != "starting" {
		t.Errorf("a film is loaded, and it's %+v", now)
	}
	changeTV(t, sim, map[string]any{"playing": film("playing", "_1")})
	was := playsNow(t, link)
	if was == nil || *was != (device.Playing{App: "netflix", ID: "_1", State: "playing", Position: -1}) {
		t.Fatalf("a film plays, and it's %+v", was)
	}
	if now := tellApp(t, link, false); now.ID != was.ID {
		t.Errorf("paused, it's %+v", now)
	}

	// The screen saver comes by itself over what's paused. It's the same film behind it, which plays on.
	changeTV(t, sim, map[string]any{"power": "Screen Saver"})
	if now := playsNow(t, link); now == nil || now.State != "paused" || now.ID != "_1" {
		t.Errorf("behind the screen saver, it's %+v", now)
	}
	tellApp(t, link, true)

	// Something else is on by then
	changeTV(t, sim, map[string]any{"playing": film("paused", "_2")})
	if now := playsNow(t, link); now == nil || now.ID == was.ID {
		t.Errorf("another film is paused, and it's %+v", now)
	}
	changeTV(t, sim, map[string]any{"app": "com.webos.app.home"})
	if now := playsNow(t, link); now != nil {
		t.Errorf("on the Home screen, it plays %+v", now)
	}
	changeTV(t, sim, map[string]any{"power": "Screen Saver"})
	if now := playsNow(t, link); now != nil {
		t.Errorf("the screen saver is over the Home screen, and it plays %+v", now)
	}
	sim.Close()
	if now, err := link.Now(t.Context()); err == nil {
		t.Errorf("the TV is gone, and it plays %+v", now)
	}
}

// An app that just starts to play has no name yet, and another one may be listed before the one that plays.
func TestTheListOfWhatAnLGPlays(t *testing.T) {
	for said, want := range map[string]*device.Playing{
		`{}`: nil, `{"foregroundAppInfo": []}`: nil, `{"foregroundAppInfo": "no"}`: nil,
		`{"foregroundAppInfo": [{"playState": "starting", "type": "media", "mediaId": "_1", "windowId": ""}]}`:   {ID: "_1", State: "starting", Position: -1},
		`{"foregroundAppInfo": [{"appId": "a", "playState": "paused"}, {"appId": "b", "playState": "playing"}]}`: {App: "b", State: "playing", Position: -1},
		`{"foregroundAppInfo": [{"appId": "a", "playState": "unloaded"}]}`:                                       {App: "a", State: "unloaded", Position: -1},
	} {
		v, err := jsonv.LoadText([]byte(said))
		if err != nil {
			t.Fatal(err)
		}
		if got := foregroundMedia(jsonv.AsObject(v)); (got == nil) != (want == nil) || got != nil && *got != *want {
			t.Errorf("%s: %+v", said, got)
		}
	}
}

// Before webOS 7 only the YouTube app says it, over YouTube's link. There's one link for the whole call, as the
// TV shows a notice for each.
func TestAnOlderLGSaysWhatYouTubePlays(t *testing.T) {
	said := make(chan []any, 8)
	video := func(state string) map[string]any {
		return map[string]any{"videoId": askedVideo, "state": state, "currentTime": "12.5", "duration": "100"}
	}
	f := &fakeLounge{streams: []func(http.ResponseWriter, *http.Request){func(w http.ResponseWriter, r *http.Request) {
		send(w, ev(3, "nowPlaying", video("1")))
		for n := 4; ; n++ {
			select {
			case data := <-said:
				send(w, ev(n, data[0].(string), data[1]))
			case <-r.Context().Done():
				return
			}
		}
	}}}
	f.onSend = func(s loungeSent) {
		said <- []any{"onStateChange", video(map[string]string{"play": "1", "pause": "2"}[s.command])}
	}
	serveLounge(t, f)
	sim, link := followedTV(t, lgsim.Options{})
	changeTV(t, sim, map[string]any{"app": "netflix"})
	if now := playsNow(t, link); now != nil || f.tokens != 0 {
		t.Errorf("Netflix is on, and it plays %+v, with %d links to YouTube", now, f.tokens)
	}
	resp, err := http.Post(fmt.Sprintf("http://%s:%d/apps/YouTube", sim.Host(), dialPort), "text/plain", nil) // as a phone opens it
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	now := playsNow(t, link)
	if now == nil || now.State != "playing" || now.ID != askedVideo {
		t.Fatalf("YouTube plays, and it's %+v", now)
	}
	if now = tellApp(t, link, false); now.ID != askedVideo || now.Position != 12500*time.Millisecond {
		t.Errorf("paused, it's %+v", now)
	}
	tellApp(t, link, true)
	changeTV(t, sim, map[string]any{"app": "netflix"})
	if now := playsNow(t, link); now != nil {
		t.Errorf("Netflix is on again, and it plays %+v", now)
	}
	if f.tokens != 1 {
		t.Errorf("%d links to YouTube for one call", f.tokens)
	}
	if got := sim.State().Media; len(got) != 0 {
		t.Errorf("the TV was told %v, which would go to any app", got)
	}
}

// YouTube that was opened on the TV and has no link to give says nothing: that's an error, and no guess.
func TestAnOlderLGWhoseYouTubeDoesntAnswer(t *testing.T) {
	serveLounge(t, &fakeLounge{})
	sim, link := followedTV(t, lgsim.Options{})
	changeTV(t, sim, map[string]any{"app": youtubeApp})
	if now, err := link.Now(t.Context()); err == nil {
		t.Errorf("it plays %+v", now)
	}
	if link.Tell(t.Context(), false) == nil {
		t.Error("it took a pause")
	}
}
