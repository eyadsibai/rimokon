//go:build linux || darwin

package caster

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	plexsim "github.com/eyadsibai/rimokon/core/internal/sim/plex"
)

// plexCast is a cast with a Plex server that came with a sign-in (rimokon plex login): "Dune" and two episodes are on it.
type plexCast struct {
	*fixture
	cloud  *plexsim.Cloud
	server *plexsim.Server
}

func newPlexCast(t *testing.T, names ...string) *plexCast {
	t.Helper()
	return newFixture(t, names...).withPlex()
}

// withPlex signs in to Plex, once its TVs are set.
func (on *fixture) withPlex() *plexCast {
	t := on.t
	t.Helper()
	f := &plexCast{fixture: on, cloud: plexsim.StartCloud(t)}
	f.Home = f.With("RIMOKON_TEST_PLEX_URL=" + f.cloud.URL())
	f.server = f.cloud.Server(plexsim.ServerOptions{Name: "Home", Owner: f.cloud.Viewer})
	f.File("dune.mkv", "the film", 0o600)
	f.server.Add(
		plexsim.Item{Key: "100", Title: "Dune", Year: 2021, Length: 155 * time.Minute, Added: 1714566000, Container: "mkv", File: f.Path("dune.mkv"), Subtitles: mediaSRT},
		plexsim.Item{Key: "31", Type: "episode", Title: "Good News About Hell", Show: "Severance", Season: 1, Number: 1, Length: 57 * time.Minute, Added: 1714566000},
		plexsim.Item{Key: "32", Type: "episode", Title: "Half Loop", Show: "Severance", Season: 1, Number: 2, Length: 53 * time.Minute, Added: 1714566000})
	f.cloud.LinkAtOnce(f.cloud.Viewer)
	if r := f.Rimokon("plex", "login"); r.Code != 0 {
		t.Fatalf("plex login: %d %s", r.Code, r.Err)
	}
	must(t, os.Symlink(f.Path("own/cast"), f.Path("bin/cast"))) // so that it's noted when Rimokon starts it
	f.Home = f.NotingStarts()
	t.Cleanup(f.keptPrivate)
	return f
}

// keptPrivate looks for the keys that plex.tv and the server gave in everything that the cast leaves, in the command lines of what
// was started for it, and in what the TV was told. A film's name is in none of the logs and the command lines.
func (f *plexCast) keptPrivate() {
	everything, err := json.Marshal([]any{f.saved("queue.json"), f.saved("positions.json"), f.saved("history.json"), f.tv.State()})
	must(f.t, err)
	open := strings.Join(f.Starts(), "\n") + f.daemonLog() + f.rimokonText()
	for _, secret := range f.cloud.Secrets() {
		if strings.Contains(string(everything)+open, secret) {
			f.t.Error("a key of Plex's is in a log, on a command line, in a saved file or in what the TV was sent")
		}
	}
	for _, title := range []string{"Dune", "Good News", "Severance", "Half Loop"} {
		if strings.Contains(open, title) {
			f.t.Errorf("%q is in a log or on a command line", title)
		}
	}
}

// remembers has the cast remember a place of its own, from some time ago.
func (f *plexCast) remembers(key string, at int, ago time.Duration) {
	f.t.Helper()
	must(f.t, os.MkdirAll(f.Path("state", "cast"), 0o700))
	f.File("state/cast/positions.json", fmt.Sprintf(`{"library:home:%s":{"pos":%d,"dur":9300,"t":%d,"watched":false}}`, key, at, time.Now().Add(-ago).Unix()), 0o600)
}

// began is where the conversion starts to read the film.
func (f *plexCast) began(n int) string {
	f.t.Helper()
	run := f.conversion(n)
	if i := slices.Index(run, "-ss"); i >= 0 && i+1 < len(run) {
		return run[i+1]
	}
	return "the start"
}

