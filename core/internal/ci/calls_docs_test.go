package ci

import (
	"maps"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// The page on settings names each app that [calls] knows, and says which of them only count when they're asked
// for (#190).
func TestSettingsPageNamesTheAppsForCalls(t *testing.T) {
	_, part, _ := strings.Cut(packagingRead(t, filepath.Join(packagingRoot(t), "docs/configuration.md")), "\n### Calls on this computer\n")
	part, _, _ = strings.Cut(part, "\n### ")
	names := regexp.MustCompile("`([a-z-]+)`")
	said := map[string]bool{}
	for _, line := range strings.Split(part, "\n") {
		if !strings.HasPrefix(line, "- **") {
			continue
		}
		for _, name := range names.FindAllStringSubmatch(line, -1) {
			if name[1] != "only" { // the setting
				said[name[1]] = strings.HasPrefix(line, "- **Quiet apps")
			}
		}
	}
	if _, quiet := config.CallApps(); !maps.Equal(said, quiet) {
		t.Errorf("the page has these apps (true for a quiet one): %v\nand the settings know these: %v", said, quiet)
	}
}
