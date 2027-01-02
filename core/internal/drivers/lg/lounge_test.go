package lg

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/urlopen"
	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

// loungeSent is one command a lounge link sent: its form and the link's session id.
type loungeSent struct {
	command, videoID, start, newTime, ofs, sid string
}

// fakeLounge is YouTube's lounge service: a token for any screen (unless it refuses), a link
// named SID1, the commands sent on it, and each listen (RID=rpc) answered by the next of
// streams; past them, a listen is held until the client goes.
type fakeLounge struct {
	mu      sync.Mutex
	refuses func(n int) bool // the nth token that it's asked for, from 1 (nil: none)
	tokens  int
	sent    []loungeSent
	unknown bool // it doesn't know the TV's app
	streams []func(w http.ResponseWriter, r *http.Request)
	listens int
	onSend  func(loungeSent)
}

// loungePiece is one piece of a lounge reply: its length, then the events.
func loungePiece(events ...[]any) string {
	b, _ := json.Marshal(events)
	return fmt.Sprintf("%d\n%s\n", len(b), b)
}

func ev(n int, name string, data any) []any { return []any{n, []any{name, data}} }

func (f *fakeLounge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/pairing/get_lounge_token_batch":
		f.mu.Lock()
		f.tokens++
		refuse := f.refuses != nil && f.refuses(f.tokens)
		f.mu.Unlock()
		if refuse {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if f.unknown {
			fmt.Fprint(w, `{"screens": []}`)
			return
		}
		fmt.Fprint(w, `{"screens": [{"screenId": "scr", "loungeToken": "tok"}]}`)
	case "/bc/bind":
		q := r.URL.Query()
		switch q.Get("RID") {
		case "1":
			if q.Get("name") != "Rimokon" { // the TV shows it
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			fmt.Fprint(w, loungePiece(ev(0, "c", "SID1"), ev(1, "S", "GS1"), ev(2, "loungeStatus", map[string]any{})))
		case "rpc":
			f.mu.Lock()
			var stream func(http.ResponseWriter, *http.Request)
			if f.listens < len(f.streams) {
				stream = f.streams[f.listens]
			}
			f.listens++
			f.mu.Unlock()
			if stream == nil {
				stream = hold()
			}
			stream(w, r)
		default:
			r.ParseForm()
			s := loungeSent{r.PostForm.Get("req0__sc"), r.PostForm.Get("req0_videoId"), r.PostForm.Get("req0_currentTime"),
				r.PostForm.Get("req0_newTime"), r.PostForm.Get("ofs"), q.Get("SID")}
			f.mu.Lock()
			f.sent = append(f.sent, s)
			onSend := f.onSend
			f.mu.Unlock()
			if onSend != nil {
				onSend(s)
			}
		}
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeLounge) sends() []loungeSent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]loungeSent(nil), f.sent...)
}

// send writes events on a listen as they'd come.
func send(w http.ResponseWriter, events ...[]any) {
	if len(events) > 0 {
		fmt.Fprint(w, loungePiece(events...))
	}
	w.(http.Flusher).Flush()
}

// endAfter is a listen that gives events and ends after d: a stream YouTube ended, not a
// link gone (that ends at once).
func endAfter(d time.Duration, events ...[]any) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		send(w, events...)
		select {
		case <-time.After(d):
		case <-r.Context().Done():
		}
	}
}

// hold is a listen that gives events and stays open until the client goes, or release.
func hold(events ...[]any) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		send(w, events...)
		<-r.Context().Done()
	}
}

// serveLounge serves f as YouTube's lounge for the length of the test.
func serveLounge(t *testing.T, f *fakeLounge) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	old := youtube.Lounge
	youtube.Lounge = srv.URL
	t.Cleanup(func() { youtube.Lounge = old })
}

// quickPlay shortens the waits for a video to play for the test.
func quickPlay(t *testing.T, re, wait time.Duration) {
	oldR, oldW := youtube.Resend, playWait
	youtube.Resend, playWait = re, wait
	t.Cleanup(func() { youtube.Resend, playWait = oldR, oldW })
}