// The film starts where Plex has it, with its subtitles. The TV fetches it from this computer, which alone has the server's key.
func TestPlexPlay(t *testing.T) {
	f := newPlexCast(t)
	f.server.Watched("100", 3723*time.Second, time.Now().Add(-time.Hour))
	st := f.play("library:home:100")
	mediaEqual(t, []any{st["title"], st["kind"], st["mode"], st["resumed_from"], st["subtitles"]}, []any{"Dune (2021)", "library", "stream", 3723, true})
	mediaEqual(t, f.began(0), "3723.0")
	if at := f.tv.State().URI; strings.Contains(at, f.server.URL()) || !strings.Contains(at, fmt.Sprintf(":%d/", f.port)) {
		t.Errorf("the TV was told to fetch it from %s", at)
	}
	run := f.conversion(0)
	_, _, film := f.mediaRequest(mediaPath(t, run[slices.Index(run, "-i")+1]), "127.0.0.1", "GET", 0)
	mediaEqual(t, string(film), "the film")
	_, text := f.subs()
	mediaEqual(t, string(text), mediaSRT)
	mediaEqual(t, len(f.toolRuns("ffprobe")), 0)
}

// Whoever had the film last is right about its place: a Plex app on another TV, or Rimokon.
func TestPlexPlaceTheLaterWins(t *testing.T) {
	f := newPlexCast(t)
	f.server.Watched("100", 3723*time.Second, time.Now().Add(-time.Hour))
	f.remembers("100", 600, 24*time.Hour)
	mediaEqual(t, f.play("library:home:100")["resumed_from"], 3723)
	f.ok("quit")
	f.remembers("100", 4000, time.Minute)
	mediaEqual(t, f.play("library:home:100")["resumed_from"], 4000)
}

func TestPlexPlayAtAPlace(t *testing.T) {
	f := newPlexCast(t)
	f.server.Watched("100", 3723*time.Second, time.Now().Add(-time.Hour))
	for n, k := range []struct {
		at   string
		want int
	}{{"5000", 5000}, {"1:02:05", 3725}, {"0", 0}, {"7", 7}} {
		mediaEqual(t, f.play("--at", k.at, "library:home:100")["resumed_from"], k.want)
		want := fmt.Sprintf("%d.0", k.want)
		if k.want == 0 {
			want = "the start"
		}
		mediaEqual(t, f.began(n), want)
	}
	f.ok("play", "--at=9300", "library:home:100")
	f.until(object{"state": "error", "message": "can't start 2:35:00 in: it's only 2:35:00 long"})
	f.mistaken("--at takes a place in the video: --at 90, or --at 1:02:03", "play", "library:home:100", "--at")
	f.mistaken("--at takes a place in the video: --at 90, or --at 1:02:03", "play", "--at", "soon", "library:home:100")
	f.mistaken("--at or --from-start, not both", "play", "--at", "90", "--from-start", "library:home:100")
}

// The place that's asked for is the first one's alone, and it's kept with a queue that waits.
func TestPlayAtAPlaceOnlyTheFirst(t *testing.T) {
	f := newFixture(t)
	a, b, c := f.video("a.mp4", nil, nil), f.video("b.mp4", nil, nil), f.video("c.mp4", nil, nil)
	mediaEqual(t, f.play("--at", "90", a, b)["resumed_from"], 90)
	f.ok("next")
	mediaEqual(t, f.until(object{"state": "playing", "index": 1})["resumed_from"], 0)
	f.ok("add", "--at", "2:00", c)
	f.ok("quit")
	f.ok("jump", "3") // in another service
	mediaEqual(t, f.until(object{"state": "playing", "index": 2})["resumed_from"], 120)
}

func TestPlexResume(t *testing.T) {
	f := newPlexCast(t, "living", "bedroom")
	f.server.Watched("31", 57*time.Minute-time.Second, time.Now().Add(-2*time.Hour))
	f.server.Watched("100", 3723*time.Second, time.Now().Add(-time.Hour))
	f.Rimokon("plex", "resume", "bedroom", "1").Did("Going on with Dune (2021) on bedroom, at 1:02:03.\n", "")
	f.until(object{"state": "playing", "title": "Dune (2021)", "tv": "bedroom", "resumed_from": 3723})
	f.Rimokon("plex", "resume", "living", "home:31").Did("Going on with Severance · S1E1 · Good News About Hell on living, at 56:59.\n", "")
	f.until(object{"state": "playing", "title": "Severance · S1E1 · Good News About Hell", "tv": "living", "resumed_from": 3419})
	if starts := f.Starts(); !slices.Contains(starts, "cast play --library home:100 --at 3723") {
		t.Errorf("the cast wasn't started with the film's number and place: %q", starts)
	}
}

