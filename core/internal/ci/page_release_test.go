package ci

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The README and the home page say near the top which release they describe, so that people with an
// older Rimokon know why it lacks a command. That's the newest release with notes, as in flake.nix.
// Once a release has its notes, this writes its number on both pages:
//
//	RIMOKON_GOLDEN=write go test ./internal/ci -run TestThePagesSayTheirRelease
func TestThePagesSayTheirRelease(t *testing.T) {
	root := packagingRoot(t)
	notes, err := filepath.Glob(filepath.Join(root, "docs/release-notes/v*.md"))
	if err != nil {
		t.Fatal(err)
	}
	newest := newestRelease(notes)
	said := regexp.MustCompile(`(This page describes Rimokon )(\d+\.\d+\.\d+)\b`)
	for _, page := range []struct{ file, end string }{ // its opening goes up to end
		{"README.md", "\n## "},
		{"site/index.html", "\n</section>"},
	} {
		file := filepath.Join(root, page.file)
		opening, rest, ok := strings.Cut(packagingRead(t, file), page.end)
		numbers := said.FindAllStringSubmatch(opening, -1)
		switch {
		case !ok || len(numbers) != 1:
			t.Errorf("%s: its opening says %d times which release it describes, want once: This page describes Rimokon %s", page.file, len(numbers), newest)
		case numbers[0][2] == newest:
		case os.Getenv("RIMOKON_GOLDEN") == "write":
			opening = said.ReplaceAllString(opening, "${1}"+newest)
			if err := os.WriteFile(file, []byte(opening+page.end+rest), 0o644); err != nil {
				t.Fatal(err)
			}
		default:
			t.Errorf("%s describes Rimokon %s, and the newest release with notes is %s. Run, in core: RIMOKON_GOLDEN=write go test ./internal/ci -run TestThePagesSayTheirRelease",
				page.file, numbers[0][2], newest)
		}
	}
}

// newestRelease is the highest version among files named v0.13.0.md, by its numbers: 0.13.0 is newer than 0.9.0.
func newestRelease(files []string) string {
	var newest []int
	for _, f := range files {
		var version []int
		for _, n := range strings.Split(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "v"), ".md"), ".") {
			number, _ := strconv.Atoi(n) // (TestNixVersionNamesRevision keeps any other name out of the folder)
			version = append(version, number)
		}
		if slices.Compare(version, newest) > 0 {
			newest = version
		}
	}
	var words []string
	for _, n := range newest {
		words = append(words, strconv.Itoa(n))
	}
	return strings.Join(words, ".")
}

func TestTheNewestReleaseIsByItsNumbers(t *testing.T) {
	for want, files := range map[string][]string{
		"0.13.0": {"v0.13.0.md", "v0.9.0.md", "v0.12.1.md"},
		"0.13.1": {"v0.13.0.md", "v0.13.1.md"},
		"1.0.0":  {"v0.14.0.md", "v1.0.0.md"},
	} {
		if got := newestRelease(files); got != want {
			t.Errorf("the newest of %q is %s, want %s", files, got, want)
		}
	}
}