// pacedLounge serves f as the simulated TV's lounge, with a hundredth of every wait for YouTube: the
// app is told again each tenth of a second, and has nine of them to play the video.
func pacedLounge(t *testing.T, f *fakeLounge) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	t.Setenv("RIMOKON_TEST_LOUNGE_URL", srv.URL)
	t.Setenv("RIMOKON_TEST_YOUTUBE_PACE", "0.01")
	t.Setenv("RIMOKON_NO_DISCOVERY", "1")
}

// onScreen has the TV show these apps, one at each look, and the last from then on.
func onScreen(t *testing.T, apps ...string) {
	old := peekApp
	t.Cleanup(func() { peekApp = old })
	peekApp = func(context.Context, tvConf, string) string {
		app := apps[0]
		if len(apps) > 1 {
			apps = apps[1:]
		}
		return app
	}
}

// playAsked plays askedVideo on the TV at 127.0.0.1, which is on, and has DIAL alone.
func playAsked(ctx context.Context, start int, say func(string)) error {
	w := youtubeWait{d: &Driver{port: "1"}, host: "127.0.0.1", say: say}
	return w.play(ctx, askedVideo, start)
}

const askedVideo = "C2Cq6MC0H5c"

// Asking "who's watching?", the app says nothing; then it plays another video; only the
// video asked for, playing, ends the wait. Each time it's asked again, and the viewer is
// told once why it's taking a while.
func TestPlayVideoSaysItAgainUntilTheAppPlaysIt(t *testing.T) {
	fastYoutube(t)
	serveDIAL(t, &fakeDIAL{running: true, screen: "scr"})
	onScreen(t, youtubeApp)
	quickPlay(t, 0, 20*time.Second)
	f := &fakeLounge{streams: []func(http.ResponseWriter, *http.Request){
		endAfter(1100 * time.Millisecond),
		endAfter(1100*time.Millisecond, ev(6, "nowPlaying", map[string]any{"videoId": "otherVideo1", "state": "1"})),
		hold(ev(7, "nowPlaying", map[string]any{"videoId": askedVideo, "state": "3"}),
			ev(8, "onStateChange", map[string]any{"state": "1"})),
	}}
	serveLounge(t, f)
	var said []string
	if err := playAsked(t.Context(), 42, func(s string) { said = append(said, s) }); err != nil {
		t.Fatal(err)
	}
	sent := f.sends()
	if len(sent) < 3 {
		t.Errorf("asked %d times: %+v", len(sent), sent)
	}
	for i, s := range sent {
		if s.command != "setPlaylist" || s.videoID != askedVideo || s.start != "42" || s.sid != "SID1" || s.ofs != fmt.Sprint(i) {
			t.Errorf("command %d: %+v", i, s)
		}
	}
	f.mu.Lock()
	listens := f.listens
	f.mu.Unlock()
	if listens != 3 {
		t.Errorf("listened %d times: another video playing, or the video buffering, ended the wait", listens)
	}
	if len(said) != 1 || !strings.Contains(said[0], "who's watching") {
		t.Errorf("said %q", said)
	}
}

// What it says when the video doesn't start. The account isn't to blame when YouTube can't be reached.
func TestPlayVideoGivesUpWithAReason(t *testing.T) {
	const notStarted = "the TV's YouTube app didn't start the video; if it asks who's watching, pick an account and try again"
	const unreachable = "can't reach YouTube to tell the TV what to play (HTTP Error 503: Service Unavailable); is this computer online?"
	gone := []func(http.ResponseWriter, *http.Request){endAfter(0)}
	for name, c := range map[string]struct {
		lounge *fakeLounge
		want   string
		soon   bool // long before its time is up
	}{
		"the app plays nothing":              {&fakeLounge{}, notStarted, false},
		"YouTube can't be reached":           {&fakeLounge{refuses: func(int) bool { return true }}, unreachable, true},
		"it can once, and then not any more": {&fakeLounge{refuses: func(n int) bool { return n > 1 }, streams: gone}, unreachable, false},
		"a link that ended, and another":     {&fakeLounge{refuses: func(n int) bool { return n > 2 }, streams: gone}, notStarted, false},
		"it can't for a moment":              {&fakeLounge{refuses: func(n int) bool { return n == 2 }, streams: gone}, notStarted, false},
	} {
		t.Run(name, func(t *testing.T) {
			fastYoutube(t)
			serveDIAL(t, &fakeDIAL{running: true, screen: "scr"})
			onScreen(t, youtubeApp)
			pacedLounge(t, c.lounge)
			began := time.Now()
			err := playAsked(t.Context(), 0, func(string) {})
			if _, ok := err.(youtubeError); !ok || err.Error() != c.want {
				t.Errorf("got %v", err)
			}
			if took := time.Since(began); (took < 800*time.Millisecond) != c.soon || took > 5*time.Second {
				t.Errorf("took %v", took)
			}
		})
	}
}

