//go:build linux

package caster

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// An LG's YouTube app says what it plays, and takes a jump, over YouTube's own service (the lounge): the TV names its
// screen there, and a phone or Rimokon links to that screen. lounge stands in for the service, with the app that's on each
// screen. Rimokon gets to it as to YouTube: through the home's web proxy, and over TLS, for which the home trusts its
// certificate (Linux alone goes by SSL_CERT_FILE). What it says and takes is what Rimokon's own remote has been used with
// (drivers/lg/youtube.go); how a real TV's app puts the end of a video isn't on record, so here it just plays nothing.
type lounge struct {
	mu      sync.Mutex
	screens map[string]*loungeScreen
}

type loungeScreen struct {
	video, state string // the lounge's own words: "1" playing, "2" paused, "1081" an ad
	at           float64
	since        time.Time     // when it was there
	told         []string      // the commands it got
	changed      chan struct{} // closed when it does something else
}

const songLength = 100 // seconds, as youtubePlan's

func (s *loungeScreen) place() float64 {
	if s.state == "1" {
		return s.at + time.Since(s.since).Seconds()
	}
	return s.at
}

func (s *loungeScreen) does(video, state string, at float64) {
	s.video, s.state, s.at, s.since = video, state, at, time.Now()
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *loungeScreen) event(n int) any {
	said := map[string]any{}
	if s.video != "" {
		said = map[string]any{"videoId": s.video, "state": s.state, "currentTime": fmt.Sprintf("%.3f", s.place()), "duration": strconv.Itoa(songLength)}
	}
	return []any{n, []any{"nowPlaying", said}}
}

func (l *lounge) screen(id string) *loungeScreen {
	if l.screens[id] == nil {
		l.screens[id] = &loungeScreen{changed: make(chan struct{})}
	}
	return l.screens[id]
}

// does has the app on this screen do something by itself, or from the TV's own remote.
func (l *lounge) does(id, video, state string, at float64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.screen(id).does(video, state, at)
}

func (l *lounge) told(id string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.screen(id).told)
}

func (l *lounge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	q := r.URL.Query()
	say := func(events ...any) {
		b, _ := json.Marshal(events)
		fmt.Fprintf(w, "%d\n%s\n", len(b), b)
		w.(http.Flusher).Flush()
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/pairing/get_lounge_token_batch"):
		fmt.Fprintf(w, `{"screens": [{"loungeToken": %q}]}`, "token "+r.PostForm.Get("screen_ids"))
		return
	case !strings.HasSuffix(r.URL.Path, "/bc/bind"):
		http.NotFound(w, r) // the video's title, say
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.screen(strings.TrimPrefix(q.Get("loungeIdToken"), "token "))
	switch {
	case q.Get("RID") == "rpc": // it listens, for as long as it likes
		for n := 2; ; n++ {
			changed := s.changed
			say(s.event(n))
			l.mu.Unlock()
			select {
			case <-changed:
			case <-r.Context().Done():
			}
			l.mu.Lock()
			if r.Context().Err() != nil {
				return
			}
		}
	case q.Get("SID") == "":
		say([]any{0, []any{"c", "SID", "", 8}}, []any{1, []any{"S", "GS"}}, s.event(2))
		return
	}
	command, number := r.PostForm.Get("req0__sc"), func(name string) float64 {
		n, _ := strconv.ParseFloat(r.PostForm.Get("req0_"+name), 64)
		return n
	}
	switch command {
	case "setPlaylist":
		s.does(r.PostForm.Get("req0_videoId"), "1", number("currentTime"))
	case "seekTo":
		command += " " + r.PostForm.Get("req0_newTime")
		s.does(s.video, s.state, number("newTime"))
	case "pause", "play":
		s.does(s.video, map[string]string{"pause": "2", "play": "1"}[command], s.place())
	}
	s.told = append(s.told, command)
}

// youtube puts the lounge where this home looks for YouTube.
func (f *fixture) youtube() *lounge {
	f.t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(f.t, err)
	about := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"www.youtube.com"}, IsCA: true, BasicConstraintsValid: true,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour)}
	cert, err := x509.CreateCertificate(rand.Reader, about, about, key.Public(), key)
	must(f.t, err)
	l := &lounge{screens: map[string]*loungeScreen{}}
	site := httptest.NewUnstartedServer(l)
	site.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{cert}, PrivateKey: key}}}
	site.StartTLS()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != "www.youtube.com:443" {
			http.Error(w, "nobody is there", http.StatusBadGateway)
			return
		}
		there, err := net.Dial("tcp", site.Listener.Addr().String())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		here, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			there.Close()
			return
		}
		io.WriteString(here, "HTTP/1.1 200 OK\r\n\r\n")
		go func() { io.Copy(there, here); there.Close() }()
		go func() { io.Copy(here, there); here.Close() }()
	}))
	f.t.Cleanup(func() {
		for _, s := range []*httptest.Server{proxy, site} {
			s.CloseClientConnections()
			s.Close()
		}
	})
	f.File("youtube.pem", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert})), 0o600)
	f.Home = f.With("HTTPS_PROXY="+proxy.URL, "https_proxy="+proxy.URL, "SSL_CERT_FILE="+f.Path("youtube.pem"))
	return l
}

