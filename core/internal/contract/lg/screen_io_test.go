//go:build linux || darwin

package lg

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	screenURL        = "https://example.com/watch?v=1&t=2"
	screenTypeUsage  = "rimokon: usage: rimokon tv type [--enter] <text> | --stdin   (with the TV's keyboard open)\n"
	screenOpenUsage  = "rimokon: usage: rimokon tv open <url> | --stdin\n"
	screenGridUsage  = "rimokon: usage: rimokon tv gridtype [--replace] <text>   (Plex, Prime Video or Shahid, search open)\n"
	screenEmptyInput = "rimokon: nothing came on stdin\n"
	screenNoKeyboard = "rimokon: warning: the TV's system keyboard isn't open. Apps like Plex, YouTube, Prime Video and " +
		"Shahid draw their own letter grid, which only takes arrow keys; typing reaches the grey webOS " +
		"keyboard (Web Browser, home search, some apps). For Plex, Prime Video and Shahid use: " +
		"rimokon tv gridtype <text>; for YouTube: rimokon tv ytsearch / rimokon tv youtube.\n"
	screenDenied = "401 insufficient permissions"
)

func screenAliases(t *testing.T, test func(*home, []string)) {
	t.Helper()
	t.Run("rimokon", func(t *testing.T) { test(newTV(t), nil) })
	t.Run("tv", func(t *testing.T) { test(newTV(t), []string{"tv"}) })
}

func screenCommand(prefix []string, args ...string) []string {
	return append(slices.Clone(prefix), args...)
}

func TestScreenTyping(t *testing.T) {
	screenAliases(t, func(h *home, prefix []string) {
		typing := screenCommand(prefix, "type")
		h.sim.Set(to{"keyboard": true})
		h.Rimokon(screenCommand(typing, "hello", "world")...).Want(0, "", "")
		if got := h.state().Text; got != "hello world" {
			h.t.Fatalf("typed %q", got)
		}
		h.Rimokon(screenCommand(typing, "--enter", "!")...).Want(0, "", "")
		if s := h.state(); s.Text != "hello world!" || !slices.Equal(s.Keys, []string{"ENTER"}) {
			h.t.Errorf("typed %q with keys %q", s.Text, s.Keys)
		}
		h.sim.Set(to{"clear": true})
		h.Rimokon(screenCommand(typing, "--enter")...).Want(0, "", "")
		if got := h.state().Keys; !slices.Equal(got, []string{"ENTER"}) {
			h.t.Errorf("enter alone sent keys %q", got)
		}
		h.sim.Set(to{"clear": true, "text": "", "keyboard": false})
		h.Rimokon(screenCommand(typing, "hi")...).Want(0, "", screenNoKeyboard)
		if got := h.state().Text; got != "hi" {
			h.t.Errorf("typed without keyboard: %q", got)
		}
		h.Rimokon(typing...).Want(2, "", screenTypeUsage)
		h.sim.Set(to{"clear": true, "text": "", "keyboard": true})
		h.input("hello world\n").Rimokon(screenCommand(typing, "--enter", "--stdin")...).Want(0, "", "")
		if s := h.state(); s.Text != "hello world" || !slices.Equal(s.Keys, []string{"ENTER"}) {
			h.t.Errorf("typed from stdin: %q with keys %q", s.Text, s.Keys)
		}
		h.input("").Rimokon(screenCommand(typing, "--stdin")...).Want(1, "", screenEmptyInput)
		h.input("x\n").Rimokon(screenCommand(typing, "--stdin", "more")...).Want(2, "", screenTypeUsage)
		h.sim.Set(to{"clear": true, "text": ""})
		h.input("dune \n").Rimokon(screenCommand(typing, "--stdin")...).Want(0, "", "")
		h.input("part two\r\n").Rimokon(screenCommand(typing, "--stdin")...).Want(0, "", "")
		if got := h.state().Text; got != "dune part two" {
			h.t.Errorf("successive stdin inputs typed %q", got)
		}
		h.sim.Set(to{"errors": to{"ssap://com.webos.service.ime/insertText": screenDenied}})
		h.Rimokon(screenCommand(typing, "hi")...).Want(1, "", "rimokon: type failed: "+screenDenied+"\n")
	})
}

