package ci

import (
	"os"
	"strings"
	"testing"
)

// The wrapper check phase's CGO_ENABLED=0 applies to its test builds, not
// the rimokon-core artifact it is testing. Linux release artifacts use the Go
// resolver path, which the strict local-name contracts explicitly exercise.
func TestNixCoreBuildsWithoutCGO(t *testing.T) {
	flake, err := os.ReadFile("../../../flake.nix")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, found := strings.Cut(string(flake), "\n      rimokonCore = ")
	core, _, end := strings.Cut(rest, "\n      package = ")
	if !found || !end || !(strings.Contains(core, "buildGoModule {") || strings.Contains(core, "buildGoModule ({")) {
		t.Fatal("Nix's rimokonCore buildGoModule derivation is missing")
	}
	for _, line := range strings.Split(core, "\n") {
		if strings.TrimSpace(line) == `env.CGO_ENABLED = "0";` {
			return
		}
	}
	t.Fatal("Nix must build rimokon-core with CGO_ENABLED=0, as the release artifacts are built")
}

// go test ends a package after 10 minutes by itself. The caster's contracts took twice that on a
// hosted runner, and a part of them can come near it, so without a limit of its own the build fails
// though every test passes.
func TestNixCoreGivesTheCasterTime(t *testing.T) {
	flake := ciPlanRead(t, "flake.nix")
	_, rest, found := strings.Cut(flake, "\n      rimokonCore = ")
	core, _, end := strings.Cut(rest, "\n      package = ")
	if !found || !end || !strings.Contains(core, "\n          checkFlags = [ \"-timeout=30m\" ];\n") {
		t.Error("rimokon-core's tests need checkFlags with a -timeout of 30m")
	}
}
