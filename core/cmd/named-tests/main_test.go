package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

// module is a small one, whose tests do what a job has to notice.
func module(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod": "module example.test/some\n\ngo 1.24\n",
		"some/some_test.go": `package some

import "testing"

func TestRuns(t *testing.T)   { t.Run("part", func(*testing.T) {}) }
func TestRunsToo(*testing.T)  {}
func TestSkips(t *testing.T)  { t.Skip("nothing to look at here") }
func TestPart(t *testing.T)   { t.Run("half", func(t *testing.T) { t.Skip("only half of it") }) }
func TestFails(t *testing.T)  { t.Error("it's broken") }
`,
		"quiet/quiet_test.go": "package quiet\n\nimport \"testing\"\n\nfunc TestMain(*testing.M) {}\n\nfunc TestRuns(*testing.T) {}\n",
		"wrong/wrong_test.go": "package wrong\n\nimport \"testing\"\n\nfunc TestRuns(*testing.T) { nothing() }\n",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	t.Setenv("GOFLAGS", "") // a package's build has -mod=vendor there
}

func TestEachNamedTestHasToRun(t *testing.T) {
	module(t)
	for _, c := range []struct {
		name  string
		tests picked
		wrong []string // what it says, a line for each; none when all is well
	}{
		{"all ran", picked{pkg: "./some", tests: []string{"TestRuns", "TestRunsToo"}}, nil},
		{"one has another name now", picked{pkg: "./some", tests: []string{"TestRuns", "TestRan"}},
			[]string{"./some: TestRan didn't run: has it another name now?"}},
		{"one skips itself", picked{pkg: "./some", tests: []string{"TestRuns", "TestSkips"}}, []string{"./some: TestSkips was skipped"}},
		{"a part of one does", picked{pkg: "./some", tests: []string{"TestPart"}}, []string{"./some: TestPart/half was skipped"}},
		{"it may", picked{pkg: "./some", tests: []string{"TestRuns", "TestSkips", "TestPart"}, maySkip: []string{"TestSkips", "TestPart/half"}}, nil},
		{"one fails", picked{pkg: "./some", tests: []string{"TestRuns", "TestFails"}}, []string{"./some: go test: exit status 1"}},
		{"a package that runs none", picked{pkg: "./quiet", tests: []string{"TestRuns"}}, []string{"./quiet: TestRuns didn't run: has it another name now?"}},
		{"one that isn't Go", picked{pkg: "./wrong", tests: []string{"TestRuns"}}, []string{"./wrong: go test: exit status 1"}},
		{"and one that's gone", picked{pkg: "./gone", tests: []string{"TestRuns"}}, []string{"./gone: go test: exit status 1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var said strings.Builder
			if wrong := c.tests.run(false, &said); !slices.Equal(wrong, c.wrong) {
				t.Errorf("it says %q, want %q. The tests said:\n%s", wrong, c.wrong, said.String())
			}
			// What the tests say is in the job's log as it was
			for name, line := range map[string]string{"TestRuns": "--- PASS: TestRuns/part (", "TestSkips": "nothing to look at here\n", "TestFails": "it's broken\n"} {
				if c.tests.pkg == "./some" && slices.Contains(c.tests.tests, name) && !strings.Contains(said.String(), line) {
					t.Errorf("the log doesn't have %q:\n%s", line, said.String())
				}
			}
		})
	}
}

func TestASetIsRunToItsEnd(t *testing.T) {
	module(t)
	before := sets
	t.Cleanup(func() { sets = before })
	sets = map[string][]picked{"well": {{pkg: "./some", tests: []string{"TestRuns"}}},
		"ill": {{pkg: "./some", tests: []string{"TestSkips"}}, {pkg: "./quiet", tests: []string{"TestRuns"}}}}
	var said strings.Builder
	if err := run([]string{"well"}, &said); err != nil {
		t.Errorf("a set whose tests all ran: %v", err)
	}
	err := run([]string{"ill"}, &said)
	if err == nil || err.Error() != "./some: TestSkips was skipped\n./quiet: TestRuns didn't run: has it another name now?" {
		t.Errorf("a set with two that didn't: %v", err)
	}
	for _, args := range [][]string{nil, {"worse"}, {"-race"}, {"well", "ill"}, {"-v", "well"}} {
		if err := run(args, &said); err != errUsage {
			t.Errorf("%q: %v, want how to use it", args, err)
		}
	}
}