// A TV that's slow to say what's on holds nothing up: what the app says meanwhile counts.
func TestPlayVideoListensWhileItLooks(t *testing.T) {
	fastYoutube(t)
	serveDIAL(t, &fakeDIAL{running: true, screen: "scr"})
	onScreen(t, youtubeApp)
	looks := make(chan struct{}, 1)
	peekApp = func(ctx context.Context, _ tvConf, _ string) string { // onScreen puts it back
		looks <- struct{}{}
		<-ctx.Done()
		return ""
	}
	f := &fakeLounge{streams: []func(http.ResponseWriter, *http.Request){
		func(w http.ResponseWriter, r *http.Request) {
			<-looks
			hold(ev(6, "nowPlaying", map[string]any{"videoId": askedVideo, "state": "1"}))(w, r)
		},
	}}
	pacedLounge(t, f)
	t.Setenv("RIMOKON_TEST_YOUTUBE_PACE", "0.1") // it listens for 0.3 s at a time: longer than until the first look
	lookWait /= 10
	defer func() { lookWait *= 10 }()
	if err := playAsked(t.Context(), 0, func(string) {}); err != nil {
		t.Error(err)
	}
	if sent := f.sends(); len(sent) != 1 {
		t.Errorf("told %d times: %+v", len(sent), sent)
	}
}

// While it waits it looks at the TV. What's gone at two looks in a row ends it, and is left as it is. What a
// TV only stumbles over doesn't.
func TestPlayVideoLooksWhetherAnybodyIsThere(t *testing.T) {
	const more = 1 << 30
	for name, c := range map[string]struct {
		then func(*fakeDIAL) // once the app has been told the first time
		apps []string        // what's on the screen, look by look
		want error
	}{
		"closed":                         {then: func(d *fakeDIAL) { d.running = false }, want: errYTClosed},
		"closed, it says once":           {then: func(d *fakeDIAL) { d.stale = 1 }, want: errYTNotStarted},
		"another app":                    {apps: []string{youtubeApp, "netflix"}, want: errYTLeft},
		"another app, for a moment":      {apps: []string{youtubeApp, "netflix", youtubeApp}, want: errYTNotStarted},
		"the home screen":                {apps: []string{youtubeApp, homeApp}, want: errYTNotStarted},
		"no word of what's on":           {apps: []string{youtubeApp, ""}, want: errYTNotStarted},
		"never on the screen so far":     {apps: []string{"com.webos.app.livetv"}, want: errYTNotStarted},
		"off":                            {then: func(d *fakeDIAL) { d.errors = more }, want: errYTOff},
		"no answer, for a moment":        {then: func(d *fakeDIAL) { d.errors = 2 }, want: errYTNotStarted},
		"closed while the TV turned off": {then: func(d *fakeDIAL) { d.running, d.errors = false, 2 }, want: errYTClosed},
	} {
		t.Run(name, func(t *testing.T) {
			fastYoutube(t)
			d := &fakeDIAL{running: true, screen: "scr"}
			serveDIAL(t, d)
			if c.apps == nil {
				c.apps = []string{youtubeApp}
			}
			onScreen(t, c.apps...)
			told := 0
			f := &fakeLounge{}
			f.onSend = func(loungeSent) {
				if told++; told == 1 && c.then != nil {
					d.mu.Lock()
					defer d.mu.Unlock()
					c.then(d)
				}
			}
			pacedLounge(t, f)
			if err := playAsked(t.Context(), 0, func(string) {}); err != c.want {
				t.Errorf("got %v, want %v", err, c.want)
			}
			if got := d.requests(); len(got) != 0 {
				t.Errorf("DIAL got %q", got)
			}
		})
	}
}

