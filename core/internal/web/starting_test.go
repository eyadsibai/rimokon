package web

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

// What a video waits for is in every status until its command ends: the last one's that was sent, whichever
// ends first. The status is kept as it was.
func TestStatusSaysWhatAVideoWaitsFor(t *testing.T) {
	_, b := newFake(t)
	b.run1 = nil
	dir := t.TempDir()
	script := filepath.Join(dir, "rimokon")
	// Each start says what its room has in a file, a line at a time, and ends when the file says so
	if err := os.WriteFile(script, []byte(`#!/bin/sh
case "$*" in *status*) echo '{"tv": {"id": "living", "backend": "lg"}}'; exit ;; esac
said=0
while :; do
  n=0
  while read -r line; do
    n=$((n + 1))
    [ $n -gt $said ] || continue
    said=$n
    [ "$line" != end ] || exit
    echo "$line"
  done < "$SAYS/$1"
  sleep 0.01
done
`), 0o755); err != nil {
		t.Fatal(err)
	}
	b.Path, b.Env = func() string { return script }, append(os.Environ(), "SAYS="+dir)
	said := map[string]string{}
	says := func(room, line string) {
		t.Helper()
		said[room] += line + "\n"
		if err := os.WriteFile(filepath.Join(dir, "."+room), []byte(said[room]), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(dir, "."+room), filepath.Join(dir, room)); err != nil {
			t.Fatal(err)
		}
	}
	start := func(room string) (ended chan bool) {
		if err := os.WriteFile(filepath.Join(dir, room), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		ended = make(chan bool, 1)
		go func() {
			ok, _ := b.startVideo(room, time.Minute, "", script, room)
			ended <- ok
		}()
		return ended
	}
	waits := func(what string, tv string) {
		t.Helper()
		var want any
		if what != "" {
			want = object{"for": what, "tv": tv}
		}
		var got any
		for began := time.Now(); time.Since(began) < 10*time.Second; time.Sleep(10 * time.Millisecond) {
			if got = b.status()["video_waits"]; reflect.DeepEqual(got, want) {
				if b.mu.Lock(); b.last != nil && b.last["video_waits"] != nil {
					t.Error("it's in the status that's kept")
				}
				b.mu.Unlock()
				return
			}
		}
		t.Fatalf("it waits for %v, want %v", got, want)
	}
	waits("", "")
	first := start("living")
	waits("", "") // it has said nothing yet
	says("living", youtube.Waking)
	waits("waking", "living")
	says("living", "something else")
	says("living", youtube.Waiting)
	waits("account", "living")
	second := start("den")
	waits("account", "living") // the second has said nothing so far
	says("den", "den: "+youtube.Waking)
	waits("waking", "den")
	says("den", "end")
	<-second
	waits("account", "living")
	says("living", "end")
	<-first
	waits("", "")
	third := start("kitchen")
	says("kitchen", youtube.Waiting)
	waits("account", "kitchen")
	fourth := start("attic")
	says("attic", youtube.Waking)
	waits("waking", "attic")
	says("kitchen", "end")
	<-third
	waits("waking", "attic")
	says("attic", "end")
	<-fourth
	waits("", "")
}

// Once YouTube is on the screen and only an account is missing, the page's controls are the TV's again, and
// stay so when the video plays.
func TestAWaitForAnAccountIsNoChange(t *testing.T) {
	_, b := newFake(t)
	b.run1 = nil
	dir := t.TempDir()
	script, gate := filepath.Join(dir, "rimokon"), filepath.Join(dir, "gate")
	if err := os.WriteFile(script, []byte(`#!/bin/sh
[ "$1" = play ] || exit 1
echo "`+youtube.Waiting+`"
while [ ! -e "`+gate+`" ]; do sleep 0.01; done
`), 0o755); err != nil {
		t.Fatal(err)
	}
	b.Env = os.Environ()
	changing := func() int {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.changing
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		b.startVideo("living", time.Minute, "", script, "play")
	}()
	for began := time.Now(); b.withStarting(object{})["video_waits"] == nil || changing() != 0; time.Sleep(10 * time.Millisecond) {
		if time.Since(began) > 10*time.Second {
			t.Fatalf("it's %v, and %d changes go on", b.withStarting(object{}), changing())
		}
	}
	b.mu.Lock()
	b.sourceStamp = "kept"
	b.mu.Unlock()
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	<-ended
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.changing != 0 || b.sourceStamp != "kept" || len(b.starts) != 0 {
		t.Errorf("at its end: %d changes, the controls' stamp %q, %d starts", b.changing, b.sourceStamp, len(b.starts))
	}
}

// The page waits for a video longer than its command does, and hears its reason.
func TestThePageWaitsLongerThanTheProgram(t *testing.T) {
	if youtubeTimeout < youtube.Most+10*time.Second || moveTimeout < youtube.Most+10*time.Second {
		t.Errorf("a video has %v and a move %v, and the command up to %v", youtubeTimeout, moveTimeout, youtube.Most)
	}
}

// Once a saved show plays, the phone isn't told what it waited for.
func TestAShowThatPlaysNamesNoWait(t *testing.T) {
	_, b := newFake(t)
	said := ""
	b.run1 = func(argv []string, _ time.Duration, _ string) (bool, string) {
		if slices.Contains(argv, "show") {
			return true, said
		}
		return true, `{"tv":{"id":"living","backend":"lg"},"shows":[{"name":"movie","service":"YouTube"}]}`
	}
	b.status()
	const opens = "Opening Plex. It can't open a show from outside."
	for _, c := range [][2]string{
		{youtube.Waking + "\n" + youtube.Waiting, ""}, {youtube.Waking + "\n" + opens, opens}, {opens, opens}, {"", ""},
	} {
		said = c[0]
		if a, err := b.show(object{"tv": "living", "name": "movie"}); err != nil || !a.ok || a.data != c[1] {
			t.Errorf("%q: the phone gets %+v, %v; want %q", c[0], a, err, c[1])
		}
	}
}

// In a broadcast each TV plays a video in its own YouTube app, and the caster says what it waits for (#152).
// Somebody is needed for an account only: a TV that's being turned on is in the list, as the others are.
func TestStatusNamesTheAccountsOfABroadcast(t *testing.T) {
	_, b := newFake(t)
	group := ""
	b.run1 = func(argv []string, _ time.Duration, _ string) (bool, string) {
		if slices.Contains(argv, "cast") {
			return true, `{"state": "playing", "group": ` + group + `}`
		}
		return true, `{"tv": {"id": "living", "backend": "lg"}}`
	}
	waits := func(rows string) any {
		group = rows
		b.forgetStatus()
		return b.status()["video_waits"]
	}
	const plays, wakes, asks = `{"name": "old", "state": "playing"}`, `{"name": "desk", "waits_for": "waking"}`,
		`{"name": "den", "state": "connecting", "waits_for": "account"}`
	den := object{"for": "account", "tv": "den"}
	for rows, want := range map[string]any{
		"null": nil, "[]": nil, `["den"]`: nil, "[" + plays + "]": nil, "[" + wakes + "]": nil,
		"[" + asks + "]": den, "[" + plays + "," + wakes + "," + asks + "]": den,
	} {
		if got := waits(rows); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: it waits for %v, want %v", rows, got, want)
		}
	}
	// A video that was sent to one TV since is what the page tells of
	b.starts = []*starting{{tv: "living", waits: youtube.ForTV}}
	if got := waits("[" + asks + "]"); !reflect.DeepEqual(got, object{"for": "waking", "tv": "living"}) {
		t.Errorf("it waits for %v", got)
	}
}
