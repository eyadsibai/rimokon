package ci

import (
	"path/filepath"
	"strings"
	"testing"
)

// The print-only migration must identify the new logical destination, so
// users with managed config links do not replace the former plain file.
func TestMigrationDocsNameTheNewManagedConfig(t *testing.T) {
	root := packagingRoot(t)
	for _, path := range []string{"docs/configuration.md", "docs/release-notes/v0.11.0.md", "docs/install.md"} {
		t.Run(path, func(t *testing.T) {
			text := packagingRead(t, filepath.Join(root, path))
			command := "rimokon"
			if strings.Contains(path, "release-notes") {
				command = "beam" // what that version said
			}
			for _, phrase := range []string{command + " settings migrate --print", "new `config.toml`", "`~/.config/" + command + "/config.toml`", "old `config`"} {
				if !strings.Contains(text, phrase) {
					t.Errorf("missing migration guidance %q", phrase)
				}
			}
		})
	}
}
