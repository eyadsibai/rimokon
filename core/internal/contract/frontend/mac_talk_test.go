//go:build linux || darwin

package frontend

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// Talking to a TV from the Mac app's remote (#188). What it does is in macos/Tests/AppTests/TalkTests.swift, on a Mac.

// It says how talking goes in the Linux remote's words.
func TestMacTalksInTheLinuxRemotesWords(t *testing.T) {
	source := read(t, "macos", "Sources", "Beam", "RemoteSession.swift")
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
