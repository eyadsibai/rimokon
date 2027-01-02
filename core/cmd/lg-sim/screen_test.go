//go:build linux || darwin

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
	"github.com/eyadsibai/rimokon/core/internal/sim/simtest"
)

func startTV(t *testing.T) *lg.Sim {
	t.Helper()
	simtest.Alone(t)
	sim, err := lg.Start(lg.Options{DLNA: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sim.Close() })
	return sim
}

// The screen shows what programs did to the TV. On its Home screen the remote's arrows choose an app and OK opens it, as on a
// real one: the simulator itself only notes the keys.
func TestTheScreenShowsWhatTheTVDoes(t *testing.T) {
	sim := startTV(t)
	s := newScreen(sim, "Den <TV>")
	apps := []string{"YouTube", "Netflix", "Prime Video", "Plex", "Web Browser"}
	st := sim.State()
	for _, step := range []struct {
		name string
		does func()
		want shown
	}{
		{"it's on", func() {}, shown{On: true, App: "Live TV", Volume: 12}},
		{"Home", func() { st.App = "com.webos.app.home" }, shown{On: true, App: "Home", Home: apps, Volume: 12}},
		{"two to the right, one back", func() { st.Keys = []string{"RIGHT", "RIGHT", "LEFT"} }, shown{On: true, App: "Home", Home: apps, At: 1, Volume: 12}},
		{"past the last one", func() { st.Keys = append(st.Keys, "RIGHT", "RIGHT", "RIGHT", "RIGHT", "UP") }, shown{On: true, App: "Home", Home: apps, At: 4, Volume: 12}},
		{"OK", func() { st.Keys = append(st.Keys, "LEFT", "LEFT", "LEFT", "ENTER") }, shown{On: true, App: "Netflix", Volume: 12}},
		{"keys in the app", func() { st.Keys = append(st.Keys, "RIGHT", "RIGHT", "ENTER") }, shown{On: true, App: "Netflix", Volume: 12}},
		{"Home again", func() { st.App = "com.webos.app.home" }, shown{On: true, App: "Home", Home: apps, Volume: 12}},
		{"a search on YouTube", func() { st.App, st.YouTubeSearch = "youtube.leanback.v4", "garden lights" }, shown{On: true, App: "YouTube", Search: "garden lights", Volume: 12}},
		{"typing", func() { st.App, st.Keyboard, st.Text = "com.webos.app.browser", true, "ferry times" }, shown{On: true, App: "Web Browser", Typing: true, Text: "ferry times", Volume: 12}},
		{"the keyboard is closed", func() { st.Keyboard = false }, shown{On: true, App: "Web Browser", Volume: 12}},
		{"louder", func() { st.Volume = 20 }, shown{On: true, App: "Web Browser", Volume: 20}},
		{"muted", func() { st.Muted = true }, shown{On: true, App: "Web Browser", Volume: 20, Muted: true}},
		{"messages", func() { st.Muted, st.Toasts = false, []string{"Tea?", "Dinner is ready"} }, shown{On: true, App: "Web Browser", Volume: 20, Toasts: 2, Toast: "Dinner is ready"}},
		{"one to answer", func() { st.Alerts = []lg.Alert{{Message: "Bedtime", Button: "OK"}} },
			shown{On: true, App: "Web Browser", Volume: 20, Toasts: 2, Toast: "Dinner is ready", Alert: &lg.Alert{Message: "Bedtime", Button: "OK"}}},
		{"its picture is off", func() { st.Power = "Screen Off" }, shown{}},
		{"standby", func() { st.Power = "Active Standby" }, shown{}},
		{"off", func() { st.Power = "off" }, shown{}},
	} {
		step.does()
		if got := s.look(st); !reflect.DeepEqual(got, step.want) {
			t.Errorf("%s: %+v, want %+v", step.name, got, step.want)
		}
		if step.name == "OK" {
			if st.App = sim.State().App; st.App != "netflix" {
				t.Errorf("the TV has %s on screen", st.App)
			}
		}
	}
}

