package ci

import (
	"strings"
	"testing"
)

// Two of macos-unit's three jobs run the tests whose names named-tests has (the third builds the Nix package). That
// each of them ran is the program's to see. Here it's that the jobs start it, and that its failure is theirs.
func TestAMacRunsTheNamedTests(t *testing.T) {
	workflow := packagingRead(t, "../../../.github/workflows/ci.yml")
	job := nativeJob(t, workflow, "macos-unit")
	if !strings.Contains(job, "        shard: [1, 2, 3]\n") || strings.Contains(job, "continue-on-error:") {
		t.Error("macos-unit has three jobs, and fails with any step of theirs")
	}
	const want = `        if: strategy.job-index != 2
        working-directory: core
        env:
          RIMOKON_NO_DISCOVERY: "1"
          RIMOKON_CONTRACT_STRICT: "1"
        run: go run ./cmd/named-tests -race mac-${{ matrix.shard }}`
	if got := proofStep(t, job, "cmd/named-tests"); strings.TrimSpace(got) != strings.TrimSpace(want) {
		t.Errorf("the step is\n%s\nwant\n%s", got, want)
	}
}
