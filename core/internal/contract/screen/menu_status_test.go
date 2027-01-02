//go:build linux || darwin

package screen

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

func TestMenuScreenPredicates(t *testing.T) {
	h := newHome(t)
	predicates := printedScreenPredicates(t, h.Home)
	for _, tc := range []struct {
		mode                   string
		active, extend, mirror int
	}{
		{"off", 1, 1, 1},
		{"extend", 0, 0, 1},
		{"mirror", 0, 1, 0},
		{"headless", 0, 1, 1},
	} {
		switch tc.mode {
		case "extend":
			h.Screen("extend").Want(0, extended, "")
		case "mirror":
			h.Screen("off").Want(0, off, "")
			h.Screen("mirror").Want(0, mirrored, "")
		case "headless":
			h.Screen("off").Want(0, off, "")
			h.Screen("headless", "on").Want(0, headless, "")
		}
		h.Rimokon("screen", "status", "--active").Want(tc.active, "", "")
		h.Rimokon("screen", "status", "--active=extend").Want(tc.extend, "", "")
		h.Rimokon("screen", "status", "--active=mirror").Want(tc.mirror, "", "")
		for i, code := range []int{tc.active, tc.extend, tc.mirror} {
			h.Run("bash", "-c", predicates[i]).Want(code, "", "")
		}
	}
	h.Screen("off")
	h.Untouched(nil)
}

// Exercise the shell predicates from the generated rows, as stored in the
// user's menu.
func printedScreenPredicates(t *testing.T, h *contract.Home) [3]string {
	t.Helper()
	r := h.Rimokon("menu", "print")
	if r.Code != 0 || r.Err != "" {
		t.Fatalf("menu print: exit %d, %s", r.Code, r.Err)
	}
	var rows map[string]struct {
		When, Checked string
	}
	text := strings.TrimSuffix(strings.TrimSpace(r.Out), ",")
	if err := json.Unmarshal([]byte("{"+text+"}"), &rows); err != nil {
		t.Fatal(err)
	}
	predicates := [3]string{rows["tv.screen.off"].When, rows["tv.screen.extend"].Checked, rows["tv.screen.mirror"].Checked}
	for _, predicate := range predicates {
		if predicate == "" {
			t.Fatal("missing screen predicate")
		}
	}
	return predicates
}
