package ci

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

// A change to the documentation alone runs only CI's checks job. So the tests that read the documents have to be
// there: what they refuse would otherwise be found on main, after the change.

// documentation are the files that .github/ci-plan.sh calls so, and docs/install.md, which it doesn't.
var documentation = regexp.MustCompile(`^(?:docs/.+|[^/]+)\.md$`)

var readers sync.Map // the tests that have read a document: one look at the workflow is enough for each

// readsDocument stops a test that reads a document and isn't among them.
func readsDocument(t *testing.T, file string) {
	t.Helper()
	root := packagingRoot(t)
	name, err := filepath.Rel(root, file)
	if err != nil || !documentation.MatchString(name) || name == "docs/install.md" {
		return
	}
	test, _, _ := strings.Cut(t.Name(), "/")
	if _, seen := readers.LoadOrStore(test, true); seen {
		return
	}
	workflow, err := os.ReadFile(filepath.Join(root, ".github/workflows/ci.yml"))
	if os.IsNotExist(err) {
		return // a package's source without .github
	}
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`[(|']` + test + `[|)']`).MatchString(nativeJob(t, string(workflow), "checks")) {
		t.Fatalf("%s reads %s, and a change to the documents alone doesn't run it: add it to the step of ci.yml's job checks that reads them", test, name)
	}
}

// The other packages with tests of the documents have them in the same step. And each name there is a test's: go test says
// nothing of one that isn't.
func TestTheChecksReadTheDocuments(t *testing.T) {
	step := proofStep(t, ciWorkflowRead(t, ".github/workflows/ci.yml").jobs["checks"], "TestLinksLeadSomewhere")
	proofLines(t, step, "go -C core test -count=1 ./internal/tvpages")
	ciWorkflowExcludes(t, "the documents' step", step, "        if:", "continue-on-error:", "|| true")
	var ours, examples []string
	for file, tests := range map[string]*[]string{"*_test.go": &ours, "../cli/examples_test.go": &examples} {
		files, err := filepath.Glob(file)
		if err != nil || len(files) == 0 {
			t.Fatalf("no %s: %v", file, err)
		}
		for _, f := range files {
			for _, m := range regexp.MustCompile(`(?m)^func (Test\w+)\(`).FindAllStringSubmatch(packagingRead(t, f), -1) {
				*tests = append(*tests, m[1])
			}
		}
	}
	named := regexp.MustCompile(`\bTest\w+`).FindAllString(step, -1)
	for _, name := range examples {
		if !slices.Contains(named, name) {
			t.Errorf("%s of internal/cli reads the documents, and the step doesn't run it", name)
		}
	}
	for _, name := range named {
		if !slices.Contains(ours, name) && !slices.Contains(examples, name) {
			t.Errorf("the step runs %s, and there is no such test", name)
		}
	}
}
