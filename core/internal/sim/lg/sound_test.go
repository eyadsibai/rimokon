//go:build linux || darwin

package lg

import (
	"bytes"
	"encoding/binary"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/sim/simtest"
)

// wavSays is a WAV stream of so many bytes, whose header says how many there are; 1000 are a second.
func wavSays(says, has int) []byte {
	n := binary.LittleEndian
	h := n.AppendUint32(append(n.AppendUint32([]byte("RIFF"), uint32(36+says)), "WAVEfmt "...), 16)
	h = n.AppendUint16(n.AppendUint16(h, 1), 1)
	h = n.AppendUint32(n.AppendUint32(h, 1000), 1000)
	h = n.AppendUint16(n.AppendUint16(h, 1), 8)
	return append(n.AppendUint32(append(h, "data"...), uint32(says)), make([]byte, has)...)
}

// soundTV is a simulated LG that takes sound as a real one does, only faster, and has been handed this.
func soundTV(t *testing.T, opts Sound, kind string, body []byte, length bool) *Sim {
	t.Helper()
	simtest.Turn(t)
	opts.Takes = 200 * time.Millisecond
	s, err := Start(Options{DLNA: true, Sound: &opts})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", kind)
		if length {
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
			return
		}
		w.Header().Set("Connection", "close")
		w.Header().Set("Transfer-Encoding", "identity")
		w.Write(body)
	}))
	t.Cleanup(media.Close)
	askDMR(t, s, "SetAVTransportURI", "<CurrentURI>"+media.URL+"/sound</CurrentURI><CurrentURIMetaData>"+
		html.EscapeString("<upnp:class>object.item.audioItem</upnp:class>")+"</CurrentURIMetaData>")
	return s
}

func TestWhatItDoesWithSoundIsARealLGs(t *testing.T) {
	bytesOf := func(s string) []byte { return []byte(s + strings.Repeat(".", 4000)) }
	for _, c := range []struct {
		name, kind string
		body       []byte
		length     bool // the server says it
		fails      string
		plays      bool
		lasts      string // by the TV
		stops      time.Duration
	}{
		{name: "an MP3 file", kind: "audio/mpeg", body: bytesOf("ID3"), length: true, plays: true, lasts: "NOT_IMPLEMENTED"},
		{name: "a FLAC file", kind: "audio/x-flac", body: bytesOf("fLaC"), length: true, plays: true, lasts: "NOT_IMPLEMENTED"},
		{name: "a WAV file", kind: "audio/x-wav", body: wavSays(1000, 1000), length: true, plays: true, lasts: "0:00:01", stops: time.Second},
		{name: "an MP3 stream", kind: "audio/mpeg", body: bytesOf("ID3")},
		{name: "a FLAC stream", kind: "audio/flac", body: bytesOf("fLaC")},
		{name: "a WAV stream", kind: "audio/wav", body: wavSays(2000, 2000), plays: true, lasts: "0:00:02", stops: 2 * time.Second},
		{name: "a WAV stream with less than it says", kind: "audio/wav", body: wavSays(9000, 1000), plays: true, lasts: "0:00:09", stops: time.Second},
		{name: "a WAV stream with more than it says", kind: "audio/wav", body: wavSays(1000, 9000), plays: true, lasts: "0:00:01", stops: time.Second},
		{name: "a type that it doesn't list", kind: "audio/opus", body: bytesOf("OggS"), length: true},
		{name: "a file of a type that fails", kind: "audio/flac", body: bytesOf("fLaC"), length: true, fails: "audio/flac"},
		{name: "nothing", kind: "audio/wav"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := soundTV(t, Sound{Fails: c.fails}, c.kind, c.body, c.length)
			answer := make(chan int, 1)
			go func() {
				status, _, _ := tellDMR(t, s, "Play", "<Speed>1</Speed>")
				answer <- status
			}()
			says := func(action, field string) string {
				reply, _ := askDMR(t, s, action, "")
				return replyField(reply, field)
			}
			eventually(t, "it to load", func() bool { return says("GetTransportInfo", "CurrentTransportState") == "TRANSITIONING" })
			if at := says("GetPositionInfo", "RelTime"); at != "0:00:00" {
				t.Errorf("it's at %s as it loads", at)
			}
			want, state := 500, "STOPPED"
			if c.plays {
				want, state = 200, "PLAYING"
			}
			if got := <-answer; got != want {
				t.Fatalf("it answered Play with %d, not %d", got, want)
			}
			if got := says("GetTransportInfo", "CurrentTransportState"); got != state {
				t.Errorf("it's %s, not %s", got, state)
			}
			if got := says("GetPositionInfo", "TrackDuration"); c.plays && got != c.lasts {
				t.Errorf("it says it's %s long, not %s", got, c.lasts)
			}
			if c.stops > 0 {
				began := time.Now()
				eventually(t, "its end", func() bool { return says("GetTransportInfo", "CurrentTransportState") == "STOPPED" })
				if took := time.Since(began); took < c.stops-300*time.Millisecond {
					t.Errorf("it stopped after %s, not %s", took, c.stops)
				}
			}
		})
	}
}

// Opus has the real one load without end, its Play unanswered, until it's told to stop.
func TestOpusNeverPlays(t *testing.T) {
	s := soundTV(t, Sound{}, "audio/x-ogg", []byte("OggS............................OpusHead"), true)
	answer := make(chan int, 1)
	go func() {
		status, _, _ := tellDMR(t, s, "Play", "<Speed>1</Speed>")
		answer <- status
	}()
	select {
	case got := <-answer:
		t.Fatalf("it answered %d", got)
	case <-time.After(time.Second):
	}
	if reply, _ := askDMR(t, s, "GetTransportInfo", ""); replyField(reply, "CurrentTransportState") != "TRANSITIONING" {
		t.Error(reply)
	}
	askDMR(t, s, "Stop", "")
	select {
	case <-answer:
	case <-time.After(5 * time.Second):
		t.Fatal("its Play has no answer after a Stop")
	}
	if reply, _ := askDMR(t, s, "GetTransportInfo", ""); replyField(reply, "CurrentTransportState") != "STOPPED" {
		t.Error(reply)
	}
}

// It lists what it plays as a real one does, and only with Options.Sound: others answer as they did.
func TestItListsWhatItPlays(t *testing.T) {
	for name, sound := range map[string]*Sound{"real": RealSound(), "not set": nil} {
		t.Run(name, func(t *testing.T) {
			simtest.Turn(t)
			s, err := Start(Options{DLNA: true, Sound: sound})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { s.Close() })
			p, err := dlna.FindPlayer(t.Context(), s.Host(), 0)
			if err != nil {
				t.Fatal(err)
			}
			types := p.Plays(t.Context())
			if sound == nil {
				if types != nil {
					t.Errorf("it lists %q", types)
				}
				return
			}
			for _, kind := range []string{"audio/l16", "audio/flac", "audio/x-wav", "video/x-matroska"} {
				if !slices.Contains(types, kind) {
					t.Errorf("no %s in %q", kind, types)
				}
			}
			resp, err := simtest.HTTP.Post("http://"+at(s, 1817)+"/dmr/control/ConnectionManager", "text/xml", nil)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(resp.Body)
			if resp.Body.Close(); resp.StatusCode != 500 || replyField(string(b), "errorCode") != "401" {
				t.Errorf("another action: %d %s", resp.StatusCode, b)
			}
		})
	}
}
