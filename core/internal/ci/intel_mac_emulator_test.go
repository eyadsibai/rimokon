package ci

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The intel-mac job of the Android TV emulator's workflow tries scripts/android-tv-emulator on a Mac with an Intel
// processor (#83). These tests run the job's steps as the workflow has them, with stand-ins for the programs.

const (
	// Each stand-in writes down how it was called, and fails if the test says so.
	macStandIn = `#!/usr/bin/env bash
call="${0##*/} $*" code=""
if [[ $call == "rimokon "* && ! ( -s $XDG_CONFIG_HOME/rimokon/config.toml && $XDG_STATE_HOME == "$RUNNER_TEMP"/* ) ]]; then
  echo "without settings of its own:" >>"$CALLS"
fi
[[ $call != "rimokon tv pair" ]] || { read -r code || true; code=" < $code"; }
echo "$call$code" >>"$CALLS"
[[ $call != "$BROKEN" ]] || exit 7
case "$call" in
  "android-tv-emulator config") echo "[tv.emulator]" ;;
  "android-tv-emulator pair-code 60") echo AB12CD ;;
  pgrep*) [[ -z $LEFT ]] || { echo "$LEFT"; exit 0; }; exit 1 ;;
esac
`
	macStart = "android-tv-emulator start --headless\n"
	macRest  = `android-tv-emulator status
android-tv-emulator config
android-tv-emulator pair-code 60
rimokon tv pair < AB12CD
rimokon status
rimokon key home
rimokon vol 10
rimokon off
rimokon status
rimokon on
rimokon status
android-tv-emulator stop
pgrep -fl qemu-system|emulator/(emulator|netsimd)
`
)

func TestIntelMacJobTriesEveryStep(t *testing.T) {
	script := macStep(t, "start --headless")
	for _, tc := range []struct {
		name, broken, left string
		code               int
		calls, says        string
	}{
		{"all well", "", "", 0, macStart + macRest, ""},
		// After one that fails the others are still tried, and the job fails
		{"a command fails", "rimokon vol 10", "", 1, macStart + macRest, "\n::error::rimokon vol 10 failed (exit 7)\n"},
		{"the pairing fails", "rimokon tv pair", "", 1, macStart + macRest, "\n::error::pair failed (exit 7)\n"},
		{"stop fails", "android-tv-emulator stop", "", 1, macStart + macRest, "\n::error::scripts/android-tv-emulator stop failed (exit 7)\n"},
		{"stop leaves the emulator", "", "41 qemu-system-i386", 1, macStart + macRest, "\n41 qemu-system-i386\n::error::nothing_left failed (exit 1)\n"},
		{"no TV to try them on", "android-tv-emulator start --headless", "", 7, macStart, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for _, program := range []string{"scripts/android-tv-emulator", "bin/rimokon", "bin/pgrep"} {
				writeProgram(t, filepath.Join(root, program), macStandIn)
			}
			log := filepath.Join(root, "calls")
			code, out, errs := ciWorkflowRunScript(t, root, script, []string{"PATH=" + filepath.Join(root, "bin") + ":" + os.Getenv("PATH"),
				"RUNNER_TEMP=" + root, "CALLS=" + log, "BROKEN=" + tc.broken, "LEFT=" + tc.left})
			calls, err := os.ReadFile(log)
			if err != nil {
				t.Fatalf("nothing was called: %v\n%s%s", err, out, errs)
			}
			if code != tc.code || string(calls) != tc.calls {
				t.Errorf("exit %d after these calls:\n%swant exit %d after:\n%s%s%s", code, calls, tc.code, tc.calls, out, errs)
			}
			if !strings.Contains(out, tc.says) || strings.Contains(out, "::error::") != (tc.says != "") {
				t.Errorf("the log says:\n%s\nwant in it: %q", out, tc.says)
			}
		})
	}
}

// Without hardware virtualization a TV would take hours to start: the job ends before it downloads anything.
func TestIntelMacJobChecksTheMacFirst(t *testing.T) {
	script := macStep(t, "kern.hv_support")
	for _, tc := range []struct {
		name, machine, virtual string
		code                   int
	}{
		{"an Intel Mac", "x86_64", "1", 0},
		{"one without virtualization", "x86_64", "0", 1},
		{"one with Apple Silicon", "arm64", "1", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin := t.TempDir()
			for program, text := range map[string]string{"sw_vers": "", "df": "", "uname": "echo " + tc.machine,
				"sysctl": `case "$*" in *kern.hv_support) echo ` + tc.virtual + ` ;; esac`} {
				writeProgram(t, filepath.Join(bin, program), "#!/bin/sh\n"+text+"\n")
			}
			code, out, errs := ciWorkflowRunScript(t, bin, script, []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + bin})
			if code != tc.code || strings.Contains(out, "::error::") != (tc.code != 0) {
				t.Errorf("exit %d, want %d:\n%s%s", code, tc.code, out, errs)
			}
		})
	}
}

// It takes one of GitHub's few Macs for up to an hour and a half: it starts only when somebody asks for it, and then
// without the job on Linux.
func TestIntelMacJobStartsOnlyByHand(t *testing.T) {
	w := ciWorkflowRead(t, ".github/workflows/android-tv-emulator.yml")
	ciWorkflowContains(t, "intel-mac", w.jobs["intel-mac"], "    if: ${{ github.event_name == 'workflow_dispatch' && inputs.computer == 'intel-mac' }}\n", "    runs-on: macos-15-intel\n")
	ciWorkflowContains(t, "emulator", w.jobs["emulator"], " && inputs.computer != 'intel-mac' }}\n", "    runs-on: ubuntu-latest\n")
	if !regexp.MustCompile(`(?m)^      computer:\n(        .*\n)*        options: \[linux, intel-mac\]\n        default: linux\n`).MatchString(w.head) {
		t.Error("the workflow doesn't ask for the computer, or takes another than Linux by itself")
	}
}

// macStep is the script of the job's one step with this command in it, as GitHub runs it.
func macStep(t *testing.T, command string) string {
	t.Helper()
	step := proofStep(t, ciWorkflowRead(t, ".github/workflows/android-tv-emulator.yml").jobs["intel-mac"], command)
	if !strings.Contains(step, "        shell: bash\n") {
		t.Error("without `shell: bash` GitHub doesn't notice a failure before a pipe")
	}
	return "set -o pipefail\n" + ciWorkflowScript(t, step)
}

func writeProgram(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o700); err != nil {
		t.Fatal(err)
	}
}
