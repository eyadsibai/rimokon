package ci

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var versionStamp = regexp.MustCompile(`-X"?\s+"?([^\s"=]+)/internal/version\.release=`)

// go build says nothing when -X names a variable that isn't there, and the program then doesn't know
// its version. So each stamp is taken as its file has it, and the program built with it is asked.
func TestEveryVersionStampReachesTheProgram(t *testing.T) {
	root := packagingRoot(t)

	printed := map[string]string{}
	known := []string{
		".github/workflows/ci.yml", ".github/workflows/linux-packages.yml", ".github/workflows/release.yml", "flake.nix",
		"packaging/aur/rimokon/PKGBUILD", "packaging/homebrew/Formula/rimokon.rb",
	}
	if got := filesWithVersionStamps(t, root); !slices.Equal(got, known) {
		t.Errorf("files with a version stamp: %q, want %q", got, known)
	}
	for _, path := range known {
		stamps := versionStamp.FindAllStringSubmatch(packagingRead(t, filepath.Join(root, path)), -1)
		if len(stamps) != 1 {
			t.Errorf("%s: %d version stamps, want 1", path, len(stamps))
			continue
		}
		stamp := stamps[0][1]
		if printed[stamp] == "" {
			bin := filepath.Join(t.TempDir(), "rimokon")
			build := exec.Command("go", "build", "-ldflags=-X "+stamp+"/internal/version.release=v9.8.7", "-o", bin, "./cmd/rimokon")
			build.Dir = filepath.Join(root, "core")
			if out, err := build.CombinedOutput(); err != nil {
				t.Fatalf("go build: %v\n%s", err, out)
			}
			ask := exec.Command(bin, "version")
			ask.Env = append(os.Environ(), "HOME="+t.TempDir())
			out, err := ask.CombinedOutput()
			if err != nil {
				t.Fatalf("version: %v\n%s", err, out)
			}
			printed[stamp] = strings.TrimSpace(string(out))
		}
		if !strings.HasSuffix(printed[stamp], " v9.8.7") {
			t.Errorf("%s: a program built with %s for v9.8.7 says %q", path, stamp, printed[stamp])
		}
	}
}

// filesWithVersionStamps are those that build this source's program for a release or a package.
func filesWithVersionStamps(t *testing.T, root string) []string {
	var found []string
	for _, top := range []string{".github", "flake.nix", "install.sh", "macos", "packaging", "scripts"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d os.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return err
			}
			rel, err := filepath.Rel(root, path)
			// (check-upgrade.sh builds v0.12.0's source, which has the module's old name)
			if err == nil && rel != "packaging/aur/check-upgrade.sh" && versionStamp.MatchString(packagingRead(t, path)) {
				found = append(found, rel)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(found)
	return found
}
