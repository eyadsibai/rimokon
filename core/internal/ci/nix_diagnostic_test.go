package ci

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// nixJob is what each of the two machines does: one of the flake's checks.
func nixJob(t *testing.T) string {
	t.Helper()
	workflow, err := os.ReadFile("../../../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	return nativeJob(t, string(workflow), "nix-checks")
}

func TestNixFlakeCheckPreservesBuildLogs(t *testing.T) {
	step := proofStep(t, nixJob(t), "nix flake check")
	if !strings.Contains(step, "        shell: bash\n") {
		t.Error("Flake check must explicitly use the pipefail-enabled Bash shell")
	}
	if strings.Contains(step, "continue-on-error:") || strings.Contains(step, "        if:") {
		t.Error("Flake check must run and preserve a failing check's status")
	}
	for _, want := range []string{"          CHECK: ${{ matrix.shard }}\n", "          MACHINES: ${{ strategy.job-total }}\n"} {
		if !strings.Contains(step, want) {
			t.Errorf("Flake check is missing %q", want)
		}
	}
	_, script, found := strings.Cut(step, "        run: ")
	if !found {
		t.Fatal("Flake check has no script")
	}
	if block, ok := strings.CutPrefix(script, "|\n"); ok {
		var lines []string
		for _, line := range strings.Split(block, "\n") {
			if line != "" && !strings.HasPrefix(line, "          ") {
				t.Fatalf("unexpected Flake check script indentation: %q", line)
			}
			lines = append(lines, strings.TrimPrefix(line, "          "))
		}
		script = strings.Join(lines, "\n")
	}

	// Only the fake Nix executable and tee are visible to the step. Check the
	// exact arguments, the original process status and both output streams.
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	tee, err := exec.LookPath("tee")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.Symlink(tee, filepath.Join(bin, "tee")); err != nil {
		t.Fatal(err)
	}
	testFile(t, filepath.Join(bin, "nix"), "#!"+bash+"\n"+`printf '%s|' "$@" >> "$NIX_ARGS_LOG"
printf '\n' >> "$NIX_ARGS_LOG"
case "$1 $NIX_RESULT" in
  'flake broken')
    printf 'error: undefined variable\n' >&2
    exit 41 ;;
  flake*) exit 0 ;;
  'eval third') printf '3\n'; exit 0 ;;
  eval*) printf '2\n'; exit 0 ;;
esac
case "$NIX_RESULT" in
  failure)
    printf 'FAIL: causal assertion from the failed derivation\n' >&2
    for ((i=1; i<=60; i++)); do
      printf 'passing test %02d\n' "$i"
    done
    printf 'error: build failed\n' >&2
    exit 37 ;;
  cached) exit 0 ;;
  success)
    printf 'built package\n'
    printf 'checked all systems\n' >&2 ;;
  *) exit 98 ;;
esac
`, 0o755)

	var failingOutput strings.Builder
	failingOutput.WriteString("FAIL: causal assertion from the failed derivation\n")
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&failingOutput, "passing test %02d\n", i)
	}
	failingOutput.WriteString("error: build failed\n")
	// Everything in the flake is evaluated, and then this machine's own check is built. A check that no machine builds
	// would never be: so there are as many as machines.
	evaluates := "flake|check|--all-systems|--no-build|\neval|.#checks.x86_64-linux|--apply|checks: builtins.length (builtins.attrNames checks)|\n"
	builds := "build|.#checks.x86_64-linux.rimokon-core|--no-link|--max-jobs|1|--print-build-logs|\n"
	for _, tc := range []struct {
		result string
		code   int
		output string
		asked  string
	}{
		{"failure", 37, failingOutput.String(), evaluates + builds},
		{"cached", 0, "", evaluates + builds},
		{"success", 0, "built package\nchecked all systems\n", evaluates + builds},
		{"broken", 41, "error: undefined variable\n", strings.SplitAfter(evaluates, "\n")[0]},
		{"third", 1, "::error::the flake has 3 checks for Linux, and the 2 machines build one each\n", evaluates},
	} {
		t.Run(tc.result, func(t *testing.T) {
			runnerTemp := t.TempDir()
			argsLog := filepath.Join(runnerTemp, "nix-args")
			cmd := exec.Command(bash, "--noprofile", "--norc", "-e", "-o", "pipefail", "-c", script)
			cmd.Env = []string{"PATH=" + bin, "HOME=" + runnerTemp, "RUNNER_TEMP=" + runnerTemp,
				"NIX_ARGS_LOG=" + argsLog, "NIX_RESULT=" + tc.result, "CHECK=rimokon-core", "MACHINES=2"}
			output, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.code {
				t.Errorf("Flake check status = %v, want %d (output: %s)", err, tc.code, output)
			}
			if string(output) != tc.output {
				t.Errorf("Flake check output = %q, want %q", output, tc.output)
			}
			args, err := os.ReadFile(argsLog)
			if err != nil {
				t.Fatal(err)
			}
			if string(args) != tc.asked {
				t.Errorf("Nix was asked %q, want %q", args, tc.asked)
			}
			log, err := os.ReadFile(filepath.Join(runnerTemp, "nix-flake-check.log"))
			if err != nil {
				t.Fatal(err)
			}
			if string(log) != tc.output {
				t.Errorf("retained log = %q, want %q", log, tc.output)
			}
		})
	}
}

func TestNixFlakeCheckUploadsFailureLog(t *testing.T) {
	job := nixJob(t)
	// After the check and before the build, which it then says nothing about
	beforeBuild, _ := beforeAndStep(t, job, "nix build .#default")
	before, step := beforeAndStep(t, beforeBuild, "path: ${{ runner.temp }}/nix-flake-check.log")
	proofStep(t, before, "nix flake check")
	for _, want := range []string{
		"        if: failure()",
		"        uses: actions/upload-artifact@v4",
		"        with:",
		"          name: nix-flake-check-log-${{ matrix.shard }}-attempt-${{ github.run_attempt }}",
		"          path: ${{ runner.temp }}/nix-flake-check.log",
		"          if-no-files-found: ignore",
		"          retention-days: 7",
	} {
		if !strings.Contains("\n"+step+"\n", "\n"+want+"\n") {
			t.Errorf("failure log upload is missing %q", want)
		}
	}

}
