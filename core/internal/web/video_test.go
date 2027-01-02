package web

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// youTubeOn is a server for an LG whose open connection says that YouTube plays a video there, in the
// folder dir. Its line can say something else with "none", "plex", "playing {…}" and "end".
func youTubeOn(t *testing.T) (f *fake, b *Rimokon, dir string) {
	t.Helper()
	f, b = newFake(t)
	dir = t.TempDir()
	rimokon := filepath.Join(dir, "rimokon")
	b.Path = func() string { return rimokon }
	t.Cleanup(b.Close)
	about := b.About
	b.About = func(kind string) Kind { k := about(kind); k.PipePlays = kind == "lg"; return k }
	script := `#!/bin/sh
echo >>"${0%/*}/runs"
echo "$RIMOKON_YOUTUBE_LINK" >"${0%/*}/link"
echo '{"ready": true}'
echo '{"app": "yt", "grid": ""}'
echo '{"playing": {"app": "YouTube", "id": "f1", "title": "Ferries", "channel": "Boats", "state": "playing", "position": 61, "duration": 300}}'
while read -r line; do
  echo "${line#* }" >>"${0%/*}/told"
  case "$line" in *end) exit;; *none) echo '{"playing": null}';; *plex) echo '{"app": "plex"}';; *" playing "*) echo "{\"playing\": ${line#* playing }}";; esac
  n="${line#@}"; echo "{\"id\": ${n%%:*}, \"sent\": true}"
done
`
	if err := os.WriteFile(rimokon, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return f, b, dir
}

// inFront has the TV's status say that this app is in front.
func (f *fake) inFront(app, mode string) {
	f.set("living", `, "app": "`+app+`", "on": true}, "contextual": {"mode": "`+mode+`", "target": "living", "route": "tv", "controls": []`, "")
}

// told is the TV's part of what a page is told, now.
func told(b *Rimokon) object {
	b.forgetStatus()
	tv, _ := b.status()["tv"].(object)
	return tv
}

func titleNow(b *Rimokon) string {
	playing, _ := told(b)["playing"].(object)
	return word(playing, "title")
}

func titleSoon(t *testing.T, b *Rimokon, what, want string) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); titleNow(b) != want; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s: not %q", what, want)
		}
	}
}

// What YouTube plays on an LG is said by its open connection only (Kind.PipePlays). The server keeps that
// one open while a page asks how the TV is, and opens no other for a second page.
func TestTheVideoOnTheTV(t *testing.T) {
	f, b, dir := youTubeOn(t)
	runs := func() int {
		said, _ := os.ReadFile(filepath.Join(dir, "runs"))
		return len(said)
	}
	on := f.inFront
	var pressed atomic.Bool // during a poll. Here and not later, as the apps are looked up with run1 in the background
	run := b.run1
	b.run1 = func(argv []string, timeout time.Duration, input string) (bool, string) {
		ok, out := run(argv, timeout, input)
		if pressed.Load() && strings.HasSuffix(strings.Join(argv, " "), "--remote-controls") {
			b.forgetStatus()
		}
		return ok, out
	}
	asks := func() string { return titleNow(b) }
	soon := func(what, want string) { t.Helper(); titleSoon(t, b, what, want) }

	on("netflix", "basic")
	if asks(); runs() != 0 {
		t.Error("it opened the connection with no video to ask about")
	}
	on("yt", "youtube")
	soon("YouTube", "Ferries")
	var pages sync.WaitGroup
	for range 4 {
		pages.Add(1)
		go func() {
			defer pages.Done()
			for range 5 {
				b.status()
				b.forgetStatus()
			}
		}()
	}
	pages.Wait()
	for range 3 { // a page that looks on keeps it open
		f.at = f.at.Add(pipeIdle)
		if asks() != "Ferries" {
			t.Error("the title is gone")
		}
		b.closeIdlePipe()
	}
	if runs() != 1 {
		t.Errorf("%d connections for all those polls, want 1", runs())
	}
	if link, _ := os.ReadFile(filepath.Join(dir, "link")); string(link) != ".phone\n" {
		t.Errorf("its link to YouTube is %q: this computer's own remote has that one", link)
	}

	// A poll that a press overtook says it too, or the card would come and go
	pressed.Store(true)
	b.forgetStatus()
	if state := b.status(); state["keep_source"] == nil || state["tv"].(object)["playing"] == nil {
		t.Errorf("an overtaken poll says %v", state)
	}
	pressed.Store(false)

	on("plex", "basic") // the connection hasn't heard of that yet
	if title := asks(); title != "" {
		t.Errorf("with another app in front it plays %q", title)
	}
	on("yt", "youtube")
	if title := asks(); title != "Ferries" {
		t.Errorf("YouTube again: %q", title)
	}
	pipes(b, "none")
	soon("nothing plays", "")
	pipes(b, "plex") // and this time the status hasn't
	if title := asks(); title != "" {
		t.Errorf("the connection has another app in front, and the page is told %q", title)
	}

	// Each connection links to YouTube anew, which the TV shows a notice of: one that ended isn't opened at each poll
	pipes(b, "end")
	<-b.pipe.ended
	for range 3 {
		f.at = f.at.Add(videoAgain / 4)
		asks()
	}
	if runs() != 1 {
		t.Errorf("%d connections right after the first ended", runs())
	}
	f.at = f.at.Add(videoAgain)
	soon("after a while", "Ferries")
	if runs() != 2 {
		t.Errorf("%d connections after a while, want 2", runs())
	}

	// A kind that says what plays in its status has no use for it
	b.forgetTV()
	f.mu.Lock()
	f.status = `{"tv": {"id": "den", "backend": "androidtv", "app": "yt", "on": true, "playing": {"title": "Its own"}},
		"contextual": {"mode": "youtube", "target": "den", "route": "tv", "controls": []}}`
	f.mu.Unlock()
	if title := asks(); title != "Its own" || runs() != 2 {
		t.Errorf("an Android TV: %q, and %d connections", title, runs())
	}
}

