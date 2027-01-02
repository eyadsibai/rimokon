package textfmt

import (
	"strings"
	"testing"
)

func TestAnd(t *testing.T) {
	for in, want := range map[string]string{"": "", "den": "den", "den bath": "den and bath", "den kitchen bath": "den, kitchen and bath"} {
		if got := And(strings.Fields(in)); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
