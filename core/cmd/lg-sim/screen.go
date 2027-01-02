//go:build linux || darwin

package main

import (
	_ "embed"
	"encoding/json"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strings"
	"sync"

	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

//go:embed screen.html
var screenPage string

const home = "com.webos.app.home"

// screen is a page with what's on the TV's screen, for somebody to watch, or to film: our own pictures of Rimokon show no
// real TV. It draws what programs did to the simulator. That only notes the keys it gets, so the Home screen is here: the
// arrows choose an app, and OK opens it.
type screen struct {
	sim  *lg.Sim
	name string

	mu   sync.Mutex
	keys int // so many of the TV's keys were looked at
	at   int // the app that's chosen on the Home screen
}

func newScreen(sim *lg.Sim, name string) *screen { return &screen{sim: sim, name: name} }

// shown is what's on it at one moment: nothing at all while it's off.
type shown struct {
	On     bool      `json:"on"`
	App    string    `json:"app"`              // the one in front
	Home   []string  `json:"home,omitempty"`   // the apps, on the Home screen
	At     int       `json:"at"`               // and the chosen one
	Search string    `json:"search,omitempty"` // what YouTube shows the results for
	Typing bool      `json:"typing"`           // the TV's keyboard is open, with this text
	Text   string    `json:"text"`
	Volume int       `json:"volume"`
	Muted  bool      `json:"muted"`
	Toasts int       `json:"toasts"` // so many short messages came, and the last one's text
	Toast  string    `json:"toast"`
	Alert  *lg.Alert `json:"alert,omitempty"` // one that waits for OK
	Film   string    `json:"film"`            // the address of the video that's cast to it; /film is the video
	Title  string    `json:"title"`           // which it came with, or its file's name
	Paused bool      `json:"paused"`
	Place  int       `json:"place"` // in the video, in seconds
}

// look is what the TV shows when its state is st.
func (s *screen) look(st lg.State) shown {
	s.mu.Lock()
	defer s.mu.Unlock()
	pressed := st.Keys[min(s.keys, len(st.Keys)):]
	s.keys = len(st.Keys)
	apps := s.sim.Launcher()
	if st.App != home {
		s.at = 0
	}
	for _, key := range pressed {
		if st.App != home {
			break
		}
		switch key {
		case "HOME":
			s.at = 0
		case "LEFT":
			s.at = max(s.at-1, 0)
		case "RIGHT":
			s.at = min(s.at+1, len(apps)-1)
		case "ENTER":
			st.App = apps[s.at]
			s.sim.Set(map[string]any{"app": st.App}) // one of its own, so it takes it
		}
	}
	if st.Power != "Active" {
		return shown{}
	}
	now := shown{On: true, App: s.sim.Title(st.App), Typing: st.Keyboard, Volume: st.Volume, Muted: st.Muted, Toasts: len(st.Toasts)}
	if st.App == home {
		now.At = s.at
		for _, id := range apps {
			now.Home = append(now.Home, s.sim.Title(id))
		}
	} else if now.App == "YouTube" {
		now.Search = st.YouTubeSearch
	}
	if st.Keyboard {
		now.Text = st.Text
	}
	if now.Toasts > 0 {
		now.Toast = st.Toasts[now.Toasts-1]
	}
	if len(st.Alerts) > 0 {
		now.Alert = &st.Alerts[len(st.Alerts)-1]
	}
	if d := st.DLNA; d != nil && (d.State == "PLAYING" || d.State == "PAUSED_PLAYBACK") {
		now.Film, now.Title, now.Paused, now.Place = d.URI, s.sim.Titled(), d.State != "PLAYING", s.sim.Played()
		if u, err := url.Parse(d.URI); now.Title == "" && err == nil {
			now.Title = strings.TrimSuffix(path.Base(u.Path), path.Ext(u.Path))
		}
	}
	return now
}

func (s *screen) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, strings.Replace(screenPage, "<title>", "<title>"+html.EscapeString(s.name), 1))
	case "/state":
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(s.look(s.sim.State()))
	case "/film":
		s.film(w, r)
	default:
		http.NotFound(w, r)
	}
}

// film is the video that the TV was given, fetched as the TV fetches it: from its own address, as the caster lets in no other.
func (s *screen) film(w http.ResponseWriter, r *http.Request) {
	d := s.sim.State().DLNA
	if d == nil || d.URI == "" {
		http.NotFound(w, r)
		return
	}
	link, err := url.Parse(d.URI)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	tv := netdial.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(s.sim.Host())}}
	(&httputil.ReverseProxy{
		Rewrite:   func(r *httputil.ProxyRequest) { r.Out.URL, r.Out.Host = link, link.Host },
		Transport: &http.Transport{DisableKeepAlives: true, DialContext: tv.DialContext},
	}).ServeHTTP(w, r)
}

// show serves the TV's screen at address, for this computer alone, and says where it is.
func show(sim *lg.Sim, name, address string) (string, error) {
	host, _, err := net.SplitHostPort(address)
	if err == nil {
		err = simkit.CheckHost(host, false)
	}
	if err != nil {
		return "", err
	}
	l, err := net.Listen("tcp4", address)
	if err != nil {
		return "", err
	}
	sim.VideosEnd() // as on a TV that somebody watches
	go http.Serve(l, newScreen(sim, name))
	return "http://" + l.Addr().String(), nil
}
