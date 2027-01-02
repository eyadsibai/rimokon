// contract-shards splits the native Go contracts across independent CI runners.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
)

const rootPackage = "github.com/eyadsibai/rimokon/core/internal/contract"
const shardCount = 3
const newPackageSeconds = 30

// Rounded-up package durations from the native run 53277040898 on 2027-01-02
// (three macOS contract jobs against the release-style binary). Refresh with
// new native measurements after test and simulator changes.
var seconds = map[string]int{
	".":              16,
	"adb":            1, // package is present on Darwin, with no test files
	"androidtv":      50,
	"appbuttons":     11,
	"apps":           104,
	"caster":         1298, // it took 1134; since then its tests take about 125 less (#742), and seventy-three new ones 288
	"castlauncher":   2,
	"cec":            1,
	"chromecast":     49,
	"completions":    121,
	"config":         7,
	"demo":           11,
	"desktop":        2,
	"discover":       1,
	"dlna":           63,
	"e2e":            1,
	"emulator":       1,
	"emulatorscript": 37,
	"eureka":         1,
	"frontend":       3,
	"infokey":        4,
	"lastact":        2,
	"latekeys":       104, // from run 53310953150, where it ran twice in 207 s
	"lg":             595,
	"library":        20,
	"linuxapp":       2,
	"logs":           2,
	"mcp":            8,
	"mpris":          1,
	"plugin":         1,
	"refusals":       2,
	"renamed":        12,
	"rimokon":        208,
	"roku":           19,
	"samsung":        574,
	"scenes":         16,
	"screen":         1,
	"screensetup":    1,
	"screentv":       1,
	"settings":       4,
	"setup":          46,
	"speakers":       161,
	"status":         71,
	"web":            54,
	"websend":        1,
}

// Additional job-specific steps measured in the same native run.
// Keep their names and runner indices aligned with ci.yml (the workflow test
// checks both, including any newly conditional step).
var extraSteps = map[string]struct{ index, seconds int }{
	"Source-built contract harness installs the program and aliases": {1, 7},
	"DASH-capable FFmpeg for the caster's Go tests":                  {2, 1}, // the job has it by then, for message
	"The caster's Go tests":                                          {2, 471},
	"macOS app's Shell against real commands":                        {1, 91},
	"rimokon runs":              {1, 1},
	"Install script round-trip": {1, 18},
	"The message's Go tests":    {2, 40},
}

func jobSeconds() [shardCount]int {
	var totals [shardCount]int
	for _, cost := range extraSteps {
		totals[cost.index] += cost.seconds
	}
	return totals
}

// shortName is a contract package's in seconds.
func shortName(pkg string) string {
	if pkg == rootPackage {
		return "."
	}
	return strings.TrimPrefix(pkg, rootPackage+"/")
}

func weight(pkg string) int {
	if elapsed, ok := seconds[shortName(pkg)]; ok {
		return elapsed
	}
	return newPackageSeconds
}

func shardIndex(raw string) (int, error) {
	value, job := strings.CutPrefix(raw, "job:")
	first, last, split := strings.Cut(value, "/")
	index, indexErr := strconv.Atoi(first)
	total, totalErr := strconv.Atoi(last)
	if !job || !split || indexErr != nil || totalErr != nil ||
		total != shardCount || index < 0 || index >= total {
		return 0, fmt.Errorf("expected job:J/%d, where J is the zero-based job index; got %q", shardCount, raw)
	}
	return index, nil
}

// plan places each package on exactly one shard. A new package gets a
// conservative weight until a native runner measures it.
func plan(packages []string) ([][]string, error) {
	if len(packages) < shardCount {
		return nil, fmt.Errorf("need at least %d Go contract packages, found %d", shardCount, len(packages))
	}
	seen := map[string]bool{}
	for _, pkg := range packages {
		if pkg != rootPackage && !strings.HasPrefix(pkg, rootPackage+"/") {
			return nil, fmt.Errorf("unexpected Go contract package %q", pkg)
		}
		if seen[pkg] {
			return nil, fmt.Errorf("duplicate Go contract package %q", pkg)
		}
		seen[pkg] = true
	}

	ordered := slices.Clone(packages)
	slices.SortFunc(ordered, func(a, b string) int {
		if diff := weight(b) - weight(a); diff != 0 {
			return diff
		}
		return strings.Compare(a, b)
	})
	result := make([][]string, shardCount)
	loads := jobSeconds()
	for i, pkg := range ordered {
		// Seed every job even for a tiny package set; an empty go test
		// invocation would test the planner instead of a contract package.
		lightest := i
		if i >= shardCount {
			lightest = slices.Index(loads[:], slices.Min(loads[:]))
		}
		result[lightest] = append(result[lightest], pkg)
		loads[lightest] += weight(pkg)
	}
	return result, nil
}

func run(args []string) error {
	if len(args) > 0 && args[0] == "linux" {
		return runLinux(args[1:])
	}
	if len(args) != 2 || args[0] != "list" && args[0] != "run" {
		return fmt.Errorf("usage: contract-shards list|run job:J/%d", shardCount)
	}
	index, err := shardIndex(args[1])
	if err != nil {
		return err
	}
	cmd := exec.Command("go", "list", "./internal/contract/...")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("discover Go contract packages: %w", err)
	}
	shards, err := plan(strings.Fields(string(out)))
	if err != nil {
		return err
	}
	packages := shards[index]
	if args[0] == "list" {
		fmt.Println(strings.Join(packages, "\n"))
		return nil
	}

	// A missing RIMOKON_BIN must not silently exercise another source build.
	artifact := os.Getenv("RIMOKON_BIN")
	if !filepath.IsAbs(artifact) || filepath.Base(artifact) != naming.New || os.Getenv("RIMOKON_CONTRACT_STRICT") != "1" {
		return fmt.Errorf("run needs RIMOKON_CONTRACT_STRICT=1 and RIMOKON_BIN set to the absolute path of the built rimokon")
	}
	cmd = exec.Command("go", append([]string{"test", "-count=1", "-p", "1", "-timeout", "30m", "-v"}, packages...)...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("Go contract shard %d/%d: %w", index+1, shardCount, err)
	}
	return nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
