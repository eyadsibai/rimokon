package ci

import (
	"path/filepath"
	"regexp"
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
	// Each of these says what the app needs. Who reads which macOS reads there which Mac too, in whatever words
	oldest := regexp.MustCompile(`<key>LSMinimumSystemVersion</key><string>(\d+)`).FindStringSubmatch(read("macos/build-app.sh"))
	if oldest == nil {
		t.Fatal("build-app.sh doesn't say for which macOS the app is")
	}
	for _, file := range []string{"README.md", "docs/install.md", "docs/omarchy-and-mac.md", "site/index.html"} {
		said := 0
		for line := range strings.Lines(read(file)) {
			if !strings.Contains(line, "macOS "+oldest[1]) {
				continue
			}
			said++
			if !regexp.MustCompile(`\bM1\b`).MatchString(line) {
				t.Errorf("%s names the macOS that the app needs, and no M1: %s", file, line)
			}
		}
		if said == 0 {
			t.Errorf("%s doesn't say that the app needs macOS %s", file, oldest[1])
		}
	}
	// Homebrew would go on refusing to update v0.13.0's app, which runs commands that are gone
	_, guide, _ := strings.Cut(read("docs/install.md"), "\n## Coming from 0.13 or older\n")
	if !regexp.MustCompile("Intel.*`brew uninstall --cask beam`").MatchString(guide) {
		t.Errorf("the guide from 0.13 doesn't tell an Intel Mac to take the app out:\n%s", guide)
	}
}
