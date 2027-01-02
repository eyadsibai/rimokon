//go:build linux || darwin

package dlna

import (
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/sim/simtest"
)

func TestInProcessControls(t *testing.T) {
	simtest.Turn(t)
	var captured []string
	s, err := Start(Options{AfterSOAP: func(action, body string) { captured = append(captured, action, body) }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("movie")) }))
	t.Cleanup(media.Close)
	if st := s.State(); st.Name != defaultName || st.Power != "on" || st.Volume != 20 || st.Muted {
		t.Fatalf("initial state %+v", st)
	}
	if s.Port() != s.ControlPort() {
		t.Fatal("state is on a separate port")
	}
	do := func(action, body string) string {
		t.Helper()
		status, response := s.Do(action, body)
		if status != 200 {
			t.Fatalf("%s: %d %s", action, status, response)
		}
		return response
	}
	body := `<CurrentURI>` + media.URL + `/movie</CurrentURI><CurrentURIMetaData>&lt;res duration="0:00:30"&gt;movie&lt;/res&gt;</CurrentURIMetaData>`
	do("SetAVTransportURI", body)
	if !slices.Equal(captured, []string{"SetAVTransportURI", body}) {
		t.Fatalf("SOAP observer received %q", captured)
	}
	s.ClockStands(true)
	do("Play", "")
	do("Seek", "<Unit>REL_TIME</Unit><Target>0:00:09</Target>")
	time.Sleep(1100 * time.Millisecond)
	if s.State().Position != 9 || !strings.Contains(do("GetPositionInfo", ""), "<RelTime>0:00:09</RelTime>") {
		t.Fatalf("clock moved: %+v", s.State())
	}
	do("Pause", "")
	do("Play", "")
	before := s.State()
	if before.Position != 9 || len(before.Fetches) != 1 {
		t.Fatalf("resume restarted playback: %+v", before)
	}
	s.Ends(29)
	after := s.State()
	if after.Position != 29 || after.State != "STOPPED" || !slices.Equal(before.Actions, after.Actions) {
		t.Fatalf("self-stopped player: %+v", after)
	}
	s.ClockStands(false)
	if s.State().Position != 0 {
		t.Fatal("default stopped position did not return")
	}
	if err := s.Set(map[string]any{"power": "off", "refuse": "yes", "clear": 1}); err != nil {
		t.Fatal(err)
	}
	state := s.State()
	if state.Power != "off" || !state.Refuse || state.State != "NO_MEDIA_PRESENT" || len(state.Actions) != 0 || len(state.Fetches) != 0 {
		t.Fatalf("direct state change %+v", state)
	}
}

func TestExclusivePort(t *testing.T) {
	simtest.Turn(t)
	s, err := Start(Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if second, err := Start(Options{Host: s.Host()}); err == nil {
		second.Close()
		t.Fatal("another renderer shared the first's SSDP port")
	}
	s.Close()
	next, err := Start(Options{Host: s.Host()})
	if err != nil {
		t.Fatal("SSDP port remained bound:", err)
	}
	next.Close()
}

// Its id and its port are what it's given, and another program can hear the searches for it, as a lab does.
func TestAnIDAndPortsOfItsOwn(t *testing.T) {
	simtest.Turn(t)
	first, err := Start(Options{})
	if err != nil {
		t.Fatal(err)
	}
	host, port := first.Host(), first.Port()
	first.Close()
	s, err := Start(Options{Host: host, Port: port, SSDPPort: FreePort, UDN: "5bb2a2d0-7c3b-11ee-b962-0242ac120002"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if s.Port() != port || !strings.Contains(s.description(), "<UDN>uuid:5bb2a2d0-7c3b-11ee-b962-0242ac120002</UDN>") {
		t.Errorf("port %d, and %s", s.Port(), s.description())
	}
	searches, err := net.ListenPacket("udp4", net.JoinHostPort(host, "1900"))
	if err != nil {
		t.Errorf("it has SSDP's port: %v", err)
	} else {
		searches.Close()
	}
	if other, err := Start(Options{Host: "192.0.2.21"}); err == nil {
		other.Close()
		t.Error("it took an address that isn't this computer's own")
	} else if !strings.Contains(err.Error(), "isn't a loopback address") {
		t.Error(err)
	}
}

// An LG fed 4K60 (#308): it fetches and plays the video, while it says it is loading, its clock
// at 0:00; until it's told to stop saying so.
func TestSaysLoading(t *testing.T) {
	simtest.Turn(t)
	s, err := Start(Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("movie")) }))
	t.Cleanup(media.Close)
	do := func(action, body string) string {
		t.Helper()
		status, response := s.Do(action, body)
		if status != 200 {
			t.Fatalf("%s: %d %s", action, status, response)
		}
		return response
	}
	s.SaysLoading("LG_TRANSITIONING")
	do("SetAVTransportURI", `<CurrentURI>`+media.URL+`/movie</CurrentURI>`)
	do("Play", "")
	do("Seek", "<Unit>REL_TIME</Unit><Target>0:00:09</Target>")
	if got := do("GetTransportInfo", ""); !strings.Contains(got, "<CurrentTransportState>LG_TRANSITIONING</CurrentTransportState>") {
		t.Errorf("transport: %s", got)
	}
	if got := do("GetPositionInfo", ""); !strings.Contains(got, "<RelTime>0:00:00</RelTime>") {
		t.Errorf("position: %s", got)
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if f := s.State().Fetches; len(f) == 1 && f[0].Done && f[0].Bytes == 5 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("it didn't fetch the video: %+v", s.State().Fetches)
		}
	}
	if st := s.State(); st.State != "PLAYING" || st.Position < 9 { // its own clock runs
		t.Errorf("what it does: %+v", st)
	}
	s.SaysLoading("")
	if got := do("GetTransportInfo", ""); !strings.Contains(got, "<CurrentTransportState>PLAYING</CurrentTransportState>") {
		t.Errorf("transport afterwards: %s", got)
	}
	if got := do("GetPositionInfo", ""); !strings.Contains(got, "<RelTime>0:00:") || strings.Contains(got, "<RelTime>0:00:00<") {
		t.Errorf("position afterwards: %s", got)
	}
}

// It lists what it plays only when it's told to, and may refuse a type all the same.
func TestWhatItSaysItPlays(t *testing.T) {
	for name, plays := range map[string][]string{"listed": {"audio/flac", "audio/mpeg"}, "no list": nil} {
		t.Run(name, func(t *testing.T) {
			simtest.Turn(t)
			s, err := Start(Options{Plays: plays})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { s.Close() })
			p, err := dlna.FindPlayer(t.Context(), s.Host(), 0)
			if err != nil {
				t.Fatal(err)
			}
			if got := p.Plays(t.Context()); !slices.Equal(got, plays) {
				t.Errorf("it says it plays %q", got)
			}
			s.Refuses("audio/flac")
			for kind, want := range map[string]bool{"audio/flac": false, "audio/mpeg": true} {
				err := p.Load(t.Context(), dlna.Video{Title: "a", URL: "http://127.0.0.1:9/a", MIME: kind})
				if (err == nil) != want {
					t.Errorf("%s: %v", kind, err)
				}
			}
			if s.State().Refuse {
				t.Error("it refuses all now")
			}
		})
	}
}
