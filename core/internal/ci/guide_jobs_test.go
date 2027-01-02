package ci

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The contributors' guide says which of CI's jobs runs a script. Whoever looks there for why it failed has to find it.
func TestTheGuideNamesTheJobOfAScript(t *testing.T) {
	_, workflow, _ := strings.Cut(packagingRead(t, "../../../.github/workflows/ci.yml"), "\njobs:")
	code := regexp.MustCompile("`([^`]+)`")
	found := 0
	for line := range strings.Lines(packagingRead(t, "../../../CONTRIBUTING.md")) {
		var scripts, jobs []string
		for _, named := range code.FindAllStringSubmatch(line, -1) {
			if name := named[1]; strings.HasSuffix(name, ".sh") {
				scripts = append(scripts, name)
			} else if strings.Contains(workflow, "\n  "+name+":\n") {
				jobs = append(jobs, name)
			}
		}
		if len(jobs) == 0 {
			continue
		}
		for _, script := range scripts {
			found++
			runs := func(step string) bool { return stepHas(step, script) }
			if !slices.ContainsFunc(jobs, func(job string) bool {
				return slices.ContainsFunc(strings.Split(nativeJob(t, workflow, job), "\n      - "), runs)
			}) {
				t.Errorf("the guide names %s beside %q, and none of these runs it", script, jobs)
			}
		}
	}
	if found == 0 {
		t.Error("the guide names no script beside a job")
	}
}
