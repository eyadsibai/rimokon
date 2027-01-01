package cli

import (
	"regexp"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
)

// Every pattern of the program compiles: a wrong one would otherwise only be found where
// it's first used.
func TestLazyPatterns(t *testing.T) {
	texts := lazy.Patterns()
	if len(texts) < 150 {
		t.Fatalf("only %d patterns are known here", len(texts))
	}
	for _, text := range texts {
		if _, err := regexp.Compile(text); err != nil {
			t.Error(err)
		}
	}
}