// A link that ends because the viewer closed YouTube: it isn't started again. Before there was a link it
// is, as it may only be starting.
func TestPlayVideoDoesntOpenWhatWasClosed(t *testing.T) {
	t.Run("linked", func(t *testing.T) {
		fastYoutube(t)
		d := &fakeDIAL{running: true, screen: "scr"}
		serveDIAL(t, d)
		onScreen(t, youtubeApp)
		pacedLounge(t, &fakeLounge{streams: []func(http.ResponseWriter, *http.Request){
			func(http.ResponseWriter, *http.Request) {
				d.mu.Lock()
				defer d.mu.Unlock()
				d.running = false
			}}})
		if err := playAsked(t.Context(), 0, func(string) { t.Error("said something") }); err != errYTClosed {
			t.Errorf("got %v", err)
		}
		if got := d.requests(); len(got) != 0 {
			t.Errorf("DIAL got %q", got)
		}
	})
	t.Run("not linked", func(t *testing.T) {
		fastYoutube(t)
		d := &fakeDIAL{running: true, screen: "scr", stale: 1}
		serveDIAL(t, d)
		// Once YouTube was asked for the app, that goes away again for more than two looks
		pacedLounge(t, &fakeLounge{unknown: true, refuses: func(n int) bool {
			d.mu.Lock()
			defer d.mu.Unlock()
			if n == 1 {
				d.stale = 3
			}
			return false
		}})
		if err := playAsked(t.Context(), 0, func(string) {}); err != errYTUnknown {
			t.Errorf("got %v", err)
		}
		if got := d.requests(); !reflect.DeepEqual(got, []string{"POST", "POST"}) {
			t.Errorf("DIAL got %q", got)
		}
	})
}

// The caller's own end is no failure of the TV's.
func TestPlayVideoEndsWithItsCaller(t *testing.T) {
	fastYoutube(t)
	serveDIAL(t, &fakeDIAL{running: true, screen: "scr"})
	onScreen(t, youtubeApp)
	ctx, cancel := context.WithCancel(t.Context())
	f := &fakeLounge{onSend: func(loungeSent) { cancel() }}
	pacedLounge(t, f)
	if err := playAsked(ctx, 0, func(string) {}); err != context.Canceled {
		t.Errorf("got %v", err)
	}
}

// Of the videos asked for on a TV, the last one's turn is the one that counts.
func TestYoutubeTurn(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	first, other := takeYoutubeTurn("127.0.0.1"), takeYoutubeTurn("127.0.0.2")
	if first.passed() || other.passed() {
		t.Error("passed with no other video on that TV")
	}
	second := takeYoutubeTurn("127.0.0.1")
	if !first.passed() || second.passed() {
		t.Errorf("first passed: %v, second: %v", first.passed(), second.passed())
	}
	if notes, err := filepath.Glob(filepath.Join(dir, "rimokon-lg", "*")); err != nil || len(notes) != 2 {
		t.Errorf("%q, %v; want a note for each TV", notes, err)
	}
	// Nowhere to note it: it goes on, alone
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_RUNTIME_DIR", file)
	if lone := takeYoutubeTurn("127.0.0.1"); lone != (youtubeTurn{}) || lone.passed() {
		t.Errorf("a turn without a folder: %+v", lone)
	}
}

// Whoever runs rimokon youtube waits a little longer than youtube.Most. All its waits fit in that.
func TestYoutubeMost(t *testing.T) {
	const request, knocking, peeking, lookup = 5 * time.Second, 700 * time.Millisecond, 3 * time.Second, 5 * time.Second
	finding := lookup + 3*knocking
	on := request + knocking + peeking + time.Duration(dialRetries)*(dialRetryWait+request)
	if whole := finding + on + wakeWait + playWait; whole > youtube.Most {
		t.Errorf("finding the TV %v, whether it's on %v, waking it %v and playing the video %v: %v, over %v",
			finding, on, wakeWait, playWait, whole, youtube.Most)
	}
}

