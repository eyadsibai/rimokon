package web

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// What YouTube plays on an LG is said by its open connection only (Kind.PipePlays). The server keeps that
// one open while a page asks how the TV is, and opens no other for a second page.
func TestTheVideoOnTheTV(t *testing.T) {
	f, b := newFake(t)
	dir := t.TempDir()
	beam := filepath.Join(dir, "beam")
	b.Path = func() string { return beam }
	t.Cleanup(b.Close)
	about := b.About
	b.About = func(kind string) Kind { k := about(kind); k.PipePlays = kind == "lg"; return k }
	script := `#!/bin/sh
echo >>"${0%/*}/runs"
echo "$RIMOKON_YOUTUBE_LINK" >"${0%/*}/link"
echo '{"ready": true}'
echo '{"app": "yt", "grid": ""}'
echo '{"playing": {"app": "YouTube", "title": "Ferries", "channel": "Boats", "state": "playing", "position": 61, "duration": 300}}'
while read -r line; do
  case "$line" in *end) exit;; *none) echo '{"playing": null}';; *plex) echo '{"app": "plex"}';; esac
  n="${line#@}"; echo "{\"id\": ${n%%:*}, \"sent\": true}"
done
`
	if err := os.WriteFile(beam, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	runs := func() int {
		said, _ := os.ReadFile(filepath.Join(dir, "runs"))
		return len(said)
	}
	on := func(app, mode string) {
		f.set("living", `, "app": "`+app+`", "on": true}, "contextual": {"mode": "`+mode+`", "target": "living", "route": "tv", "controls": []`, "")
	}
	asks := func() (title string) { // what a page is told
		b.forgetStatus()
		tv, _ := b.status()["tv"].(object)
		playing, _ := tv["playing"].(object)
		title, _ = playing["title"].(string)
		return title
	}
	soon := func(what, want string) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); asks() != want; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%s: not %q", what, want)
			}
		}
	}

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
	run := b.run1
	b.run1 = func(argv []string, timeout time.Duration, input string) (bool, string) {
		ok, out := run(argv, timeout, input)
		if strings.HasSuffix(strings.Join(argv, " "), "--remote-controls") {
			b.forgetStatus()
		}
		return ok, out
	}
	b.forgetStatus()
	if state := b.status(); state["keep_source"] == nil || state["tv"].(object)["playing"] == nil {
		t.Errorf("an overtaken poll says %v", state)
	}
	b.run1 = run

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
