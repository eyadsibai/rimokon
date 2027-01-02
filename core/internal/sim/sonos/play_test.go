//go:build linux || darwin

package sonos

import (
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// shelf has a song, a radio station and things that no Sonos plays, and notes who asked.
type shelf struct {
	*httptest.Server
	mu    sync.Mutex
	asked []string // "127.0.0.1 GET /song.mp3 bytes=3-"
}

func newShelf(t *testing.T) *shelf {
	s := &shelf{}
	ends := make(chan struct{})
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		s.mu.Lock()
		s.asked = append(s.asked, strings.TrimSpace(host+" "+r.Method+" "+r.URL.Path+" "+r.Header.Get("Range")))
		s.mu.Unlock()
		switch r.URL.Path {
		case "/song.mp3":
			w.Header().Set("Content-Type", "audio/mpeg")
			http.ServeContent(w, r, "", time.Time{}, strings.NewReader(strings.Repeat("s", 1000)))
		case "/radio.mp3": // it has no end, so no length
			w.Header().Set("Content-Type", "audio/mpeg")
			if r.Method == "GET" {
				w.Write([]byte("sound"))
				w.(http.Flusher).Flush()
				select {
				case <-r.Context().Done():
				case <-ends:
				}
			}
		case "/film.mkv":
			w.Header().Set("Content-Type", "video/x-matroska")
			w.Write([]byte("film"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(func() { close(ends); s.Close() })
	return s
}

func (s *shelf) take() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	asked := s.asked
	s.asked = nil
	return asked
}

// next waits until somebody asks for something.
func (s *shelf) next(t *testing.T) []string {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if asked := s.take(); len(asked) > 0 {
			return asked
		}
		if time.Now().After(end) {
			t.Fatal("nobody asked for anything")
		}
	}
}

func newHouse(t *testing.T, names ...string) (*Household, map[string]*Sim) {
	t.Helper()
	rooms := map[string]*Sim{}
	var all []*Sim
	for _, name := range names {
		s := sonosOn(t, Options{Port: FreePort, Name: name})
		if err := s.Set(map[string]any{"playback": "STOPPED"}); err != nil {
			t.Fatal(err)
		}
		rooms[name], all = s, append(all, s)
	}
	return House(all...), rooms
}

const first = "<InstanceID>0</InstanceID>"

// told is the code of the refusal, or "" for a yes.
func told(t *testing.T, s *Sim, action, args string) string {
	t.Helper()
	status, _, body := ask(t, s, "POST", control["AVTransport"], `"`+avt+"#"+action+`"`, soapBody(avt, action, first+args))
	if status == 200 {
		return ""
	}
	_, code, _ := strings.Cut(body, "<errorCode>")
	code, _, _ = strings.Cut(code, "<")
	return code
}

func give(t *testing.T, s *Sim, uri, duration string) {
	t.Helper()
	meta := `&lt;DIDL-Lite&gt;&lt;item&gt;&lt;res protocolInfo="x" duration="` + duration + `"&gt;&lt;/res&gt;&lt;/item&gt;&lt;/DIDL-Lite&gt;`
	if code := told(t, s, "SetAVTransportURI", "<CurrentURI>"+uri+"</CurrentURI><CurrentURIMetaData>"+meta+"</CurrentURIMetaData>"); code != "" {
		t.Fatalf("SetAVTransportURI %s: %s", uri, code)
	}
	if code := told(t, s, "Play", "<Speed>1</Speed>"); code != "" {
		t.Fatalf("Play: %s", code)
	}
}

// until waits for the room to say state, and is where it is then.
func until(t *testing.T, s *Sim, state string) map[string]string {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		_, info := soapCall(t, s, "AVTransport", "GetTransportInfo", first)
		if info["CurrentTransportState"] == state {
			_, at := soapCall(t, s, "AVTransport", "GetPositionInfo", first)
			return at
		}
		if time.Now().After(end) {
			t.Fatalf("it's %s, want %s", info["CurrentTransportState"], state)
		}
	}
}

func same(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: %v, want %v", what, got, want)
	}
}

// The coordinator asks for the file, for all of its group, and the others follow it.
func TestPlay_AFileInAGroup(t *testing.T) {
	files := newShelf(t)
	house, room := newHouse(t, "Den", "Bath")
	house.Put("Den", "Bath")
	song := files.URL + "/song.mp3"
	give(t, room["Den"], song, "0:03:20")
	at := until(t, room["Den"], "PLAYING")
	same(t, "its address", at["TrackURI"], song)
	same(t, "its length", at["TrackDuration"], "0:03:20")
	den := room["Den"].Host()
	same(t, "what was asked for", files.take(), []string{den + " HEAD /song.mp3", den + " GET /song.mp3"})
	same(t, "what Bath asked for", room["Bath"].State().Fetches, []Fetch(nil))

	_, media := soapCall(t, room["Bath"], "AVTransport", "GetMediaInfo", first)
	same(t, "what Bath plays", media["CurrentURI"], "x-rincon:"+room["Den"].State().UID)
	for action, code := range map[string]string{"Play": "800", "Pause": "800", "Stop": "800", "Seek": "701",
		"SetAVTransportURI": "800"} {
		same(t, action+" at one that follows", told(t, room["Bath"], action, "<CurrentURI>"+song+"</CurrentURI>"), code)
	}

	same(t, "Pause", told(t, room["Den"], "Pause", ""), "")
	until(t, room["Den"], "PAUSED_PLAYBACK")
	until(t, room["Bath"], "PLAYING") // one that follows says so whatever happens
	same(t, "a second Pause", told(t, room["Den"], "Pause", ""), "701")
	same(t, "Seek", told(t, room["Den"], "Seek", "<Unit>REL_TIME</Unit><Target>0:01:40</Target>"), "")
	same(t, "Play", told(t, room["Den"], "Play", ""), "")
	same(t, "where it is", until(t, room["Den"], "PLAYING")["RelTime"], "0:01:40")
	same(t, "what was asked for", files.take(), []string{den + " GET /song.mp3 bytes=500-"})
	same(t, "Stop", told(t, room["Den"], "Stop", ""), "")
	same(t, "where it is", until(t, room["Den"], "STOPPED")["RelTime"], "0:00:00")
}

