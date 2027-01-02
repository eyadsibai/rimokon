package ci

import (
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The documents show somebody new where things are. What they show has to be there; they needn't show every package (#613).

var (
	folderNames = regexp.MustCompile(`^(?:[a-z0-9_.-]+/)+$`)
	folderCell  = regexp.MustCompile("(?m)^\\| (`core/[^|]+) \\|")
	quotedWord  = regexp.MustCompile("`([^`]+)`")
)

// drawnFolders are the folders of a drawn layout. A name that ends in a slash is one, and what it holds is drawn below,
// further to the right. More names on a line are beside its first one, and the words after them say what it's for.
func drawnFolders(drawing string) (folders []string) {
	type folder struct {
		indent int
		path   string
	}
	var in []folder
	for line := range strings.Lines(drawing) {
		words := strings.Fields(line)
		if len(words) == 0 || !folderNames.MatchString(words[0]) {
			continue // more words for the line above
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		for len(in) > 0 && in[len(in)-1].indent >= indent {
			in = in[:len(in)-1]
		}
		first := path.Clean(words[0])
		if len(in) > 0 {
			first = path.Join(in[len(in)-1].path, first)
		}
		in, folders = append(in, folder{indent, first}), append(folders, first)
		for _, word := range words[1:] {
			if !folderNames.MatchString(word) {
				break
			}
			folders = append(folders, path.Join(path.Dir(first), word))
		}
	}
	return folders
}

// listedFolders are those in the first column of a table: `core/internal/shared/jsonv`, `weburl`.
func listedFolders(text string) (folders []string) {
	for _, cell := range folderCell.FindAllStringSubmatch(text, -1) {
		names := quotedWord.FindAllStringSubmatch(cell[1], -1)
		for i, name := range names {
			folder := strings.TrimSuffix(name[1], "/...")
			if i > 0 {
				folder = path.Join(path.Dir(names[0][1]), folder)
			}
			folders = append(folders, folder)
		}
	}
	return folders
}

func TestFoldersInALayout(t *testing.T) {
	drawn := drawnFolders("core/\n  cmd/tool/   the program; its docs/ are elsewhere\n  internal/drivers/\n    lg/  cec/   a driver\n" +
		"                for each\n  internal/web/  mcp/  ...    the page\n")
	if want := []string{"core", "core/cmd/tool", "core/internal/drivers", "core/internal/drivers/lg", "core/internal/drivers/cec",
		"core/internal/web", "core/internal/mcp"}; !slices.Equal(drawn, want) {
		t.Errorf("drawn: %q, want %q", drawn, want)
	}
	listed := listedFolders("| Path | What it is |\n|---|---|\n| `core/internal/shared/...` | `ws` and others |\n| `core/internal/cli` | |\n" +
		"| `core/internal/shared/jsonv`, `weburl` | In `jsonv` |\n")
	if want := []string{"core/internal/shared", "core/internal/cli", "core/internal/shared/jsonv", "core/internal/shared/weburl"}; !slices.Equal(listed, want) {
		t.Errorf("listed: %q, want %q", listed, want)
	}
}

func TestDocumentsShowFoldersThatExist(t *testing.T) {
	_, drawing, _ := strings.Cut(ciPlanRead(t, "docs/go-redesign.md"), "\n## Inside: the Go program\n")
	_, drawing, _ = strings.Cut(drawing, "\n```\n")
	drawing, _, _ = strings.Cut(drawing, "\n```\n")
	for document, folders := range map[string][]string{
		"docs/go-redesign.md": drawnFolders(drawing),
		"CONTRIBUTING.md":     listedFolders(ciPlanRead(t, "CONTRIBUTING.md")),
	} {
		if len(folders) < 10 {
			t.Errorf("%s shows %d folders: this test looks in the wrong place", document, len(folders))
		}
		for _, folder := range folders {
			if there, _ := filepath.Glob(filepath.Join(packagingRoot(t), folder, "*")); len(there) == 0 {
				t.Errorf("%s shows %s, which isn't there", document, folder)
			}
		}
	}
}
