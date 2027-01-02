//go:build linux || darwin

package lg

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// rimokon gridtype, and the pipe's typing, in Plex's search as the simulator has it (sim/lg/lettergrid.go): with
// the keyboard that Rimokon knows, and with ones that an update changed.

const (
	plexChanged  = "Plex's keyboard has changed and Rimokon doesn't know the new one yet: pick the letters with the arrows"
	plexUnseen   = "the letters don't show up in Plex's search box: the app may have changed, so pick them with the arrows"
	plexMissing  = "a letter didn't show up in Plex's search box, so typing stopped there: look at the TV"
	plexNoSearch = "open Plex's search first: its letter grid isn't on the screen"
	plexLacks    = "Plex's keyboard has only a to z and digits, so some letters were left out"
)

// inPlex is the home with Plex's search open on the TV, its keyboard changed so.
func (h *home) inPlex(grid to) *home {
	h.t.Helper()
	if grid == nil {
		grid = to{}
	}
	h.sim.Set(to{"app": "cdp-30", "letter_grid": grid})
	return h
}

// wantTyped checks what's in the search box on the TV.
func (h *home) wantTyped(want string) {
	h.t.Helper()
	if got := h.state().LetterGrid.Typed; got != want {
		h.t.Errorf("the box has %q, want %q (keys %q)", got, want, h.state().Keys)
	}
}

// presses is how often OK was pressed.
func (h *home) presses() (n int) {
	h.t.Helper()
	for _, key := range h.state().Keys {
		if key == "ENTER" {
			n++
		}
	}
	return n
}

// says checks the pipe's next lines.
func (p *screenPipe) says(lines ...string) {
	p.h.t.Helper()
	for _, line := range lines {
		p.say(line)
	}
}

func TestLetterGridTyping(t *testing.T) {
	h := newTV(t).inPlex(nil)
	h.Rimokon("gridtype", "hill").Want(0, "", "")
	h.wantTyped("hill")
	h.Rimokon("gridtype", "--replace", "Ab", "0").Want(0, "", "")
	h.wantTyped("ab 0")
}

// A TV may still have the keyboard from before: its keys are elsewhere, and the wide ones in another order.
func TestLetterGridOlderKeyboard(t *testing.T) {
	h := newTV(t).inPlex(to{"older": true, "typed": "old"})
	h.Rimokon("gridtype", "--replace", "Ab", "0").Want(0, "", "")
	h.wantTyped("ab 0")
}

// The TV's own remote left the highlight on the filters, above the letters.
func TestLetterGridFromTheFilters(t *testing.T) {
	h := newTV(t).inPlex(nil)
	h.sim.Set(to{"remote": []string{"UP"}})
	h.Rimokon("gridtype", "hill").Want(0, "", "")
	h.wantTyped("hill")
}

// Plex's keyboard has no Arabic letters. They're left out, which the command says, and the remote's pipe: nothing
// in the box would be the only sign of it. An accent is left off, without a word.
func TestLetterGridLettersWithoutAKey(t *testing.T) {
	h := newTV(t).inPlex(nil)
	failed(t, h.Rimokon("gridtype", "سبونج"), "", plexLacks)
	if h.wantTyped(""); len(h.state().Keys) != 0 {
		t.Errorf("pressed %q", h.state().Keys)
	}
	failed(t, h.Rimokon("gridtype", "bob سبونج"), "", plexLacks)
	h.wantTyped("bob ")
	h.Rimokon("gridtype", "--replace", "A-b, é ٢").Want(0, "", "")
	h.wantTyped("ab e 2")

	h.sim.Set(to{"app": "com.webos.app.livetv"})
	p := h.pipe("tv").opened()
	h.inPlex(nil)
	p.say(`{"app": "cdp-30", "grid": "Plex"}`)
	p.send("text س")
	p.says(`{"grid_left": 1}`, `{"grid_left": 0}`, `{"grid_left": 0, "grid_error": "`+plexLacks+`"}`)
	p.send("text a") // the next letter that goes takes it back
	p.says(`{"grid_left": 1}`, `{"grid_left": 0}`, `{"grid_error": ""}`)
	p.close()
	h.wantTyped("a")
}

// More than the box has room for isn't seen there, which says nothing of the keyboard.
func TestLetterGridFullBox(t *testing.T) {
	long := strings.Repeat("mw", 15)
	h := newTV(t).inPlex(to{"typed": long})
	h.Rimokon("gridtype", "abab").Want(0, "", "")
	h.wantTyped(long + "abab")
}

// An update gave the app another keyboard: the command says so before it presses anything.
func TestLetterGridChanged(t *testing.T) {
	for name, grid := range map[string]to{
		"digits first":   {"rows": []string{"123456", "7890ab", "cdefgh", "ijklmn", "opqrst", "uvwxyz"}},
		"a row more":     {"rows": []string{"123456", "abcdef", "ghijkl", "mnopqr", "stuvwx", "yz7890"}},
		"a letter more":  {"rows": []string{"abcdef", "ghijkl", "mnñopq", "rstuvw", "xyz123", "456789"}},
		"as on a PC":     {"rows": []string{"qwertyuiop", "asdfghjkl", "zxcvbnm"}},
		"elsewhere":      {"at": []int{400, 200}},
		"bigger":         {"at": []int{70, 110}, "pitch": 46},
		"seven in a row": {"rows": []string{"abcdefg", "hijklmn", "opqrstu", "vwxyz12", "3456789"}, "pitch": 32},
	} {
		t.Run(name, func(t *testing.T) {
			h := newTV(t).inPlex(grid)
			from := time.Now()
			failed(t, h.Rimokon("gridtype", "star"), "", plexChanged)
			if took := time.Since(from); took > 10*time.Second {
				t.Errorf("it took %v to notice", took)
			}
			if h.wantTyped(""); h.presses() != 0 {
				t.Errorf("pressed %q", h.state().Keys)
			}
		})
	}
}

