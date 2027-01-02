//go:build linux || darwin

package web

import (
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// Typing in Plex's search from the phone: the letters go onto its own keyboard, and the person hears it when
// that has changed (#176). Enter isn't pressed then, as it would choose whatever is there.
func TestTypingInPlexsSearch(t *testing.T) {
	w := newRemote(t)
	sim := contract.NewSim(t, func() (contract.Simulator, error) {
		return lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...)})
	})
	w.ConfigTOML("default='living'\n[tv.living]\nkind='lg'\nhost='" + sim.Host() + "'\n")
	equals(t, w.Rimokon("vol").Code, 0) // a person pairs it: the page doesn't
	w.Install("cast")                   // for its status
	w.Stub("tv-screen", "exit 1")
	w.start(startWeb{env: []string{"RIMOKON_TEST_NO_WOL=1"}})
	w.accepted("status", nil) // the page asks it first, and it says what kind of TV this is
	typed := func(grid map[string]any, query string) (answer object, text string, keys []string) {
		sim.Set(map[string]any{"clear": true})
		sim.Set(map[string]any{"app": "cdp-30", "letter_grid": grid})
		answer = w.api("type", object{"text": query, "enter": true})
		var s lg.State
		sim.State(&s)
		return answer, s.LetterGrid.Typed, s.Keys
	}
	answer, text, keys := typed(map[string]any{}, "star")
	jsonEqual(t, answer, successful(nil))
	equals(t, text, "star")
	equals(t, len(keys) > 4, true)

	answer, text, keys = typed(map[string]any{"rows": []string{"123456", "7890ab", "cdefgh", "ijklmn", "opqrst", "uvwxyz"}}, "star")
	jsonEqual(t, answer, object{"ok": false, "data": nil,
		"error": "Plex's keyboard has changed and Rimokon doesn't know the new one yet: pick the letters with the arrows"})
	equals(t, text, "")
	equals(t, len(keys), 0)

	// Its keyboard has no Arabic letters
	answer, text, keys = typed(map[string]any{}, "سبونج")
	jsonEqual(t, answer, object{"ok": false, "data": nil,
		"error": "Plex's keyboard has only a to z and digits, so some letters were left out"})
	equals(t, text, "")
	equals(t, len(keys), 0)
}
