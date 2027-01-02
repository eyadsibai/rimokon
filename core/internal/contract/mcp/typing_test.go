//go:build linux || darwin

package mcp

import (
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// An agent can't see the TV. Text that was sent while the TV's own keyboard isn't open goes nowhere in most apps
// (Plex and YouTube draw letters of their own), and rimokon type warns of that: so the agent is told, not "done" (#176).
func TestTypeTextSaysThatNoKeyboardIsOpen(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	sim := realLG(t, f, "living")
	c := f.launch(f.Home)
	typed := func() string {
		var s lg.State
		sim.State(&s)
		return s.Text
	}

	said := c.ok("type_text", object{"text": "dune"})
	for _, part := range []string{"keyboard isn't open", "Plex", "gridtype"} {
		if !strings.Contains(said, part) {
			t.Errorf("the agent is told %q, without %q", said, part)
		}
	}
	if strings.Contains(said, "done") || strings.Contains(said, "dune") {
		t.Errorf("the agent is told %q", said)
	}

	sim.Set(object{"keyboard": true, "text": ""})
	same(t, c.ok("type_text", object{"text": "dune"}), "done")
	same(t, typed(), "dune")
}