// The standing link's parameters: send uses them, under the lock, while there's a link;
// once the link ends, run clears them under the same lock (the race detector watches the
// sends going on meanwhile), and send says there's none.
func TestLinkParamsAreClearedUnderTheLock(t *testing.T) {
	fastYoutube(t)
	serveDIAL(t, &fakeDIAL{running: true, screen: "scr"})
	release := make(chan struct{})
	f := &fakeLounge{streams: []func(http.ResponseWriter, *http.Request){
		func(w http.ResponseWriter, r *http.Request) {
			send(w)
			select {
			case <-release: // the link is gone: the stream ends at once
			case <-r.Context().Done():
			}
		},
	}}
	serveLounge(t, f)
	link := newYoutubeLink("127.0.0.1", func(*youtubeLink, string, any) {})
	go link.run()
	t.Cleanup(link.stop)
	seek := urlopen.Form{"newTime", "5"}
	waitUntil(t, "a link", func() bool { return link.send("seekTo", seek) })
	if got := f.sends(); got[0] != (loungeSent{command: "seekTo", newTime: "5", ofs: "0", sid: "SID1"}) {
		t.Errorf("sent %+v", got)
	}
	stop := make(chan struct{})
	sending := make(chan struct{})
	go func() {
		defer close(sending)
		for {
			select {
			case <-stop:
				return
			default:
				link.send("seekTo", seek)
			}
		}
	}()
	link.stop()
	close(release)
	waitUntil(t, "the link's parameters cleared", func() bool {
		link.mu.Lock()
		defer link.mu.Unlock()
		return link.q == nil
	})
	close(stop)
	<-sending
	if link.send("seekTo", seek) {
		t.Error("sent with no link")
	}
}

// rimokon youtube notes what was on screen for rimokon close before it waits for the video:
// a caller that gives up on the wait can't lose it.
func TestPlayYouTubeNotesTheAppBeforeTheWait(t *testing.T) {
	fastYoutube(t)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	serveDIAL(t, &fakeDIAL{running: true, screen: "scr"})
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	quickPlay(t, youtube.Resend, 20*time.Second)
	asked := network(t, "", nil)
	oldPeek := peekPower
	knock = func(string) bool { return true }
	peekPower = func(context.Context, tvConf, string, string, bool) (string, string) {
		return "Active", "com.webos.app.hdmi3"
	}
	t.Cleanup(func() { peekPower = oldPeek })
	file := filepath.Join(config.StateDir(), "lg-previous.json")
	var noted []string
	f := &fakeLounge{streams: []func(http.ResponseWriter, *http.Request){
		hold(ev(3, "nowPlaying", map[string]any{"videoId": askedVideo, "state": "1"})),
	}}
	f.onSend = func(loungeSent) {
		data, _ := os.ReadFile(file)
		noted = append(noted, string(data))
	}
	serveLounge(t, f)
	d := &Driver{conf: tvConf{name: "den", host: "127.0.0.1"}, port: "3001"}
	if err := d.PlayYouTube(t.Context(), "https://youtu.be/"+askedVideo, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if len(noted) == 0 || !strings.Contains(noted[0], `"den": {"youtube.leanback.v4": {"prev": "com.webos.app.hdmi3"`) {
		t.Errorf("noted when the video was asked for: %q", noted)
	}
	if len(*asked) != 0 {
		t.Errorf("the TV was looked for: %q", *asked)
	}
	if got := takePrevious(d.conf, youtubeApp); got != "com.webos.app.hdmi3" {
		t.Errorf("rimokon close goes back to %q", got)
	}
}

// waitUntil polls ok for up to 10 s.
func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); {
		if time.Now().After(end) {
			t.Fatalf("no %s in 10 s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Each of a computer's remotes links as the same one every time, and the phone's as another: with one ID
// they would go on taking each other's place on the TV.
func TestEachRemoteHasItsOwnLink(t *testing.T) {
	id := func(whose string) string {
		t.Setenv(youtube.LinkOf, whose)
		return newYoutubeLink("127.0.0.1", nil).device
	}
	here, phone := id(""), id(".phone")
	if here == phone || id("") != here || id(".phone") != phone {
		t.Errorf("this computer's remote is %s, then %s; the phone's %s, then %s", here, id(""), phone, id(".phone"))
	}
}