// A video that's cast is shown where the TV says it is. The page gets it as the TV does: from the TV's address, which is the
// only one that the caster lets in, and from any place in it.
func TestTheScreenHasTheVideoThatIsCast(t *testing.T) {
	sim := startTV(t)
	const video = "0123456789"
	caster := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if from, _, _ := net.SplitHostPort(r.RemoteAddr); from != sim.Host() {
			http.Error(w, "not the TV: "+from, http.StatusForbidden)
			return
		}
		http.ServeContent(w, r, "crossing.mp4", time.Time{}, strings.NewReader(video))
	}))
	t.Cleanup(caster.Close)
	page := httptest.NewServer(newScreen(sim, "Den <TV>"))
	t.Cleanup(page.Close)
	tell := func(action, arguments string) {
		t.Helper()
		req, _ := http.NewRequest("POST", fmt.Sprintf("http://%s:%d/dmr/control/AVTransport", sim.Host(), sim.ControlPort()), strings.NewReader("<u>"+arguments+"</u>"))
		req.Header.Set("SOAPAction", `"urn:schemas-upnp-org:service:AVTransport:1#`+action+`"`)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("%s: HTTP %d", action, resp.StatusCode)
		}
	}
	get := func(path, part string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest("GET", page.URL+path, nil)
		if part != "" {
			req.Header.Set("Range", part)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	state := func() (now shown) {
		t.Helper()
		if code, body := get("/state", ""); code != 200 || json.Unmarshal([]byte(body), &now) != nil {
			t.Fatalf("state: HTTP %d %s", code, body)
		}
		return now
	}
	if now := state(); now.Film != "" {
		t.Errorf("before: %+v", now)
	}
	if code, _ := get("/film", ""); code != http.StatusNotFound {
		t.Errorf("a video before there's one: HTTP %d", code)
	}
	link := caster.URL + "/file/abc/crossing.mp4"
	titled := html.EscapeString(`<DIDL-Lite><item><dc:title>Ferries &amp; the Sea</dc:title></item></DIDL-Lite>`)
	tell("SetAVTransportURI", "<CurrentURI>"+link+"</CurrentURI><CurrentURIMetaData>"+titled+"</CurrentURIMetaData>")
	if now := state(); now.Film != "" {
		t.Errorf("before it plays: %+v", now)
	}
	tell("Play", "")
	tell("Seek", "<Unit>REL_TIME</Unit><Target>0:01:30</Target>")
	if now := state(); now.Film != link || now.Title != "Ferries & the Sea" || now.Paused || now.Place < 90 || now.Place > 95 {
		t.Errorf("as it plays: %+v", now)
	}
	tell("Pause", "")
	if now := state(); now.Film != link || !now.Paused {
		t.Errorf("paused: %+v", now)
	}
	if code, body := get("/film", "bytes=4-6"); code != http.StatusPartialContent || body != "456" {
		t.Errorf("a part of it: HTTP %d %q", code, body)
	}
	tell("Stop", "")
	if now := state(); now.Film != "" {
		t.Errorf("stopped: %+v", now)
	}
	tell("SetAVTransportURI", "<CurrentURI>"+caster.URL+"/file/abc/Night%20Train.mp4</CurrentURI>")
	tell("Play", "")
	if now := state(); now.Title != "Night Train" {
		t.Errorf("one that came without a title: %+v", now)
	}
}

// Chrome draws the page: what the TV says is on it, and nothing that it doesn't.
func TestThePageDrawsIt(t *testing.T) {
	chrome, err := exec.LookPath("google-chrome-stable")
	if err != nil {
		t.Skip("needs Chrome to draw the page")
	}
	folder, err := os.MkdirTemp("", "screen")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(folder) }) // not t.TempDir, which fails the test if a part of Chrome still writes there
	sim := startTV(t)
	page := httptest.NewServer(newScreen(sim, "Den <TV>"))
	t.Cleanup(page.Close)
	for _, c := range []struct {
		name     string
		set      map[string]any
		has, not []string
	}{
		{"Home", map[string]any{"app": "com.webos.app.home"}, []string{"<title>Den &lt;TV&gt;</title>", "Prime Video", `<body class="home">`}, []string{"Live TV"}},
		{"an app", map[string]any{"app": "netflix"}, []string{"Netflix", `<body class="app">`}, []string{"Prime Video"}},
		{"off", map[string]any{"power": "off"}, []string{`<body class="off">`}, []string{"Netflix"}},
	} {
		if err := sim.Set(c.set); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		cmd := exec.CommandContext(ctx, chrome, "--headless=new", "--no-sandbox", "--disable-gpu", "--disable-background-networking", "--no-first-run",
			"--user-data-dir="+filepath.Join(folder, c.name), "--virtual-time-budget=1500", "--dump-dom", page.URL)
		cmd.Env = []string{"HOME=" + folder, "PATH=/usr/bin:/bin", "LANG=C.UTF-8"} // nothing of this desktop's
		out, err := cmd.Output()
		cancel()
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		drawn, _, _ := strings.Cut(string(out), "<script")
		for _, want := range c.has {
			if !strings.Contains(drawn, want) {
				t.Errorf("%s: no %q in %s", c.name, want, drawn)
			}
		}
		for _, no := range c.not {
			if strings.Contains(drawn, no) {
				t.Errorf("%s: %q in %s", c.name, no, drawn)
			}
		}
	}
}

func TestTheScreenIsForThisComputer(t *testing.T) {
	out, err := command("--screen", "0.0.0.0:0").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "loopback") {
		t.Errorf("%v: %s", err, out)
	}
}
