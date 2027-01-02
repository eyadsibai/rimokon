package naming

import (
	"strings"
	"testing"
)

// A message begins with the program's name, and then says what it's about.
func TestFront(t *testing.T) {
	for want, about := range map[string][]string{
		"rimokon: ":               {},
		"rimokon: web: ":          {"web"},
		"rimokon: living: ":       {"living", ""},
		"rimokon: pipe: ":         {"", "pipe"},
		"rimokon: living: pipe: ": {"living", "pipe"},
	} {
		if got := Front(about...); got != want {
			t.Errorf("about %q: %q, want %q", strings.Join(about, ", "), got, want)
		}
	}
}
