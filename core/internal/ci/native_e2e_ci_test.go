package ci

import (
	"os"
	"strings"
	"testing"
)

// Hosted CI needs the strict launcher and media tools so missing dependencies fail the job.
func TestHostedE2EGateUsesTheStrictLauncher(t *testing.T) {
	workflow, err := os.ReadFile("../../../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	job := nativeJob(t, string(workflow), "e2e")
	before, step := beforeAndStep(t, job, "tests/e2e/run")
	for _, want := range []string{`RIMOKON_CONTRACT_STRICT: "1"`, "run: tests/e2e/run -v"} {
		if !strings.Contains(step, want) {
			t.Errorf("the hosted E2E gate is missing %q", want)
		}
	}
	if strings.Contains(step, "if:") || strings.Contains(step, "continue-on-error:") {
		t.Error("the planned E2E suite must run and propagate errors")
	}
	if !strings.Contains(before, ".github/apt-install.sh --no-install-recommends ffmpeg yt-dlp") {
		t.Error("the E2E gate must provision its real media tools")
	}
}
