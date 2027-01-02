package ci

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
)

func TestLinuxAppWorkflowRunsNativeTests(t *testing.T) {
	data, err := os.ReadFile("../../../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	job := nativeJob(t, string(data), "linux-app")
	for _, want := range []string{
		`needs: plan`,
		`if: ${{ !cancelled() && needs.plan.outputs.code != 'false' }}`,
		`container: archlinux:latest`,
		`pacman -Syu --noconfirm --needed quickshell qt6-declarative qt6-websockets go nodejs jq git ttf-dejavu`,
		`CGO_ENABLED=0 go build -trimpath -o ../.local/bin/rimokon ./cmd/rimokon`,
		`RIMOKON_BIN: ${{ github.workspace }}/.local/bin/rimokon`,
		`RIMOKON_CONTRACT_STRICT: "1"`,
		`RIMOKON_LINUX_APP_QS_REQUIRED: "1"`,
		`go test -count=1 -v ./internal/contract/linuxapp ./internal/contract/plugin`,
		"RIMOKON_LINUX_APP_ON: qt\n        run: go test -count=1 -v -run '^(TestTheHostsTypesDoTheSame|",
	} {
		if !strings.Contains(job, want) {
			t.Errorf("Linux app job is missing %q", want)
		}
	}
	if strings.Contains(job, "python -B -m unittest") || strings.Contains(job, "continue-on-error:") {
		t.Error("Linux app job must report the native suite result")
	}
	checks := nativeJob(t, string(data), "checks")
	for _, want := range []string{`$(find apps/linux -name '*.qml')`, `apps/linux/i18n/*.json`} {
		if !strings.Contains(checks, want) {
			t.Errorf("QML syntax check does not include %q", want)
		}
	}
}

// The windows are tested without Quickshell where there's none, with the packages that the program tells people to
// install there, and no other: a module that the hint forgets fails these tests (#162).
func TestTheWindowsAreTestedOnUbuntusOwnQt(t *testing.T) {
	_, step := beforeAndStep(t, nativeJob(t, ciPlanRead(t, ".github/workflows/ci.yml"), "contract-go"), "RIMOKON_LINUX_APP_ON=qt")
	ciWorkflowContains(t, "the app's tests on plain Qt", step, "if: matrix.shard == 'other'", "RIMOKON_CONTRACT_STRICT=1",
		"go -C core test -count=1 -v -timeout 14m ./internal/contract/linuxapp\n",
		".github/apt-install.sh --no-install-recommends qml6-module-qttest\n")
	_, packages, _ := strings.Cut(step, ".github/apt-install.sh --no-install-recommends ")
	packages, _, _ = strings.Cut(packages, "#")
	got := strings.Fields(strings.ReplaceAll(packages, "\\\n", " "))
	_, hint, _ := strings.Cut(installhint.Qt.Debian, "apt install ")
	if want := strings.Fields(hint); len(want) == 0 || !slices.Equal(got, want) {
		t.Errorf("CI installs %q, and the program says %q", got, want)
	}
}

// The panel's tests need Omarchy's own shell beside Quickshell, and skip themselves where there's none. So the job gets the
// release that the checks job has, its tests find it, and without it they fail.
func TestLinuxAppWorkflowTestsThePanelInOmarchysShell(t *testing.T) {
	workflow := ciPlanRead(t, ".github/workflows/ci.yml")
	job, release := nativeJob(t, workflow, "linux-app"), regexp.MustCompile(`https://github\.com/omacom/omarchy [0-9a-f]{40}\b`)
	temp, tools := t.TempDir(), packagingTools(t, "bash", "mkdir")
	did := filepath.Join(temp, "did")
	testFile(t, did, "", 0o600)
	testFile(t, filepath.Join(tools, "git"), "#!"+filepath.Join(tools, "bash")+`
[ "$1" = -C ] && { cd "$2"; shift 2; }
case $1 in
  init) mkdir -p "${@: -1}" ;;
  fetch) echo "$*" >> "$DID" ;;
  checkout) mkdir shell; : > shell/shell.qml ;;
esac
`, 0o700)
	testFile(t, filepath.Join(tools, "go"), "#!"+filepath.Join(tools, "bash")+`
[ -f "$OMARCHY_PATH/shell/shell.qml" ] && echo "in Omarchy: $*" >> "$DID"
`, 0o700)
	tests := proofStep(t, job, "./internal/contract/plugin")
	_, command, _ := strings.Cut(tests, "        run: ")
	command, _, _ = strings.Cut(command, "\n")
	r := runPackaging(t, temp, tools, []string{"RUNNER_TEMP=" + temp, "DID=" + did}, false, "-euc", mirrorScript(t, job, "omacom/omarchy")+command)
	got := packagingRead(t, did)
	if r.code != 0 || !strings.Contains(got, "\nin Omarchy: test ") || !strings.Contains(got, " ./internal/contract/plugin") {
		t.Errorf("the tests don't find Omarchy's shell: %+v\n%s", r, got)
	}
	if theirs := release.FindString(nativeJob(t, workflow, "checks")); theirs == "" || !strings.Contains(got, theirs+"\n") {
		t.Errorf("it fetched %q, and the checks job has %q", got, theirs)
	}
	ciWorkflowContains(t, "the panel's tests", tests, `RIMOKON_PLUGIN_QML: "1"`)
}

// The hosted Arch container builds the trusted checkout under a different
// owner than the checkout action used. Reproduce Git's ownership refusal in a
// scratch repo without requiring another user or changing the host's config.
func TestLinuxAppWorkflowBuildsTrustedCheckout(t *testing.T) {
	job := nativeJob(t, ciPlanRead(t, ".github/workflows/ci.yml"), "linux-app")
	step := proofStep(t, job, "go build")
	var script string
	if strings.Contains(step, "        run: |\n") {
		script = ciWorkflowScript(t, step)
	} else {
		_, run, found := strings.Cut(step, "        run: ")
		if !found {
			t.Fatal("missing build command")
		}
		script, _, _ = strings.Cut(run, "\n")
	}

	root := t.TempDir()
	home := t.TempDir()
	module := filepath.Join(root, "core")
	ciWorkflowWrite(t, root, "core/go.mod", "module example.invalid/rimokon-fixture\n\ngo 1.24.0\n")
	ciWorkflowWrite(t, root, "core/cmd/rimokon/main.go", "package main\nfunc main() {}\n")
	packagingMkdir(t, filepath.Join(root, ".local", "bin"))
	ciWorkflowGit(t, home, root, "init", "-q")
	ciWorkflowGit(t, home, root, "add", "core")
	ciWorkflowGit(t, home, root, "commit", "-q", "-m", "fixture")
	git := exec.Command("git", "-C", root, "rev-parse", "HEAD")
	git.Env = ciPlanEnv(home)
	revision, err := git.Output()
	if err != nil {
		t.Fatal(err)
	}
	cache, err := exec.Command("go", "env", "GOCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	tools := packagingTools(t, "bash", "git", "go")
	config := filepath.Join(home, "fixture-gitconfig")
	env := []string{"GITHUB_WORKSPACE=" + root, "GIT_CONFIG_GLOBAL=" + config, "TMPDIR=" + home,
		"HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, "config"),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_TEST_ASSUME_DIFFERENT_OWNER=1", "GIT_ALLOW_PROTOCOL=file",
		"GOENV=off", "GOTOOLCHAIN=local", "GOCACHE=" + strings.TrimSpace(string(cache)), "GOPROXY=off", "GOSUMDB=off"}
	// Disable local counters before any Go invocation in this scratch home.
	// A telemetry sidecar outliving its build can race TempDir cleanup.
	off := runPackaging(t, module, tools, env, false, "-e", "-c", "go telemetry off")
	if off.code != 0 {
		t.Fatalf("disable fixture telemetry: %+v", off)
	}
	mode := runPackaging(t, module, tools, env, false, "-e", "-c", "go env GOTELEMETRY")
	if mode.code != 0 || mode.out != "off\n" {
		t.Fatalf("fixture Go telemetry must be off before starting compiler children: %+v", mode)
	}
	// Verify the same Git ownership failure is actually active before the
	// workflow runs. Otherwise a fixture on an ordinary owned checkout would
	// pass even if the workflow omitted its trust step entirely.
	denied := runPackaging(t, module, tools, env, false, "-e", "-c", "git status --porcelain")
	if denied.code != 128 || !strings.Contains(denied.err, "dubious ownership") {
		t.Fatalf("ownership guard not reproduced: %+v", denied)
	}
	built := runPackaging(t, module, tools, env, false, "-e", "-c", script)
	if built.code != 0 {
		t.Fatalf("Arch Linux app build with a differently owned checkout: %+v", built)
	}
	trust := runPackaging(t, module, tools, env, false, "-e", "-c", "git config --global --get-all safe.directory")
	if trust.code != 0 || trust.out != root+"\n" {
		t.Errorf("workflow must trust only its exact checkout: %+v", trust)
	}
	info := runPackaging(t, module, tools, env, false, "-e", "-c", "go version -m ../.local/bin/rimokon")
	if info.code != 0 || !strings.Contains(info.out, "vcs.revision="+strings.TrimSpace(string(revision))) || !strings.Contains(info.out, "CGO_ENABLED=0") {
		t.Errorf("release-style fixture lost its actual revision or static build setting: %+v", info)
	}
}

func TestLinuxAppChangesTriggerPackagingWhenNeeded(t *testing.T) {
	for _, tc := range []struct{ change, path, want string }{
		{":000000 100644 0000000 1111111 A", "apps/linux/Extra.qml", "true"},
		{":100644 000000 1111111 0000000 D", "apps/linux/Extra.qml", "true"},
		{":100644 100755 1111111 2222222 M", "apps/linux/Extra.qml", "true"},
		{":100644 100644 1111111 2222222 M", "apps/linux/RemoteWindow.qml", "false"},
	} {
		cmd := exec.Command("bash", "../../../.github/ci-plan.sh", "pull_request", "main", "false")
		cmd.Stdin = strings.NewReader(tc.change + "\t" + tc.path + "\n")
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "pkg="+tc.want+"\n") {
			t.Errorf("%s %s: want pkg=%s, got %s (%v)", tc.change, tc.path, tc.want, out, err)
		}
	}
}

func TestLinuxAppNixWrapperIsChecked(t *testing.T) {
	data, err := os.ReadFile("../../../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	job := nativeJob(t, string(data), "nix-checks")
	for _, check := range []string{
		`test -f ./result/share/rimokon/apps/linux/shell.qml`,
		`PATH="$home/tools" ./result/bin/rimokon remote --window --check`,
	} {
		if !strings.Contains(job, check) {
			t.Errorf("Nix app smoke missing %q", check)
		}
	}
	flake, err := os.ReadFile("../../../flake.nix")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(flake), `--set-default RIMOKON_APP_DIR "$out/share/rimokon/apps/linux"`) {
		t.Error("Nix wrapper does not locate the app beside its separate rimokon-core output")
	}
}
