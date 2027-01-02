package ci

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A comment says what the code does, and why. The programs that this code took over from are gone,
// so one that explains a line by them explains nothing (#613).

// oldProgram is such a program in a comment: by a name it had, or by the language it was in.
var oldProgram = regexp.MustCompile(`(?i:python)|\b(?:tvcommon|lgtv|samsungtv|cectv|rokutv|beam-core)\b|\b\w+\.py\b|\b[Bb]ash\s(?:beam|rimokon)\b`)

// webAddress doesn't count: another project may be called so.
var webAddress = regexp.MustCompile(`https?://\S+|\bgithub\.com/\S+`)

// oldProgramsNamed are the comments that may name one, each with its reason. The words are a
// regular expression. An entry that nothing needs any more fails the test.
var oldProgramsNamed = []struct{ file, words, why string }{
	{"internal/ci/frozen_protocol_fixtures_test.go", `\bmake(?:_cast_frames)?\.py\b`, "what recorded a test's data, and how to record it again"},
	{"internal/cli/volume_policy.go", `soco-cli 0\.4\.82's action_processor\.py`, "a program of other people, which Rimokon can run"},
	{"internal/shared/apps/apps.go", `\bpython-androidtv\b|\bconstants\.py\b`, "other people's list, which has the apps' names"},
	{"internal/sim/sonos/group.go", `\bhomeassistant/components/sonos/speaker\.py\b`, "Home Assistant's code, which shows how late a speaker may learn of a change"},
}

// oldProgramProblems is every comment in the Go files, by path, that names an old program without
// being allowed to, and every entry that allows nothing.
func oldProgramProblems(t *testing.T, sources map[string]string) []string {
	t.Helper()
	var problems []string
	used := make([]bool, len(oldProgramsNamed))
	for path, source := range sources {
		files := token.NewFileSet()
		file, err := parser.ParseFile(files, path, source, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, group := range file.Comments {
			text := webAddress.ReplaceAllString(commentText(group), "")
			for i, n := range oldProgramsNamed {
				if allowed := regexp.MustCompile(n.words); n.file == path && allowed.MatchString(text) {
					used[i], text = true, allowed.ReplaceAllString(text, "")
				}
			}
			for _, at := range oldProgram.FindAllStringIndex(text, -1) {
				line := files.Position(group.Pos()).Line + strings.Count(text[:at[0]], "\n")
				problems = append(problems, fmt.Sprintf("core/%s:%d names an old program (%q): say what the code does and why, "+
					"or add the words to oldProgramsNamed with the reason", path, line, text[at[0]:at[1]]))
			}
		}
	}
	for i, n := range oldProgramsNamed {
		if !used[i] {
			problems = append(problems, fmt.Sprintf("no comment in core/%s says %q any more: take it off the list (%s)", n.file, n.words, n.why))
		}
	}
	slices.Sort(problems)
	return problems
}

// commentText is a comment without its marks, a line for each of its own.
func commentText(group *ast.CommentGroup) string {
	var lines []string
	for _, c := range group.List {
		for _, line := range strings.Split(c.Text, "\n") {
			lines = append(lines, strings.TrimLeft(line, "/* \t"))
		}
	}
	return strings.Join(lines, "\n")
}

// goSources is every Go file of ours, by its path in core.
func goSources(t *testing.T) map[string]string {
	t.Helper()
	core, sources := filepath.Join(packagingRoot(t), "core"), map[string]string{}
	err := filepath.WalkDir(core, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "vendor" {
			return filepath.SkipDir
		}
		if d.IsDir() || filepath.Ext(path) != ".go" {
			return nil
		}
		rel, err := filepath.Rel(core, path)
		if err != nil {
			return err
		}
		source, err := os.ReadFile(path)
		sources[filepath.ToSlash(rel)] = string(source)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return sources
}

func TestCommentsNameNoOldProgram(t *testing.T) {
	sources := goSources(t)
	if len(sources) < 500 {
		t.Errorf("read %d Go files: this test looks in the wrong place", len(sources))
	}
	for _, problem := range oldProgramProblems(t, sources) {
		t.Error(problem)
	}
}

func TestTheCommentCheckFindsAPlantedOne(t *testing.T) {
	const planted, apps = "internal/planted/planted.go", "internal/shared/apps/apps.go"
	for _, tc := range []struct{ name, file, source, found string }{
		{"a reason that's gone", planted, "// as the bash beam did\n", `:3 names an old program ("bash beam")`},
		{"over two lines", planted, "// That's how the bash\n// beam had it.\n", `:3 names an old program ("bash\nbeam")`},
		{"its second line", planted, "// A volume.\n// (tvcommon had it so)\n", `:4 names an old program ("tvcommon")`},
		{"a module", planted, "// The rules are discover.py's.\n", `:3 names an old program ("discover.py")`},
		{"behind the code", planted, "var said = 1 // lgtv's words\n", `:3 names an old program ("lgtv")`},
		{"the language", planted, "// As Python's split has it.\n", `:3 names an old program ("Python")`},
		{"a block", planted, "/*\n * beam-core does this.\n */\n", `:4 names an old program ("beam-core")`},
		{"inside a function", planted, "func f() {\n\t// samsungtv sent it twice\n}\n", `:4 names an old program ("samsungtv")`},
		{"words that only another file may say", planted, "// python-androidtv has it.\n", `:3 names an old program ("python")`},
		{"the same where they're allowed", apps, "// python-androidtv has it.\n", ""},
		{"beside them", apps, "// python-androidtv has it, and so has cectv.\n", `:3 names an old program ("cectv")`},
		{"a web address", planted, "// See https://github.com/somebody/samsungtv/blob/main/remote.py for the keys.\n", ""},
		{"what the code has", planted, "var kind, file = \"lgtv\", `tools/make.py`\n", ""},
		{"bash itself", planted, "// Bash completes the names, and bash reads the line.\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var found []string
			for _, problem := range oldProgramProblems(t, map[string]string{tc.file: "package p\n\n" + tc.source}) {
				if at, ok := strings.CutPrefix(problem, "core/"+tc.file); ok {
					found = append(found, at)
				}
			}
			if tc.found == "" && len(found) > 0 || tc.found != "" && (len(found) != 1 || !strings.HasPrefix(found[0], tc.found)) {
				t.Errorf("found %q, want %q", found, tc.found)
			}
		})
	}
	t.Run("an entry that allows nothing", func(t *testing.T) {
		problems := oldProgramProblems(t, map[string]string{planted: "package p\n"})
		if len(problems) != len(oldProgramsNamed) || !strings.Contains(problems[0], "take it off the list") {
			t.Errorf("found %q", problems)
		}
	})
}