// Without a number, somebody at a terminal is asked. Enter is the first, which is what was watched last.
func TestPlexResumeAsks(t *testing.T) {
	f := newPlexCast(t)
	f.server.Watched("31", 20*time.Minute, time.Now().Add(-2*time.Hour))
	f.server.Watched("100", 3723*time.Second, time.Now().Add(-time.Hour))
	for answer, title := range map[string]string{"\n": "Dune (2021)", "2\n": "Severance · S1E1 · Good News About Hell"} {
		tm := f.With("TERM=xterm").Terminal("plex", "resume")
		tm.WaitFor("  2  home:31 ")
		tm.WaitFor("Which one? [1] ")
		tm.Type(answer)
		tm.WantEnd(0)
		if !strings.Contains(tm.Screen(), "Going on with "+title+" on living, at ") {
			t.Errorf("after %q: %q", answer, tm.Screen())
		}
		f.until(object{"state": "playing", "title": title})
	}
	tm := f.With("TERM=xterm").Terminal("plex", "resume", "living")
	tm.WaitFor("Which one? [1] ")
	tm.Type("3\n")
	tm.WantEnd(2)
	if !strings.Contains(tm.Screen(), "the list has no number 3; see: rimokon plex continue") {
		t.Errorf("after 3: %q", tm.Screen())
	}
}

// Plex's own certificates are for names that have the server's address in them, and many a home's router doesn't answer for
// such a name. So the cast doesn't ask for it either, as the library doesn't (there's no DNS here that could answer).
func TestPlexPlayFromAServerOverHTTPS(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux reads its authorities from SSL_CERT_FILE")
	}
	f := newPlexCast(t)
	ca := plexsim.NewCA(t)
	attic := f.cloud.Server(plexsim.ServerOptions{Name: "Attic", Owner: f.cloud.Viewer, CA: ca})
	attic.Listed(plexsim.At(attic.Direct()))
	attic.Add(plexsim.Item{Key: "7", Title: "Arrival", Year: 2016, Length: 116 * time.Minute, Container: "mkv", File: f.Path("dune.mkv"), Subtitles: mediaSRT})
	f.File("ca.pem", string(ca.PEM()), 0o600)
	f.Home = f.With("SSL_CERT_FILE="+f.Path("ca.pem"), "no_proxy=127.0.0.1,.plex.direct", "NO_PROXY=127.0.0.1,.plex.direct")
	if r := f.Rimokon("plex", "use", "attic"); r.Code != 0 {
		t.Fatalf("plex use: %d %s", r.Code, r.Err)
	}
	st := f.play("library:attic:7")
	mediaEqual(t, []any{st["title"], st["kind"], st["subtitles"]}, []any{"Arrival (2016)", "library", true})
	run := f.conversion(0)
	_, _, film := f.mediaRequest(mediaPath(t, run[slices.Index(run, "-i")+1]), "127.0.0.1", "GET", 0)
	mediaEqual(t, string(film), "the film")
}

// A server is called what its owner called it, often by a person's name. That's said to whoever asks, and not in the log: neither
// by the command nor by the service, once the queue gets to the film.
func TestPlexServerIsNamedInNoLog(t *testing.T) {
	f := newPlexCast(t)
	f.server.Say("/library/metadata/100", plexsim.Fault{Status: http.StatusUnauthorized})
	f.fails("the server of the library home refuses the key that plex.tv has for it; try again in a few minutes, or sign in again with: rimokon plex login",
		"play", "library:home:100")
	f.play("library:home:31", "library:home:32")
	f.server.Close()
	const away = "Home doesn't answer, and plex.tv hasn't heard from it lately: is it on?"
	f.ok("next")
	f.until(object{"state": "error", "message": away})
	f.fails(away, "play", "library:home:31")
	logs := f.rimokonText() + f.daemonLog()
	for _, name := range []string{"Home", "library home"} {
		if strings.Contains(logs, name) {
			t.Errorf("%q is in a log:\n%s", name, logs)
		}
	}
	for said, n := range map[string]int{"the library's server refuses the key that plex.tv has for it": 1, "the Plex server doesn't answer": 2} {
		if strings.Count(logs, said) < n {
			t.Errorf("the logs say %q fewer than %d times:\n%s", said, n, logs)
		}
	}
}