// A Mac looks for data races too. The detector needs a C compiler, which isn't everywhere: a go that only says what it's
// asked stands in.
func TestTheRaceDetectorIsAskedFor(t *testing.T) {
	bin, before := t.TempDir(), sets
	t.Cleanup(func() { sets = before })
	sets = map[string][]picked{"well": {{pkg: "./some", tests: []string{"TestRuns"}}}}
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte("#!/bin/sh\necho \"$*\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	for _, args := range [][]string{{"-race", "well"}, {"well"}} {
		var said strings.Builder
		_ = run(args, &said) // no test ran
		if asked := strings.Fields(said.String()); !slices.Contains(asked, "./some") || slices.Contains(asked, "-race") != slices.Contains(args, "-race") {
			t.Errorf("for %q it ran go with %q", args, asked)
		}
	}
}

// A test that gets another name shows here, in the pull request that does it, and not in the night, when the Macs run.
func TestTheNamedTestsAreThere(t *testing.T) {
	if want := "usage: named-tests [-race] " + strings.Join(slices.Sorted(maps.Keys(sets)), "|"); errUsage.Error() != want {
		t.Errorf("it says %q, want %q", errUsage, want)
	}
	there := map[string][]string{} // a package's tests, on both systems
	for _, name := range slices.Sorted(maps.Keys(sets)) {
		seen := map[string]bool{}
		for _, some := range sets[name] {
			if len(some.tests) == 0 {
				t.Errorf("%s: no test of %s", name, some.pkg)
			}
			if there[some.pkg] == nil {
				there[some.pkg] = testsOnBoth(t, some.pkg)
			}
			for _, test := range some.tests {
				if seen[some.pkg+" "+test] {
					t.Errorf("%s has %s twice", name, test)
				}
				seen[some.pkg+" "+test] = true
				if !slices.Contains(there[some.pkg], test) {
					t.Errorf("%s: %s has no %s, on a Mac or on Linux", name, some.pkg, test)
				}
			}
		}
	}
	// Two folders change places with a system call that is a Mac's own, so every test of it runs there
	for _, test := range there[config] {
		if strings.HasPrefix(test, "TestMoveFolders") && !slices.ContainsFunc(sets["mac-2"], func(some picked) bool {
			return some.pkg == config && slices.Contains(some.tests, test)
		}) {
			t.Errorf("a Mac doesn't run %s", test)
		}
	}
}

// testsOnBoth are the tests that a package has on a Mac and on Linux.
func testsOnBoth(t *testing.T, pkg string) (names []string) {
	t.Helper()
	root := filepath.Join("..", "..")
	count := map[string]int{}
	for _, system := range []string{"darwin", "linux"} {
		list := exec.Command("go", "list", "-f", `{{range .TestGoFiles}}{{$.Dir}}/{{.}}{{"\n"}}{{end}}{{range .XTestGoFiles}}{{$.Dir}}/{{.}}{{"\n"}}{{end}}`, pkg)
		list.Dir, list.Env = root, append(os.Environ(), "GOOS="+system, "GOARCH=arm64", "CGO_ENABLED=0")
		files, err := list.Output()
		if err != nil || len(files) == 0 {
			t.Fatalf("the test files of %s on %s: %q, %v", pkg, system, files, err)
		}
		for _, file := range strings.Fields(string(files)) {
			source, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range source.Decls {
				if f, ok := d.(*ast.FuncDecl); ok && f.Recv == nil && strings.HasPrefix(f.Name.Name, "Test") {
					count[f.Name.Name]++
				}
			}
		}
	}
	for name, systems := range count {
		if systems == 2 {
			names = append(names, name)
		}
	}
	return names
}
