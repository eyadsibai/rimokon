package ci

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestAURCurrentCheckToolsAreProvisioned(t *testing.T) {
	workflow := ciWorkflowRead(t, ".github/workflows/aur.yml")
	job := workflow.jobs["aur"]
	const install = "run: pacman -Syu --noconfirm --needed "
	_, command, _ := strings.Cut(proofStep(t, job, install), install)
	tools := strings.Fields(command)
	// The strict Arch tests need them all: the source package only checks fast units itself.
	declared := []string{"go", "ffmpeg", "jq", "iproute2", "openssl", "dbus", "git", "nodejs", "fish", "zsh", "procps-ng"}
	for _, tool := range declared {
		if !slices.Contains(tools, tool) {
			t.Errorf("the Arch tests require %s but CI does not provision it", tool)
		}
	}
	for _, tool := range []string{"python", "python3", "uv", "yt-dlp"} {
		if slices.Contains(tools, tool) {
			t.Errorf("current AUR CI installs unnecessary %s", tool)
		}
	}
}

// Test only the selected-tag metadata step. The package manager, su and uname
// are stand-ins in a private PATH. No real recipe or installer is executed.
func TestReleaseProvisionsSelectedPackageDependencies(t *testing.T) {
	job := ciWorkflowRead(t, ".github/workflows/release.yml").jobs["aur"]
	const provision = `pacman -S --needed --noconfirm -- "${deps[@]}"`
	// The dependencies are read once, after the selected tag's recipes are there and before the build
	proofStep(t, job, provision)
	beforeBuild, _ := beforeAndStep(t, job, "makepkg --nodeps")
	before, step := beforeAndStep(t, beforeBuild, provision)
	tools, prepared := beforeAndStep(t, before, "packaging/aur/$p/PKGBUILD > /home/builder/$p/PKGBUILD")
	ciWorkflowExcludes(t, "release build tools", tools, " python ", " python3 ", " uv ")
	ciWorkflowContains(t, "release preparation", prepared, "TAG=$latest", "packaging/aur/$p/PKGBUILD > /home/builder/$p/PKGBUILD", "chown -R builder: /home/builder")
	if !strings.HasPrefix(step, "        shell: bash\n        run: |\n") {
		t.Fatal("dependency step must run in Bash without conditional or suppressed failure")
	}
	script := ciWorkflowScript(t, step)

	info := func(name, fields string) string {
		return "pkgbase = " + name + "\n" + fields + "\npkgname = " + name + "\n"
	}
	native := "\tdepends = ffmpeg\n\tmakedepends = go\n\tcheckdepends = jq\n\tcheckdepends_x86_64 = nodejs\n\tcheckdepends_aarch64 = ignored\n\toptdepends = yt-dlp: optional"
	cases := []struct {
		name, source, binary, arch string
		want                       string
		suStatus, install, verify  int
		code                       int
		diagnostic                 string
	}{
		{name: "current", source: info("rimokon", native), binary: info("rimokon-bin", "\tdepends = ffmpeg"), want: "ffmpeg go jq nodejs"},
		{name: "current_arm", source: info("rimokon", native), binary: info("rimokon-bin", "\tdepends = ffmpeg"), arch: "aarch64", want: "ffmpeg go jq ignored"},
		{name: "missing_source_metadata", source: "", binary: info("rimokon-bin", "\tdepends = ffmpeg"), code: 1, diagnostic: "expected one rimokon pkgname"},
		{name: "wrong_binary_name", source: info("rimokon", native), binary: info("another-package", "\tdepends = ffmpeg"), code: 1, diagnostic: "unexpected package name"},
		{name: "duplicate_package_name", source: info("rimokon", native) + "pkgname = rimokon\n", binary: info("rimokon-bin", ""), code: 1, diagnostic: "expected one rimokon pkgname"},
		{name: "no_deps", source: info("rimokon", ""), binary: info("rimokon-bin", ""), code: 1, diagnostic: "no mandatory package dependencies"},
		{name: "version_constraint", source: info("rimokon", "\tcheckdepends = go>=1.24"), binary: info("rimokon-bin", ""), code: 1, diagnostic: "unsupported dependency declaration"},
		{name: "option", source: info("rimokon", "\tcheckdepends = --config"), binary: info("rimokon-bin", ""), code: 1, diagnostic: "unsupported dependency declaration"},
		{name: "path", source: info("rimokon", "\tcheckdepends = /tmp/pkg"), binary: info("rimokon-bin", ""), code: 1, diagnostic: "unsupported dependency declaration"},
		{name: "shell", source: info("rimokon", "\tcheckdepends = $(echo unsafe)"), binary: info("rimokon-bin", ""), code: 1, diagnostic: "unsupported dependency declaration"},
		{name: "wrong_arch", source: info("rimokon", native), binary: info("rimokon-bin", ""), arch: "riscv64", code: 1, diagnostic: "unsupported AUR build architecture"},
		{name: "makepkg_fails", source: info("rimokon", native), binary: info("rimokon-bin", ""), suStatus: 41, code: 1, diagnostic: "could not read rimokon-bin package metadata"},
		{name: "install_fails", source: info("rimokon", native), binary: info("rimokon-bin", "\tdepends = ffmpeg"), want: "ffmpeg go jq nodejs", install: 37, code: 37},
		{name: "verify_fails", source: info("rimokon", native), binary: info("rimokon-bin", "\tdepends = ffmpeg"), want: "ffmpeg go jq nodejs", verify: 38, code: 38},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tools := packagingTools(t, "bash", "cat")
			root := t.TempDir()
			source, binary, receipt := filepath.Join(root, "source.info"), filepath.Join(root, "bin.info"), filepath.Join(root, "calls")
			testFile(t, source, tc.source, 0o600)
			testFile(t, binary, tc.binary, 0o600)
			testFile(t, receipt, "", 0o600)
			shell := "#!" + filepath.Join(tools, "bash") + "\nset -euo pipefail\n"
			testFile(t, filepath.Join(tools, "uname"), shell+`[[ "$*" == -m ]] || exit 91
printf '%s\n' "$ARCH"
`, 0o700)
			testFile(t, filepath.Join(tools, "su"), shell+`[[ "$#" == 3 && "$1" == builder && "$2" == -c ]] || exit 92
case "$3" in
  'cd /home/builder/rimokon && makepkg --printsrcinfo')
    printf '%s\n' 'read:rimokon' >>"$RECEIPT"
    cat "$SOURCE_INFO" ;;
  'cd /home/builder/rimokon-bin && makepkg --printsrcinfo')
    printf '%s\n' 'read:rimokon-bin' >>"$RECEIPT"
    (( SU_STATUS == 0 )) || exit "$SU_STATUS"
    cat "$BIN_INFO" ;;
  *) exit 93 ;;
esac
`, 0o700)
			testFile(t, filepath.Join(tools, "pacman"), shell+`printf 'pacman:%s\n' "$*" >>"$RECEIPT"
case "$1" in
  -S) exit "$INSTALL_STATUS" ;;
  -T) exit "$VERIFY_STATUS" ;;
  *) exit 94 ;;
esac
`, 0o700)
			architecture := tc.arch
			if architecture == "" {
				architecture = "x86_64"
			}
			env := []string{"ARCH=" + architecture, "SOURCE_INFO=" + source, "BIN_INFO=" + binary, "RECEIPT=" + receipt,
				"SU_STATUS=" + strconv.Itoa(tc.suStatus), "INSTALL_STATUS=" + strconv.Itoa(tc.install), "VERIFY_STATUS=" + strconv.Itoa(tc.verify)}
			result := runPackaging(t, root, tools, env, false, "-c", script)
			if result.code != tc.code || !strings.Contains(result.err, tc.diagnostic) {
				t.Errorf("status / diagnostic: %+v, want code %d containing %q", result, tc.code, tc.diagnostic)
			}
			calls, err := os.ReadFile(receipt)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if strings.Contains(string(calls), "pacman:") {
					t.Errorf("invalid metadata reached package manager: %s", calls)
				}
				return
			}
			want := "read:rimokon\nread:rimokon-bin\npacman:-S --needed --noconfirm -- " + tc.want + "\n"
			if tc.install == 0 {
				want += "pacman:-T -- " + tc.want + "\n"
			}
			if string(calls) != want {
				t.Errorf("metadata / package manager arguments:\n%s\nwant:\n%s", calls, want)
			}
		})
	}
}
