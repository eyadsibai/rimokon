package ci

import (
	"path/filepath"
	"strings"
	"testing"
)

// v0.13.0 was the last version for a Mac with an Intel processor. Homebrew says so when somebody
// installs the app there, and nothing is built for one any more.
func TestMacsHaveAnM1OrNewer(t *testing.T) {
	read := func(file string) string { return packagingRead(t, filepath.Join(packagingRoot(t), file)) }
	packagingRequireContains(t, read("packaging/homebrew/Casks/rimokon.rb"), "\n  depends_on arch: :arm64\n")
	packagingRequireContains(t, read("macos/build-app.sh"), "\nswift build -c release --arch arm64\n")
	packagingRequireContains(t, read("flake.nix"), `"aarch64-darwin"`)
	packagingRequireContains(t, read(".github/workflows/ci.yml"), " darwin/arm64;")
	for _, file := range []string{"macos/build-app.sh", "flake.nix", "flake.lock", ".github/workflows/ci.yml", ".github/workflows/release.yml"} {
		for _, intel := range []string{"x86_64-darwin", "darwin/amd64", "--arch x86_64"} {
			if strings.Contains(read(file), intel) {
				t.Errorf("%s still has %s", file, intel)
			}
		}
	}
	for _, file := range []string{"README.md", "docs/install.md", "docs/omarchy-and-mac.md", "site/index.html"} {
		if !strings.Contains(read(file), "a Mac with an M1 or newer") {
			t.Errorf("%s doesn't say that the app needs a Mac with an M1 or newer", file)
		}
	}
	// Homebrew would go on refusing to update v0.13.0's app, which runs commands that are gone
	_, guide, _ := strings.Cut(read("docs/install.md"), "\n## Coming from 0.13 or older\n")
	packagingRequireContains(t, guide, "on a Mac with an Intel processor:** ", "`brew uninstall --cask beam`")
}