// The app opens the TV's own keyboard now, which has letters too. That one takes the text itself, so the command
// says what to use instead.
func TestLetterGridTheTVsOwnKeyboard(t *testing.T) {
	const own = "the TV's own keyboard is open: type on it with rimokon type"
	h := newTV(t)
	h.sim.Set(to{"app": "cdp-30", "keyboard": true})
	failed(t, h.Rimokon("gridtype", "star"), "", own)
	h.inPlex(to{"rows": []string{"1234567890", "qwertyuiop", "asdfghjkl", "zxcvbnm"}, "at": []int{240, 300}, "pitch": 50})
	failed(t, h.Rimokon("gridtype", "star"), "", own)
	if h.wantTyped(""); len(h.state().Keys) != 0 || h.state().Text != "" {
		t.Errorf("pressed %q, and typed %q", h.state().Keys, h.state().Text)
	}
}

// The keys are where they were, but the letters don't show where the search box was: it stops at the first one,
// and doesn't wait for each of the others.
func TestLetterGridLettersDontShow(t *testing.T) {
	h := newTV(t).inPlex(to{"blank": true})
	from := time.Now()
	failed(t, h.Rimokon("gridtype", "abcdef"), "", plexUnseen)
	h.wantTyped("a")
	if took := time.Since(from); took > 12*time.Second {
		t.Errorf("it took %v", took)
	}
}

// The app takes two letters and hangs: what's in the box is the beginning of the word, and the command says so.
func TestLetterGridAppHangs(t *testing.T) {
	h := newTV(t).inPlex(to{"takes": 2})
	failed(t, h.Rimokon("gridtype", "abcdef"), "", plexMissing)
	h.wantTyped("ab")
	if got := h.presses(); got != 3 {
		t.Errorf("pressed OK %d times", got)
	}
}

// The search is closed, or the TV goes off, in the middle of a word. Neither is a changed keyboard.
func TestLetterGridGoesAway(t *testing.T) {
	for name, tc := range map[string]struct {
		change to
		why    string
	}{
		"the search is closed": {to{"letter_grid": nil}, plexNoSearch},
		"the TV goes off":      {to{"power": "off"}, "lost the connection to the TV"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newTV(t).inPlex(nil)
			p := h.Start("gridtype", strings.Repeat("a0", 20))
			h.Until("the first letters", func() bool { return h.presses() > 1 || p.Ended() })
			h.sim.Set(tc.change)
			failed(t, p.Wait(), "", tc.why)
		})
	}
}

// The remote's pipe says it once, at once, and doesn't try again with what's left.
func TestLetterGridPipe(t *testing.T) {
	h := newTV(t)
	p := h.pipe("tv").opened()
	h.inPlex(to{"rows": []string{"qwerty", "uiopas", "dfghjk", "lzxcvb", "nm1234", "567890"}})
	p.say(`{"app": "cdp-30", "grid": "Plex"}`)
	p.send("text star")
	p.say(`{"grid_left": 0, "grid_error": "` + plexChanged + ` (4 typed in the box didn't reach the TV)"}`)
	if h.wantTyped(""); len(h.state().Keys) != 0 {
		t.Errorf("pressed %q", h.state().Keys)
	}
	// A letter more shows that nothing of the last ones is still going on
	h.inPlex(nil)
	p.send("text b")
	p.says(`{"grid_left": 1}`, `{"grid_left": 0}`, `{"grid_error": ""}`)
	h.wantTyped("b")
	if keys := h.state().Keys; !slices.Equal(keys, []string{"RIGHT", "ENTER"}) {
		t.Errorf("pressed %q", keys)
	}
	h.inPlex(to{"blank": true})
	p.send("text abc")
	p.says(`{"grid_left": 3}`, `{"grid_left": 0, "grid_error": "`+plexUnseen+` (2 typed in the box didn't reach the TV)"}`)
	// With nothing left after the letter that didn't show, there's nothing to count
	h.inPlex(to{"takes": 1})
	p.send("text ab")
	p.says(`{"grid_left": 2}`, `{"grid_left": 1}`, `{"grid_left": 0, "grid_error": "`+plexMissing+`"}`)
	p.close()
}

// The phone's page starts a pipe for the first letters, which are there before the TV has said what is on
// its screen. They go onto the letter grid all the same, and on a TV that says nothing of its keyboard too.
func TestLetterGridPipeTypesAtOnce(t *testing.T) {
	for name, late := range map[string]int{"a TV that answers": 0, "nothing about its keyboard": 3600} {
		t.Run(name, func(t *testing.T) {
			h := newTV(t).inPlex(nil)
			h.sim.Set(to{"keyboard_delay": late})
			p := h.pipe("tv")
			p.send("text star")
			p.CloseInput()
			p.Wait()
			if h.wantTyped("star"); h.state().Text != "" {
				t.Errorf("the TV's own keyboard got %q", h.state().Text)
			}
		})
	}
}

// With the TV's own keyboard open in the same app, they go there. The TV may say that later than what the app is.
func TestLetterGridPipeTypesAtOnceOnTheTVsKeyboard(t *testing.T) {
	h := newTV(t).inPlex(nil)
	h.sim.Set(to{"keyboard": true, "keyboard_delay": 0.3})
	p := h.pipe("tv")
	p.send("text star")
	p.CloseInput()
	p.Wait()
	if h.wantTyped(""); h.state().Text != "star" {
		t.Errorf("the TV's own keyboard got %q", h.state().Text)
	}
}
