package androidshell

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

func dumped(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "tests", "fixtures", "adb", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPlayingFromTheDumps(t *testing.T) {
	up := dumped(t, "uptime.txt")
	for name, want := range map[string]device.Playing{
		"12": {App: "Youtube", Package: "com.google.android.youtube.tv", Title: "Never Gonna Give You Up", Channel: "Rick Astley",
			State: "playing", Position: 75 * time.Second, Actions: device.PlaybackActions{Play: true, Stop: true, Prev: true, FF: true}},
		"13": {App: "Netflix", Package: "com.netflix.ninja", Title: "Stranger Things, Chapter One: The Vanishing", Channel: "Season 1",
			State: "paused", Position: 1834 * time.Second, Actions: device.PlaybackActions{Play: true, Pause: true, Prev: true, Next: true}},
	} {
		got := PlayingFrom(up+dumped(t, "dumpsys-media_session-"+name+".txt"), map[string]string{
			"com.netflix.ninja": "Netflix", "com.google.android.youtube.tv": "Youtube"})
		if got == nil || *got != want {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := PlayingFrom(up+dumped(t, "dumpsys-media_session-14.txt"), nil); got == nil || got.State == "" || got.Package == "" {
		t.Errorf("14: %+v", got)
	}
}

// session is one app's session as the dump writes it.
func session1(pkg string, active bool, state, pos, updated int, speed, desc string) string {
	return fmt.Sprintf("    My Player %s/My Player (userId=0)\n      active=%v\n      state=PlaybackState {state=%d, position=%d, "+
		"buffered position=9, speed=%s, updated=%d}\n      metadata: size=1, description=%s\n", pkg, active, state, pos, speed, updated, desc)
}

func TestPlayingFrom(t *testing.T) {
	const none = ", null, null"
	one := func(s string) *device.Playing { return PlayingFrom("100.5 1\n"+s, nil) }
	if p := one(session1("a.b", false, 3, 1000, 0, "1.0", "x"+none) + session1("a.c", true, 1, 1000, 0, "1.0", "x"+none)); p != nil {
		t.Errorf("inactive, and stopped: %+v", p)
	}
	// one that plays before one that's paused, whatever the order; the first of each
	both := session1("a.paused", true, 2, 0, 0, "0", "p"+none) + session1("a.one", true, 3, 0, 0, "0", "1"+none) + session1("a.two", true, 3, 0, 0, "0", "2"+none)
	if p := one(both); p == nil || p.Package != "a.one" {
		t.Errorf("playing first: %+v", p)
	}
	if p := one(session1("a.buf", true, 6, 0, 0, "0", "b"+none) + session1("a.paused", true, 2, 0, 0, "0", "p"+none)); p == nil || p.Package != "a.buf" || p.State != "buffering" {
		t.Errorf("waiting: %+v", p)
	}
	// the position moves on at its speed since it was updated, while it plays
	for _, c := range []struct {
		state, pos, updated int
		speed               string
		want                int
	}{{3, 1000, 90500, "1.0", 11}, {3, 1000, 90500, "2.0", 21}, {2, 1000, 90500, "1.0", 1}, {3, 1000, 0, "1.0", 1},
		{3, 1000, 200000, "1.0", 1}} {
		if p := one(session1("a.b", true, c.state, c.pos, c.updated, c.speed, "x"+none)); p == nil || p.Position != time.Duration(c.want)*time.Second {
			t.Errorf("%+v: %+v", c, p)
		}
	}
	// titles: commas, null, and no escape sequences for a terminal
	for desc, want := range map[string][2]string{"a, b, c, d": {"a, b", "c"}, "null, null, null": {"", ""}, "only": {"only", ""}, "a, b": {"a, b", ""},
		"\x1b[31mred\x07, \u009bwho, null": {"[31mred", "who"}} {
		if p := one(session1("a.b", true, 3, 0, 0, "1.0", desc)); p == nil || p.Title != want[0] || p.Channel != want[1] {
			t.Errorf("%q: %+v", desc, p)
		}
	}
	if one(session1("nodots", true, 3, 0, 0, "1.0", "x"+none)) != nil {
		t.Error("not a package")
	}
	// what comes after the sessions isn't the last one's
	if p := one(session1("a.b", true, 3, 0, 0, "1.0", "x"+none) + "Audio playback (x)\n  active=false\n"); p == nil {
		t.Error("the dump's next part changed the session")
	}
	for line, want := range map[string]int64{"100.5 1": 100500, "": 0, "x": 0, "-1": 0, "nan": 0, "1e99": 0} {
		if parseUptime(line) != want {
			t.Errorf("uptime %q: %d", line, parseUptime(line))
		}
	}
}

func TestRecordPackage(t *testing.T) {
	for line, want := range map[string]string{"  T a.b/T (userId=0)": "a.b", "  My / Player a.b/My / Player (userId=10)  ": "a.b", " a a.b/a/a (userId=0)": "",
		"  T a.b/T (userId=x)": "", "  T a.b/T": "a.b", "  T a.b/T (uid=1000)": "a.b", "  T a.b/T (pid=3)": "", "  T a.b/U (userId=0)": "", "  T 1a.b/T (userId=0)": "", "Media button session is a.b/T (userId=0)": "",
		" a.b/ (userId=0)": "", "/ (userId=0)": ""} {
		if got, ok := recordPackage(line); got != want || ok != (want != "") {
			t.Errorf("%q: %q %v", line, got, ok)
		}
	}
}

func TestWhatIsntASessionsFirstLine(t *testing.T) {
	if pkg, ok := recordPackage("  t a.b/t (userId=0) "); pkg != "a.b" || !ok {
		t.Errorf("%q %v", pkg, ok)
	}
	for _, line := range []string{"", ")", "a line that ends so)", "t a.b/t (userId=0x", "t a.b/t (userId=x)", "t a.b:t (userId=0)", "t a.b/u (userId=0)", "a.b/ (userId=0)", "a.b/t (userId=0)"} {
		if pkg, ok := recordPackage(line); ok {
			t.Errorf("%q: %s", line, pkg)
		}
	}
}

func TestNumbersInADump(t *testing.T) {
	for s, want := range map[string]int64{"{state=2, position=1500, x": 1500, "{state=2}": 0, "{position=99999999999999999999,": 0, ", position=1.5,": 0, "position=-1,": -1,
		"{state=2, buffered position=9}": 0} {
		if got := intIn(positionRe, s, 0); got != want {
			t.Errorf("%s: %d", s, got)
		}
	}
}

// A live broadcast, say, has no place to tell: Android writes -1 for that. It isn't 0:00, and it doesn't run.
func TestAPlaceThatNobodyKnows(t *testing.T) {
	said := session1("a.b", true, 3, 1000, 40500, "1.0", "News, null, null")
	for _, place := range []string{"position=-1, ", "position=-5000, ", "position=" + strings.Repeat("9", 30) + ", ", "position=1.5, ", ""} {
		dump := strings.Replace(said, "position=1000, ", place, 1)
		p := PlayingFrom("100.5 1\n"+dump, nil)
		if p == nil || p.Title != "News" || p.State != "playing" || p.Position >= 0 {
			t.Errorf("%q: %+v", place, p)
			continue
		}
		if got := device.PlayingJSON(p).(*jsonv.Object).Get("position"); got != nil {
			t.Errorf("%q: the JSON's position is %v", place, got)
		}
	}
}

// What a dump leaves out doesn't stop the rest being read.
func TestASessionWithPartsMissing(t *testing.T) {
	const head = "    t a.b/t (userId=0)\n      active=true\n"
	got := PlayingFrom("100.5 1\n"+head+"      state=PlaybackState {state=3, position=5000}\n      metadata: size=0\n", nil)
	if got == nil || *got != (device.Playing{App: "B", Package: "a.b", State: "playing", Position: 5 * time.Second}) {
		t.Errorf("%+v", got)
	}
	// with no uptime, or no time it was updated, the position is as it's told
	if p := PlayingFrom("\n"+session1("a.b", true, 3, 1000, 90000, "1.0", "x"), nil); p == nil || p.Position != time.Second {
		t.Errorf("no uptime: %+v", p)
	}
	if p := PlayingFrom("100.5 1\n"+session1("a.b", true, 3, 1000, 0, "1.0", "x"), nil); p == nil || p.Position != time.Second {
		t.Errorf("never updated: %+v", p)
	}
}