// A station has no length and no place to jump to, and only its own address takes it.
func TestPlay_ARadioStation(t *testing.T) {
	files := newShelf(t)
	_, room := newHouse(t, "Den")
	den := room["Den"]
	give(t, den, files.URL+"/radio.mp3", "0:03:20")
	until(t, den, "STOPPED")
	files.take()
	give(t, den, strings.Replace(files.URL, "http://", station, 1)+"/radio.mp3", "0:03:20")
	same(t, "its length", until(t, den, "PLAYING")["TrackDuration"], "0:00:00")
	same(t, "what was asked for", files.take(), []string{den.Host() + " GET /radio.mp3"})
	same(t, "Seek", told(t, den, "Seek", "<Unit>REL_TIME</Unit><Target>0:00:10</Target>"), "701")
	same(t, "Pause", told(t, den, "Pause", ""), "")
	same(t, "Play", told(t, den, "Play", ""), "")
	until(t, den, "PLAYING")
	same(t, "what was asked for", files.take(), []string{den.Host() + " GET /radio.mp3"})
}

func TestPlay_WhatItCantPlay(t *testing.T) {
	files := newShelf(t)
	_, room := newHouse(t, "Den")
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	for _, uri := range []string{files.URL + "/film.mkv", files.URL + "/nothing.mp3", gone.URL + "/song.mp3"} {
		give(t, room["Den"], uri, "0:03:20")
		until(t, room["Den"], "STOPPED")
	}
	same(t, "another kind of address", told(t, room["Den"], "SetAVTransportURI", "<CurrentURI>ftp://x/song.mp3</CurrentURI>"), "402")
	files.take()
	if err := room["Den"].Set(map[string]any{"blocked": true}); err != nil {
		t.Fatal(err)
	}
	give(t, room["Den"], files.URL+"/song.mp3", "0:03:20")
	until(t, room["Den"], "STOPPED")
	same(t, "what gets past a firewall", files.take(), []string(nil))
}

func TestPlay_ItEndsByItself(t *testing.T) {
	files := newShelf(t)
	_, room := newHouse(t, "Den")
	give(t, room["Den"], files.URL+"/song.mp3", "0:00:01")
	until(t, room["Den"], "PLAYING")
	until(t, room["Den"], "STOPPED")
	give(t, room["Den"], files.URL+"/song.mp3", "0:03:20")
	until(t, room["Den"], "PLAYING")
	room["Den"].Ends()
	until(t, room["Den"], "STOPPED")
}

// Those that a coordinator leaves play on, and the next one asks for the file. A room that leaves plays nothing.
func TestPlay_ThoseThatAreLeftPlayOn(t *testing.T) {
	files := newShelf(t)
	house, room := newHouse(t, "Den", "Bath", "Attic")
	house.Put("Den", "Bath", "Attic")
	give(t, room["Den"], files.URL+"/song.mp3", "0:03:20")
	until(t, room["Den"], "PLAYING")
	files.take()
	same(t, "Attic leaves", told(t, room["Attic"], "BecomeCoordinatorOfStandaloneGroup", ""), "")
	until(t, room["Attic"], "STOPPED")
	same(t, "Den leaves", told(t, room["Den"], "BecomeCoordinatorOfStandaloneGroup", ""), "")
	until(t, room["Den"], "STOPPED")
	same(t, "what Bath plays", until(t, room["Bath"], "PLAYING")["TrackURI"], files.URL+"/song.mp3")
	same(t, "the groups", house.Groups(), "Attic, Bath, Den")
	if asked := files.next(t)[0]; !strings.HasPrefix(asked, room["Bath"].Host()+" GET /song.mp3") {
		t.Errorf("the next one asked for is %s", asked)
	}
	for end := time.Now().Add(10 * time.Second); !room["Bath"].State().Fetches[0].Done; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("Bath never got the song: %+v", room["Bath"].State().Fetches)
		}
	}
}

// The two speakers of a stereo pair are one room: the second goes where the first goes.
func TestPlay_APairStaysTogether(t *testing.T) {
	house, room := newHouse(t, "Den", "Bath", "Bath R")
	house.Pair("Bath", "Bath R")
	same(t, "the groups", house.Groups(), "Bath, Den")
	same(t, "Bath joins", told(t, room["Bath"], "SetAVTransportURI", "<CurrentURI>x-rincon:"+room["Den"].State().UID+"</CurrentURI>"), "")
	same(t, "the groups", house.Groups(), "Den+Bath")
	_, said := soapCall(t, room["Den"], "ZoneGroupTopology", "GetZoneGroupState", "")
	if topology := said["ZoneGroupState"]; strings.Count(topology, "<ZoneGroup ") != 1 || strings.Count(topology, `Invisible="1"`) != 1 {
		t.Errorf("the topology: %s", topology)
	}
	same(t, "Bath leaves", told(t, room["Bath"], "BecomeCoordinatorOfStandaloneGroup", ""), "")
	same(t, "the groups", house.Groups(), "Bath, Den")
}
