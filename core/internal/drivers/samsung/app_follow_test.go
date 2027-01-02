//go:build linux || darwin

package samsung

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
	simtv "github.com/eyadsibai/rimokon/core/internal/sim/samsung"
	"github.com/eyadsibai/rimokon/core/internal/sim/simtest"
)

// lounge is YouTube's, for a test: its app plays one video on the simulated TV's screen, does as it's told and says so.
type lounge struct {
	mu    sync.Mutex
	links int
	told  []string
	now   chan string // the state that it goes to
}

const aVideo = "dQw4w9WgXcQ"

func serveLounge(t *testing.T) *lounge {
	t.Helper()
	l := &lounge{now: make(chan string, 8)}
	l.now <- "1" // it plays
	srv := httptest.NewServer(l)
	old := youtube.Lounge
	youtube.Lounge = srv.URL
	t.Cleanup(func() { youtube.Lounge = old; srv.CloseClientConnections(); srv.Close() })
	return l
}

// did is how many links there were to it, and what it was told.
func (l *lounge) did() (links int, told []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.links, slices.Clone(l.told)
}

func (l *lounge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	say := func(events string) {
		fmt.Fprintf(w, "%d\n%s\n", len(events), events)
		w.(http.Flusher).Flush()
	}
	switch rid := r.URL.Query().Get("RID"); {
	case r.PostForm.Get("screen_ids") == simtv.Screen:
		l.mu.Lock()
		l.links++
		l.mu.Unlock()
		io.WriteString(w, `{"screens": [{"screenId": "`+simtv.Screen+`", "loungeToken": "tok"}]}`)
	case rid == "1":
		say(`[[0,["c","SID1"]],[1,["S","GS1"]]]`)
	case rid == "rpc":
		for n := 2; ; n++ {
			select {
			case state := <-l.now:
				say(fmt.Sprintf(`[[%d,["nowPlaying",{"videoId":"%s","state":"%s","currentTime":"12.5"}]]]`, n, aVideo, state))
			case <-r.Context().Done():
				return
			}
		}
	case rid != "":
		command := r.PostForm.Get("req0__sc")
		l.mu.Lock()
		l.told = append(l.told, command)
		l.mu.Unlock()
		l.now <- map[string]string{"play": "1", "pause": "2"}[command]
	default:
		http.NotFound(w, r)
	}
}

// followed is a link to what plays on a simulated TV that nobody has paired with.
func followed(t *testing.T) (*simtv.Sim, device.AppLink) {
	t.Helper()
	simtest.Alone(t)
	fresh(t, "")
	tv, err := simtv.Start(simtv.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tv.Close() })
	link, err := New(device.Config{Kind: "samsung", Host: tv.Host()}).(*Driver).FollowApp(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { link.Close() })
	return tv, link
}

func shows(t *testing.T, tv *simtv.Sim, app string) {
	t.Helper()
	if err := tv.Set(map[string]any{"app": app}); err != nil {
		t.Fatal(err)
	}
}

const netflix = "3201907018807"

// A Samsung says what YouTube plays while that's on its screen, and nothing of any other app. It isn't paired with
// for that, and gets no key: a key would go to whatever is on the screen by then.
func TestASamsungSaysWhatYouTubePlays(t *testing.T) {
	l := serveLounge(t)
	tv, link := followed(t)
	nothing := func(when string) {
		t.Helper()
		if now, err := link.Now(t.Context()); now != nil || err != nil {
			t.Errorf("%s: it plays %+v, %v", when, now, err)
		}
	}
	nothing("no app is on")
	shows(t, tv, netflix)
	nothing("Netflix is on")
	err := link.Tell(t.Context(), false)
	if links, _ := l.did(); err == nil || links != 0 {
		t.Errorf("Netflix is on, and it took a pause; %d links to YouTube", links)
	}

	shows(t, tv, youTube)
	now, err := link.Now(t.Context())
	if err != nil || now == nil || now.State != "playing" || now.ID != aVideo || now.App != "YouTube" {
		t.Fatalf("YouTube plays, and it's %+v, %v", now, err)
	}
	for _, play := range []bool{false, true} {
		if err := link.Tell(t.Context(), play); err != nil {
			t.Fatal(err)
		}
		want := map[bool]string{true: "playing", false: "paused"}[play]
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			if now, err = link.Now(t.Context()); err == nil && now != nil && now.State == want {
				break
			}
			if time.Now().After(end) {
				t.Fatalf("told to play: %t, and it's %+v, %v", play, now, err)
			}
		}
	}

	shows(t, tv, netflix)
	nothing("Netflix is on again")
	if links, told := l.did(); !slices.Equal(told, []string{"pause", "play"}) || links != 1 {
		t.Errorf("YouTube was told %q over %d links", told, links)
	}
	if st := tv.State(); len(st.Keys) != 0 || len(st.Clients) != 0 || st.Prompts != 0 {
		t.Errorf("the TV was asked for a remote control: %+v", st)
	}
	if err := tv.Set(map[string]any{"power": "standby"}); err != nil {
		t.Fatal(err)
	}
	if now, err := link.Now(t.Context()); err == nil {
		t.Errorf("the TV is in standby, and it plays %+v", now)
	}
}

// Some say it on another port. One on which nobody names YouTube's screen says nothing of what plays.
func TestWhereASamsungNamesYouTubesScreen(t *testing.T) {
	old := dialPorts
	t.Cleanup(func() { dialPorts = old })
	for name, c := range map[string]struct {
		says  string
		plays bool
	}{
		"on the other port": {"<service><state>running</state><additionalData><screenId>" + simtv.Screen + "</screenId></additionalData></service>", true},
		"without a screen":  {"<service><state>running</state></service>", false},
		"as it ends":        {"<service><state>stopped</state><additionalData><screenId>" + simtv.Screen + "</screenId></additionalData></service>", false},
		"in other words":    {"no", false},
	} {
		t.Run(name, func(t *testing.T) {
			l := serveLounge(t)
			tv, link := followed(t)
			shows(t, tv, youTube)
			on, err := net.Listen("tcp", net.JoinHostPort(tv.Host(), "0"))
			if err != nil {
				t.Fatal(err)
			}
			srv := &httptest.Server{Listener: on, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/ws/apps/YouTube" || r.Header.Get("Origin") != "https://www.youtube.com" {
					http.Error(w, "", http.StatusForbidden)
					return
				}
				io.WriteString(w, c.says)
			})}}
			srv.Start()
			defer srv.Close()
			_, port, _ := net.SplitHostPort(on.Addr().String())
			dialPorts = []string{"9197", port} // the first has no such page
			now, err := link.Now(t.Context())
			if c.plays != (now != nil) || c.plays != (err == nil) {
				t.Errorf("it plays %+v, %v", now, err)
			}
			if links, _ := l.did(); !c.plays && (links != 0 || link.Tell(t.Context(), false) == nil) {
				t.Errorf("it took a pause, over %d links", links)
			}
		})
	}
}