func TestScreenGridTyping(t *testing.T) {
	screenAliases(t, func(h *home, prefix []string) {
		grid := screenCommand(prefix, "gridtype")
		h.Rimokon(screenCommand(grid, "hello")...).Want(1, "", "rimokon: the app on screen (com.webos.app.livetv) isn't one whose letter grid I know: Plex, Prime Video, Shahid\n")
		if got := h.state().Keys; len(got) != 0 {
			h.t.Errorf("keys sent for unknown app: %q", got)
		}
		for _, app := range []struct{ id, title string }{{"cdp-30", "Plex"}, {"amazon", "Prime Video"}} {
			h.sim.Set(to{"app": app.id, "clear": true})
			want := "rimokon: open " + app.title + "'s search first: its letter grid isn't on the screen\n"
			h.Rimokon(screenCommand(grid, "hello")...).Want(1, "", want)
			h.Rimokon(screenCommand(grid, "--replace", "hello")...).Want(1, "", want)
			if got := h.state().Keys; len(got) != 0 {
				h.t.Errorf("keys sent without the %s grid: %q", app.title, got)
			}
		}
		h.Rimokon(grid...).Want(2, "", screenGridUsage)
		h.sim.Set(to{"errors": to{"ssap://com.webos.applicationManager/getForegroundAppInfo": screenDenied}})
		h.Rimokon(screenCommand(grid, "x")...).Want(1, "", "rimokon: gridtype failed: "+screenDenied+"\n")
	})
}

func TestScreenOpen(t *testing.T) {
	screenAliases(t, func(h *home, prefix []string) {
		open := screenCommand(prefix, "open")
		h.Rimokon(screenCommand(open, screenURL)...).Want(0, "", "")
		if s := h.state(); s.App != "com.webos.app.browser" || len(s.Launches) != 1 ||
			s.Launches[0].ID != "com.webos.app.browser" || !maps.Equal(s.Launches[0].Params, to{"target": screenURL}) {
			h.t.Fatalf("open URL: app %q, launches %+v", s.App, s.Launches)
		}
		h.Rimokon(screenCommand(prefix, "close", "browser")...).Want(0, "closed Web Browser\nback to Live TV\n", "")
		for _, input := range []string{screenURL + "\nignored\n", "  " + screenURL + "  \nignored\n"} {
			h.sim.Set(to{"clear": true})
			h.input(input).Rimokon(screenCommand(open, "--stdin")...).Want(0, "", "")
			if got := h.state().Launches; len(got) != 1 || !maps.Equal(got[0].Params, to{"target": screenURL}) {
				h.t.Errorf("open from stdin: launches %+v", got)
			}
		}
		h.sim.Set(to{"clear": true})
		h.Rimokon(open...).Want(2, "", screenOpenUsage)
		h.Rimokon(screenCommand(open, "a", "b")...).Want(2, "", screenOpenUsage)
		h.input("").Rimokon(screenCommand(open, "--stdin", "a")...).Want(2, "", screenOpenUsage)
		h.input("").Rimokon(screenCommand(open, "--stdin")...).Want(1, "", screenEmptyInput)
		h.input("  \n").Rimokon(screenCommand(open, "--stdin")...).Want(1, "", screenEmptyInput)
		h.input("\xff\n").Rimokon(screenCommand(open, "--stdin")...).Want(1, "", "rimokon: what came on stdin isn't UTF-8 text\n")
		if got := h.state().Launches; len(got) != 0 {
			h.t.Errorf("invalid open arguments launched %+v", got)
		}
		h.sim.Set(to{"errors": to{"ssap://system.launcher/open": screenDenied}})
		h.Rimokon(screenCommand(open, screenURL)...).Want(1, "", "rimokon: open failed: "+screenDenied+"\n")
	})
}

func TestScreenMediaKeys(t *testing.T) {
	h := newTV(t)
	for _, cmd := range []string{"play", "pause", "stop", "ff", "rew"} {
		h.Rimokon(cmd).Want(0, "", "")
	}
	if got := h.state().Media; !slices.Equal(got, []string{"play", "pause", "stop", "fastForward", "rewind"}) {
		t.Errorf("media = %q", got)
	}
	h.sim.Set(to{"errors": to{"ssap://media.controls/fastForward": screenDenied}, "unanswered": []string{"ssap://media.controls/pause"}})
	h.Rimokon("ff").Want(1, "", "rimokon: ff failed: "+screenDenied+"\n")
	h.Rimokon("pause").Want(1, "", "rimokon: pause failed: the TV didn't answer\n")
}

