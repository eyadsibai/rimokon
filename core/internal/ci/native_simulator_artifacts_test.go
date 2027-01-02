package ci

import (
	"errors"
	"go/build"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// simulatorFolder is how the variable ends that told the Python tests where a job had put the simulated TVs. It was
// RIMOKON_SIM_DIR. With another beginning it would be the same thing.
const simulatorFolder = "_SIM_DIR"

func TestNativeCIHasNoRetiredSimulatorStaging(t *testing.T) {
	workflow, err := os.ReadFile("../../../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"stage-test-simulators.sh", simulatorFolder} {
		if strings.Contains(string(workflow), name) {
			t.Errorf("retired Python fixture staging still appears in CI: %s", name)
		}
	}

}

// Nix's build makes every program in core/cmd, and people get rimokon alone.
func TestNativeTestExecutablesAreNotShippedByNix(t *testing.T) {
	removed := regexp.MustCompile(`(?m)^ +rm (\$out/bin/.*)$`).FindAllStringSubmatch(ciPlanRead(t, "flake.nix"), -1)
	if len(removed) != 1 {
		t.Fatalf("flake.nix takes programs out in %d places, want one", len(removed))
	}
	dirs, err := filepath.Glob("../../cmd/*")
	if err != nil || len(dirs) < 2 {
		t.Fatalf("the programs in core/cmd: %q, %v", dirs, err)
	}
	for _, dir := range dirs {
		name := filepath.Base(dir)
		var none *build.NoGoError // it has a build tag, and Nix's build passes it by
		if _, err := build.ImportDir(dir, 0); errors.As(err, &none) || name == "rimokon" {
			continue
		} else if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(strings.Fields(removed[0][1]), func(pattern string) bool {
			out, _ := path.Match(pattern, "$out/bin/"+name)
			return out
		}) {
			t.Errorf("the Nix package would bring %s along", name)
		}
	}
	ciWorkflowExcludes(t, "Nix checks", ciNixCheckPhase(t), "stage-test-simulators.sh", simulatorFolder)
}

// The wrapper is built with stdenvNoCC. Native checks must use the same
// offline, compiler-free toolchain and scratch cache as its full contracts.
func TestNixWrapperNativeChecksRunWithoutACompiler(t *testing.T) {
	phase := ciNixCheckPhase(t)
	before, _, found := strings.Cut(phase, "${ownNetwork} ${go}/bin/go -C core test")
	if !found {
		t.Fatal("Nix's native wrapper unit checks are missing")
	}
	exported := map[string]bool{}
	for _, line := range strings.Split(before, "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "export "); ok {
			for _, value := range strings.Fields(rest) {
				exported[value] = true
			}
		}
	}
	for _, want := range []string{"CGO_ENABLED=0", "GOPROXY=off", "GOTOOLCHAIN=local",
		"RIMOKON_NO_DISCOVERY=1", "RIMOKON_CONTRACT_STRICT=1", "RIMOKON_BIN=${rimokon-core}/bin/rimokon", `GOCACHE="$TMPDIR/rimokon-go-cache"`} {
		if !exported[want] {
			t.Errorf("Nix must export %s before its native checks", want)
		}
	}
}
