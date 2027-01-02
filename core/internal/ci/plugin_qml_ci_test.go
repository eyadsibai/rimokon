package ci

import (
	"regexp"
	"strings"
	"testing"
)

// The plugin tests that need Omarchy's shell skip everywhere else, so the checks job must run
// them, and all of them: for a while it named two, and no job ran the newer ones. With
// RIMOKON_PLUGIN_QML=1 they fail rather than skip when a tool is missing. The inputs are
// fixed: the image by digest, an Arch archive snapshot, Omarchy by commit.
func TestPluginQMLRunsOnCI(t *testing.T) {
	w := ciWorkflowRead(t, ".github/workflows/ci.yml")
	step := proofStep(t, w.jobs["checks"], "./internal/contract/plugin")
	ciWorkflowContains(t, "the plugin QML step", step,
		"-e RIMOKON_PLUGIN_QML=1", "-e OMARCHY_PATH=/omarchy",
		"fetch -q --depth 1 https://github.com/omacom/omarchy 9cf54d3968224fa84cb3e8e8c326b62a0f6f4a6c", "archlinux@sha256:",
		"https://archive.archlinux.org/repos/2026/12/13/",
		"-e RIMOKON_CONTRACT_STRICT=1", "git go jq nodejs quickshell qt6-declarative ttf-dejavu",
		"go -C core test -count=1 -v ./internal/contract/plugin'\n")
	ciWorkflowExcludes(t, "the plugin QML step", step, "archlinux:")
	if regexp.MustCompile(`(?m)^\s+if:`).MatchString(step) || strings.Contains(step, "continue-on-error") {
		t.Error("the plugin QML step must run every time the checks job does")
	}
}