// Ten seconds back and forward count from where the connection says the video is, and the next press from
// where the last one went: the TV may not have said so yet. A press for another video than the one that's on
// does nothing, and neither does one in an ad, or in something without a length.
func TestAJumpInTheVideo(t *testing.T) {
	f, b, dir := youTubeOn(t)
	f.inFront("yt", "youtube")
	titleSoon(t, b, "YouTube", "Ferries")
	jump := func(by, id string) string {
		t.Helper()
		got, err := b.jumpVideo(object{"by": json.Number(by), "id": id})
		switch {
		case err != nil:
			return err.Error()
		case got.ok != (got.msg == ""):
			t.Errorf("%s in %s: %+v", by, id, got)
		}
		return got.msg
	}
	playing := func(state string, position, duration int) {
		t.Helper()
		title := fmt.Sprintf("%s %d", state, position)
		pipes(b, fmt.Sprintf(`playing {"app": "YouTube", "id": "f1", "title": %q, "state": %q, "position": %d, "duration": %d}`, title, state, position, duration))
		titleSoon(t, b, title, title)
	}
	wants := func(what string, seeks ...string) {
		t.Helper()
		said, _ := os.ReadFile(filepath.Join(dir, "told"))
		var got []string
		for _, line := range strings.Split(string(said), "\n") {
			if to, ok := strings.CutPrefix(line, "seek "); ok {
				got = append(got, to)
			}
		}
		if !slices.Equal(got, seeks) {
			t.Errorf("%s: jumped to %q, want %q", what, got, seeks)
		}
		os.Remove(filepath.Join(dir, "told"))
	}
	can := func(what string, want any) {
		t.Helper()
		if got := told(b)["can_jump"]; got != want {
			t.Errorf("%s: can_jump is %v", what, got)
		}
	}

	can("a video", true)
	for _, by := range []string{"10", "10", "-10"} {
		if why := jump(by, "f1"); why != "" {
			t.Errorf("%s: %s", by, why)
		}
	}
	wants("two forward and one back", "71", "81", "71")
	if playing, _ := told(b)["playing"].(object); playing["position"] != json.Number("71") {
		t.Errorf("the page is told %v, before the TV says where it is", playing)
	}
	playing("paused", 4, 300)
	jump("-10", "f1")
	wants("back at the start", "0")
	playing("playing", 295, 300)
	jump("10", "f1")
	wants("forward at the end", "300")

	const gone = "That video isn't on any more"
	if why := jump("10", "f2"); why != gone {
		t.Errorf("another video: %q", why)
	}
	for _, c := range []struct {
		state    string
		duration int
	}{{"ad", 300}, {"playing", 0}} {
		playing(c.state, 20, c.duration)
		can(c.state, nil)
		if why := jump("10", "f1"); why != gone {
			t.Errorf("%+v: %q", c, why)
		}
	}
	playing("playing", 30, 300)
	for _, by := range []string{"", "0", "60", "1e1"} {
		if why := jump(by, "f1"); !strings.Contains(why, "by: 10 or -10") {
			t.Errorf("by %q: %q", by, why)
		}
	}
	jump("10", "")
	wants("nothing it may jump in")
	pipes(b, "end")
	<-b.pipe.ended
	if why := jump("10", "f1"); why != gone {
		t.Errorf("with no connection: %q", why)
	}
}
