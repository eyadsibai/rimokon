package cli

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode"

	"github.com/eyadsibai/rimokon/core/internal/device"
	simlg "github.com/eyadsibai/rimokon/core/internal/sim/lg"
	simsamsung "github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

// hostile is what a TV could call something to write on the terminal, or a line of its own on it.
const hostile = "\x1b]0;owned\x07Bad\u009b2J\nliving is paused."

// linesSaid is how many lines a person sees, -1 when a control character is among them.
func linesSaid(said string) int {
	if strings.ContainsFunc(said, func(r rune) bool { return r != '\n' && unicode.IsControl(r) }) {
		return -1
	}
	return strings.Count(said, "\n")
}

// An input's ID, the app on screen, a TV's own name and why it refused are the TV's words too: they're
// printed clean, while the TV gets its ID as it gave it.
func TestWhatATVSaysIsPrintable(t *testing.T) {
	const id = "HDMI_9\x1b[2J\nliving is paused."
	lg, err := simlg.Start(simlg.Options{ExtraInput: [2]string{id, "Beamer"}})
	if err != nil {
		t.Fatal(err)
	}
	defer lg.Close()
	samsung, err := simsamsung.Start(simsamsung.Options{Name: hostile, Model: "Q60" + hostile})
	if err != nil {
		t.Fatal(err)
	}
	defer samsung.Close()
	sandbox(t, fmt.Sprintf("[tv.living]\nkind = 'lg'\nhost = '%s'\n[tv.bed]\nkind = 'samsung'\nhost = '%s'\n", lg.Host(), samsung.Host()))
	say := func(want int, args ...string) string {
		t.Helper()
		_, out, errs, _ := runBeam(t, args...)
		if got := linesSaid(out + errs); got != want {
			t.Errorf("%q: %d lines, not %d: %q, %q", args, got, want, out, errs)
		}
		return out + errs
	}
	if code, _, errs, _ := runBeam(t, "-t", "living", "tv", "pair"); code != 0 {
		t.Fatal(errs)
	}
	say(5, "-t", "living", "input")
	for _, words := range [][]string{{"beamer"}, {"--exact", id}} {
		if err := lg.Set(map[string]any{"app": "netflix"}); err != nil {
			t.Fatal(err)
		}
		if said := say(1, append([]string{"-t", "living", "input"}, words...)...); said != "switched to HDMI_9[2J living is paused. (Beamer)\n" {
			t.Errorf("%q: %q", words, said)
		}
		if app := lg.State().App; !strings.Contains(app, "\x1b[2j\nliving") { // the ID, in the simulator's name for its app
			t.Errorf("the TV was asked for another input: %q", app)
		}
	}
	say(3, "-t", "living", "tv", "status") // the input's app is on screen
	if err := lg.Set(map[string]any{"errors": map[string]any{"ssap://audio/setVolume": "500 " + hostile}}); err != nil {
		t.Fatal(err)
	}
	say(1, "-t", "living", "vol", "5")
	say(3, "-t", "bed", "tv", "status")
}

// Whatever a driver's error quotes, the command that reports it keeps controls from the terminal.
func TestAnErrorsControlsAreNotPrinted(t *testing.T) {
	for _, err := range []error{errors.New(hostile), device.Errorf(device.ErrRefused, hostile), &device.ToolError{Tool: "dlna", Err: errors.New(hostile)}} {
		for _, failed := range []bool{false, true} {
			var out strings.Builder
			c := &command{beam: &beam{stderr: &out}, drv: reporter{}}
			c.report(&out, "app", err, failed)
			if linesSaid(out.String()) != 2 { // a newline stays: some errors have two lines
				t.Errorf("%q", out.String())
			}
		}
	}
}

type reporter struct{ device.Driver }

func (reporter) Info() device.Info { return device.Info{Kind: "lg", Name: "tv"} }