// lgTV is a simulated LG that's paired with this home, and its table in the settings.
func (f *fixture) lgTV(name string) (*contract.Sim, string) {
	f.t.Helper()
	tv := contract.NewSim(f.t, func() (contract.Simulator, error) {
		return lg.Start(lg.Options{Host: contract.Loopback(f.t, lg.Ports...)})
	})
	line := table(name, "lg", tv.Host(), "mac = '"+lg.DefaultMAC+"'")
	f.ConfigTOML("default = '" + name + "'\n" + line)
	f.Run("rimokon", "-t", name, "vol").Want(0, "12\n", "Accept the pairing prompt on the TV...\n")
	return tv, line
}

func screenOf(tv *contract.Sim) string {
	var state lg.State
	tv.State(&state)
	return state.DIAL.Screen
}

// An LG's own app says where it is and takes a jump, a re-sync with the others too. It's done once its video is.
func TestBroadcastInAnLGsOwnApp(t *testing.T) {
	if contract.OneLoopback() {
		t.Skip(contract.TwoSimulators)
	}
	f := newFixture(t, "living")
	f.realProgram()
	tube := f.youtube()
	den, line := f.lgTV("den")
	f.ConfigTOML("default = 'living'\n" + table("living", "dlna", f.tv.Host()) + line)
	f.setPlan(youtubePlan())
	f.ok("play", youtubeLink, "--all")
	tvs := f.groupStates(object{"living": "playing", "den": "playing"})
	equal(t, []any{tvs["living"]["mode"], tvs["den"]["mode"]}, []any{"stream", "tvapp"})
	f.says("den", inItsApp)
	screen := screenOf(den)
	place := func(name string) int {
		for _, row := range list(f.status()["group"]) {
			if r := obj(row); r["name"] == name {
				return num(r["position"])
			}
		}
		return -1
	}
	f.ok("seek", "30")
	if at := place("den"); at < 30 || at > 40 {
		t.Errorf("den is at %d", at)
	}
	// Somebody moves it with the TV's own remote, and a re-sync takes it back to the others
	tube.does(screen, "dQw4w9WgXcQ", "1", 70)
	f.Until("den's new place", func() bool { return place("den") >= 70 })
	f.ok("resync")
	if den, living := place("den"), place("living"); den < living-3 || den > living+5 {
		t.Errorf("den is at %d, and living at %d", den, living)
	}
	if told := tube.told(screen); len(told) != 3 || told[0] != "setPlaylist" || told[1] != "seekTo 30" || !strings.HasPrefix(told[2], "seekTo ") {
		t.Errorf("the app was told %q", told)
	}
	// Paused there, and it goes on from here
	tube.does(screen, "dQw4w9WgXcQ", "2", 50)
	f.groupStates(object{"living": "playing", "den": "paused"})
	f.ok("resume")
	var state lg.State
	if den.State(&state); !slices.Equal(state.Media, []string{"play"}) {
		t.Errorf("the TV was told %q", state.Media)
	}
	tube.does(screen, "dQw4w9WgXcQ", "1", songLength-2) // (the two simulators don't know of each other)
	f.Until("its last place", func() bool { return place("den") >= songLength-2 })
	tube.does(screen, "", "", 0)
	f.says("den", "finished ")
	f.ok("stop")
	if told := tube.told(screen); slices.Contains(told, "stop") {
		t.Errorf("an app that had done was told %q", told)
	}
}

// A broadcast that only such a TV plays ends by itself once the TV is off.
func TestBroadcastEndsWhenItsOnlyLGIsTurnedOff(t *testing.T) {
	f := bareFixture(t)
	f.realProgram()
	f.youtube()
	den, line := f.lgTV("den")
	f.ConfigTOML("default = 'den'\n" + line)
	t.Cleanup(f.end)
	f.ok("play", "--all", youtubeLink)
	f.says("den", inItsApp)
	den.Set(object{"power": "off"})
	f.Until("the broadcast to end", func() bool { return f.status()["state"] == "stopped" })
	f.says("den", wentOff)
}
