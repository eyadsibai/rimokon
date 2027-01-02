//go:build linux || darwin

package frontend

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// Talking to a TV from the Mac app's remote (#188). What it does is in macos/Tests/AppTests/TalkTests.swift, on a Mac.

// It says how talking goes in the Linux remote's words.
func TestMacTalksInTheLinuxRemotesWords(t *testing.T) {
	source := read(t, "macos", "Sources", "Rimokon", "RemoteSession.swift")
	words := fromFiles(t, "remote.talk.", "apps", "linux", "i18n")
	if len(words) != 5 {
		t.Errorf("the Linux remote has %d states of talking, and the Mac's knows 5", len(words))
	}
	words["its key"] = fromFiles(t, "remote.help.", "apps", "linux", "i18n")["voice"]
	for name, both := range words {
		if both[0] == "" || both[1] == "" {
			t.Errorf("the Linux remote's words for %s are %q", name, both)
			continue
		}
		want := strings.ReplaceAll(fmt.Sprintf("localized(%q, %q)", both[0], both[1]), "%1", `\(why)`)
		if !strings.Contains(source, want) {
			t.Errorf("RemoteSession.swift has no %s", want)
		}
	}
}

// The stand-in's pipe says more once it's open, on stdout and on stderr, and may take a while to end.
func TestMacFakeSaysMoreLater(t *testing.T) {
	h := macFake(t)
	pipe := func() *contract.Process {
		h.File("pipe-got", "", 0o600)
		p := h.Script("exec rimokon -t =living tv pipe --target") // (its stdin stays open)
		h.Within(5*time.Second, "the pipe to be open", func() bool { return strings.Count(p.Out(), "\n") == 3 })
		return p
	}
	later := func(name, line string) { // all of it at once, as the app's tests write it
		h.File("next", line+"\n", 0o600)
		if err := os.Rename(h.Path("next"), h.Path("later", name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(h.Path("later"), 0o700); err != nil {
		t.Fatal(err)
	}
	p := pipe()
	began := p.Out()
	p.Write("hold VOICE\n")
	later("tv-0", "listening")
	h.Within(5*time.Second, "what it says", func() bool { return p.Out() == began+"listening\n" })
	later("why-0", "no microphone")
	h.Within(5*time.Second, "what's wrong", func() bool { return p.Err() == "no microphone\n" })
	later("tv-1", "over")
	h.Within(5*time.Second, "what it says then", func() bool { return p.Out() == began+"listening\nover\n" })
	p.CloseInput()
	p.Wait().Want(0, began+"listening\nover\n", "no microphone\n")
	if got := written(t, h.Path("pipe-got")); got != "hold VOICE\n" {
		t.Errorf("it got %q", got)
	}

	for _, name := range []string{"tv-0", "tv-1", "why-0"} {
		if err := os.Remove(h.Path("later", name)); err != nil {
			t.Fatal(err)
		}
	}
	h.File("later/slow", "", 0o600)
	p = pipe()
	p.Write("release VOICE\n")
	p.CloseInput()
	p.Wait().Want(0, began, "")
	if got := written(t, h.Path("pipe-got")); got != "release VOICE\nit had time\n" || p.Lasted() < 2500*time.Millisecond {
		t.Errorf("it got %q, and ended after %v", got, p.Lasted())
	}
}

// The pictures of CI show that too: with the file listens among them, the stand-in's TV is one that listens, and does as
// soon as the key for it is down.
func TestMacPicturesOfTalking(t *testing.T) {
	h := contract.New(t)
	h.File("bin/stand-in", read(t, "macos", "ci-stub", "rimokon"), 0o755)
	h.File("listens", "", 0o600)
	h = h.With("SHOTS=" + h.Path())
	var status struct {
		TV struct{ ID, Backend string }
	}
	r := h.Run("stand-in", "status", "--json", "--target")
	if err := json.Unmarshal([]byte(r.Out), &status); err != nil || status.TV.Backend != "androidtv" {
		t.Fatalf("%v: %q", err, r.Out)
	}
	r = h.Input("hold HOME\nrelease HOME\nhold VOICE\nrelease VOICE\n").Run("stand-in", "-t", "="+status.TV.ID, "tv", "pipe")
	var ready struct {
		Ready bool
		Holds []string `json:"hold_keys"`
	}
	lines := strings.Split(r.Out, "\n")
	if err := json.Unmarshal([]byte(lines[1]), &ready); err != nil || !ready.Ready || !slices.Contains(ready.Holds, "VOICE") {
		t.Errorf("%v: the pipe begins with %q", err, lines)
	}
	if strings.Count(r.Out, `"talk"`) != 1 || !strings.Contains(r.Out, "\n"+`{"talk":"listening"}`+"\n") {
		t.Errorf("the pipe says %q", r.Out)
	}
}
