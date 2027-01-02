package ci

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The Go tests that need the Mac app compiled skip without their own variable. macos/test-shell.sh sets each, and runs that
// very test. Without its line a test would be skipped, and the job would stay green (#864).
func TestEachSwiftTestIsRunOnAMac(t *testing.T) {
	root := packagingRoot(t)
	script := packagingRead(t, "../../../macos/test-shell.sh")
	asked := regexp.MustCompile(`func (Test\w+)\(t \*testing\.T\) \{\n\tif os\.Getenv\("(RIMOKON_MAC_SWIFT_\w+)"\) != "1" \{`)
	found := 0
	err := filepath.WalkDir(filepath.Join(root, "core", "internal"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, "_darwin_test.go") {
			return err
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		tests := asked.FindAllStringSubmatch(string(source), -1)
		if named := strings.Count(string(source), `"RIMOKON_MAC_SWIFT_`); named != len(tests) {
			t.Errorf("%s: %d of %d such variables are asked for first thing in a test", path, len(tests), named)
		}
		dir, err := filepath.Rel(filepath.Join(root, "core"), filepath.Dir(path))
		if err != nil {
			return err
		}
		for _, test := range tests {
			found++
			line := regexp.MustCompile(`(?m)^` + test[2] + `=1 RIMOKON_CONTRACT_STRICT=1 go -C \.\./core test -count=1 -run '\^` + test[1] + `\$' -v \./` + regexp.QuoteMeta(filepath.ToSlash(dir)) + `$`)
			if !line.MatchString(script) {
				t.Errorf("macos/test-shell.sh has no line that runs %s with %s", test[1], test[2])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found < 4 {
		t.Errorf("found %d such tests, want the four of January 2027 at least", found)
	}
}