func TestScreenPairAgain(t *testing.T) {
	h := newTV(t)
	before := h.state().Prompts
	h.Rimokon("pair").Want(0, "paired.\n", prompt)
	if got := h.state().Prompts; got != before+1 {
		t.Errorf("pairing prompts = %d, want %d", got, before+1)
	}
	keyPath := h.Path(key)
	info, err := os.Stat(keyPath)
	must(t, err)
	data, err := os.ReadFile(keyPath)
	must(t, err)
	if info.Mode().Perm() != 0o600 || !regexp.MustCompile("^[0-9a-f]{32}\n?$").Match(data) {
		t.Error("pair did not save a 32-character hexadecimal key with mode 0600")
	}
	h.Rimokon("vol").Want(0, "12\n", "")
	h.sim.Set(to{"forget": true, "pairing": "deny"})
	const refused = "rimokon: pairing refused: 403 User denied access\n"
	h.Rimokon("vol").Want(1, "", prompt+refused) // a command that isn't about pairing goes no further either
	h.Rimokon("pair").Want(1, "", prompt+refused+"The TV refused this computer.\nTry: run it again and choose Yes on the TV.\n")
	before = h.state().Prompts
	for _, args := range [][]string{{"pair", "127.0.0.9"}, {"tv", "pair", "127.0.0.9"}} {
		h.Home.Rimokon(args...).Want(2, "", "rimokon: rimokon pair takes no address for the living (lg); to set up the TV at an address: rimokon setup <ip>\n")
	}
	if got := h.state().Prompts; got != before {
		t.Errorf("pairing with an address caused %d prompts", got-before)
	}
	h.sim.Set(to{"pairing": "accept"})
	h.Rimokon("pair").Want(0, "paired.\n", prompt)
}

func TestScreenUsageBeforeTheTVIsOff(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"power": "off"})
	for _, args := range [][]string{
		{"open", "https://example.com"}, {"type", "hi"}, {"gridtype", "x"}, {"shot"}, {"play"}, {"rew"},
	} {
		h.Rimokon(args...).WantMatch(1, "", unreachable)
	}
	// A mistake in the command is said first, whether the TV is on or not
	for _, args := range [][]string{{"open"}, {"type"}, {"gridtype"}, {"shot", "x.gif"}, {"peek", "soon"}} {
		if r := h.Rimokon(args...); r.Code != 2 || r.Out != "" || strings.Contains(r.Err, "not reachable") {
			t.Errorf("rimokon %q: exit %d, %q, %q", args, r.Code, r.Out, r.Err)
		}
	}
	h.Rimokon("pair").WantMatch(1, "", strings.Replace(unreachable, ` Is it on\? Try: rimokon on`, "", 1)+regexp.QuoteMeta("The TV's address answers, but refuses the remote's port.\n"+
		"Likely: LG Connect Apps (or Mobile TV On) is off, or the TV is in standby.\nTry: turn the TV on, then check that setting under Network.\n"))
}

func TestScreenDispatch(t *testing.T) {
	t.Run("scene", func(t *testing.T) {
		h := newTV(t)
		h.scene("pause", "notify from the scene\n")
		h.Rimokon("pause").Want(0, "", "")
		if s := h.state(); !slices.Equal(s.Media, []string{"pause"}) || len(s.Toasts) != 0 {
			t.Errorf("pause: media %q, toasts %q", s.Media, s.Toasts)
		}
	})
	t.Run("speaker", func(t *testing.T) {
		h := newTV(t)
		h.speaker()
		h.Rimokon("play").Want(0, "", "")
		h.Rimokon("open", "https://example.com").Want(0, "", "")
		if got := h.state().Media; !slices.Equal(got, []string{"play"}) {
			t.Errorf("media = %q", got)
		}
	})
	t.Run("named", func(t *testing.T) {
		h := newTwoTVs(t)
		bedroom := h.sim2
		h.Rimokon("bedroom", "play").Want(0, "", "")
		h.Rimokon("bed", "open", "https://example.com").Want(0, "", "")
		bedroom.Set(to{"keyboard": true})
		h.Rimokon("-t", "bedroom", "type", "hi").Want(0, "", "")
		h.Rimokon("bed", "shot", "bed.jpg").Want(0, "bed.jpg\n", "")
		if s := h.state(); len(s.Media) != 0 || s.Text != "" || s.Shots != 0 {
			t.Errorf("living received bedroom commands: media %q, text %q, shots %d", s.Media, s.Text, s.Shots)
		}
		if s := stateOf(t, bedroom); !slices.Equal(s.Media, []string{"play"}) || s.Text != "hi" || s.Shots != 1 || s.App != "com.webos.app.browser" {
			t.Errorf("bedroom: media %q, text %q, shots %d, app %q", s.Media, s.Text, s.Shots, s.App)
		}
	})
	t.Run("casting-only", func(t *testing.T) {
		h := newTV(t)
		h.tvs("living", tvSettings("living", "lg", h.host), tvSettings("box", "dlna", "127.0.0.9"))
		for _, args := range [][]string{
			{"box", "open", "https://example.com"}, {"-t", "box", "type", "hi"}, {"box", "gridtype", "x"},
			{"box", "shot"}, {"box", "peek"}, {"box", "play"}, {"box", "rew"}, {"box", "pair"}, {"box", "devmode", "status"},
		} {
			g := h.Rimokon(args...)
			if g.Code != 2 || !strings.HasPrefix(g.Err, "rimokon: the box (dlna) can't ") {
				t.Errorf("rimokon %v exited %d: %q", args, g.Code, g.Err)
			}
		}
	})
}
