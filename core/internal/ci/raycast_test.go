package ci

import (
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// A command from Raycast goes to the TV that was picked there, so the extension takes every variable that gives
// a TV another address out of what it hands on. One that a new kind of TV brings has to be in its list too.
func TestRaycastTakesOutEveryAddressVariable(t *testing.T) {
	file := filepath.Join(packagingRoot(t), "raycast", "src", "rimokon.ts")
	list := regexp.MustCompile(`(?s)export const addressVariables = \[(.*?)\];`).FindStringSubmatch(packagingRead(t, file))
	if list == nil {
		t.Fatalf("%s has no list addressVariables", file)
	}
	var names []string
	// (one on each line, and none of a comment's)
	for _, quoted := range regexp.MustCompile(`(?m)^\s*"([^"]+)",$`).FindAllStringSubmatch(list[1], -1) {
		names = append(names, quoted[1])
	}
	slices.Sort(names)
	if want := config.AddressVariables(); !slices.Equal(names, want) {
		t.Errorf("%s takes out %q, and the program goes by %q", file, names, want)
	}
}
