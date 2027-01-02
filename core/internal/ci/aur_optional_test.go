package ci

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The guide says that the Arch packages list the optional programs as optional dependencies. So they list every one that
// its table has.
func TestArchPackagesListTheGuidesOptionalPrograms(t *testing.T) {
	_, table, _ := strings.Cut(packagingRead(t, filepath.Join(packagingRoot(t), "docs/install.md")), "\n### What each program is for\n")
	table, _, _ = strings.Cut(table, "\nThe AUR package lists the optional ones as optional dependencies")
	var optional []string
	for line := range strings.SplitSeq(table, "\n") {
		cells := strings.Split(line, "|") // (the first is what's before the line's own first |)
		if len(cells) < 4 || !strings.HasPrefix(cells[2], " optional: ") {
			continue
		}
		for _, name := range regexp.MustCompile("`([a-z0-9-]+)`").FindAllStringSubmatch(cells[3], -1) {
			optional = append(optional, strings.TrimSuffix(name[1], "-fresh")) // (either of LibreOffice's two will do)
		}
	}
	if len(optional) < 10 {
		t.Fatalf("the guide's table has only %q", optional)
	}
	for _, name := range aurPackages {
		text := aurPKGBUILD(t, name)
		var listed []string
		for _, item := range unquoteFields(append(packageField(text, "depends"), packageField(text, "optdepends")...)) {
			program, _, _ := strings.Cut(item, ":")
			listed = append(listed, program)
		}
		for _, program := range optional {
			if !slices.Contains(listed, program) {
				t.Errorf("%s doesn't list %s, which docs/install.md has as optional", name, program)
			}
		}
	}
}
