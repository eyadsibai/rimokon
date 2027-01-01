package ci

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func linuxPackageMockShebang(t *testing.T) string {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	bash, err = filepath.Abs(bash)
	if err != nil {
		t.Fatal(err)
	}
	return "#!" + bash + "\n"
}

func TestLinuxReleasePackagesAreVerifiedBeforeUpload(t *testing.T) {
	w := ciWorkflowRead(t, ".github/workflows/release.yml")
	build := w.jobs["linux"]
	ciWorkflowContains(t, "native package build", build, "packaging/linux/build-and-check.sh")
	ciWorkflowExcludes(t, "native package build", build, "\n        if:")
	verify := strings.Index(build, "packaging/linux/build-and-check.sh")
	if verify < 0 || verify > strings.Index(build, "actions/upload-artifact@") {
		t.Error("native packages must be verified before upload")
	}
	publish := w.jobs["release"]
	ciWorkflowContains(t, "required release packages", publish, "rimokon-linux-amd64.deb", "rimokon-linux-arm64.deb", "rimokon-linux-amd64.rpm", "rimokon-linux-arm64.rpm", `sha256sum "${assets[@]}" | cmp - SHA256SUMS`)
}

func TestLinuxPackageWorkflowCannotPublish(t *testing.T) {
	w := ciWorkflowRead(t, ".github/workflows/linux-packages.yml")
	ciWorkflowContains(t, "verification-only trigger", w.head, "workflow_dispatch:", "pull_request:", "contents: read")
	ciWorkflowExcludes(t, "verification workflow", w.head, "push:", "tags:", "contents: write")
	build := w.jobs["packages"]
	ciWorkflowContains(t, "both native runners", build, "ubuntu-24.04", "ubuntu-24.04-arm", "amd64", "arm64", "persist-credentials: false", "packaging/linux/build-and-check.sh", "version.release=$TAG", "CGO_ENABLED=0")
	ciWorkflowExcludes(t, "package verification job", build, "gh release", "secrets.", "git push", "contents: write")
}

func TestLinuxPackageContentsAndIsolatedChecks(t *testing.T) {
	spec := ciPlanRead(t, "packaging/linux/nfpm.yaml")
	ciWorkflowContains(t, "package spec", spec, "name: rimokon", "arch: ${ARCH}", "version: ${VERSION}", "recommends:", "  - ffmpeg", "  - yt-dlp", "dst: /usr/bin/rimokon", "/usr/share/bash-completion/completions/rimokon", "/usr/share/fish/vendor_completions.d/rimokon.fish", "/usr/share/zsh/site-functions/_rimokon")
	// (no .deb or .rpm was ever called beam-tv, so there's nothing to take the place of)
	ciWorkflowExcludes(t, "package spec", spec, "depends:", "provides:", "conflicts:", "replaces:", "python", "beam")
	if commands := strings.Count(spec, "dst: /usr/bin/"); commands != 1 {
		t.Errorf("the packages have %d commands, want rimokon alone", commands)
	}
	build := ciPlanRead(t, "packaging/linux/build-and-check.sh")
	ciWorkflowContains(t, "package build and checks", build, "github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.48.0", "SOURCE_DATE_EPOCH", "ubuntu:24.04", "debian:stable", "fedora:latest", "--network none", "dst=/packages,readonly", "dst=/verify,readonly", "lg-sim", `sha256sum "rimokon-linux-$arch.deb" "rimokon-linux-$arch.rpm"`)
	check := ciPlanRead(t, "packaging/linux/check-installed.sh")
	ciWorkflowContains(t, "installed package smoke", check, "dpkg -i", "rpm -U --nosignature", "RIMOKON_NO_DISCOVERY=1", "/usr/bin/rimokon", "rimokon --help", "rimokon version", "rimokon tv vol 21", "rimokon tv status", `sha256sum < "/packages/rimokon-linux-$arch"`, "sha256sum < /usr/bin/rimokon", "dpkg -r rimokon", "rpm -e rimokon", "legacy.$format", "for path in /usr/bin/{beam,cast,dlna,tv-screen} /usr/share/beam-tv ", `[[ $release_sum == "$installed_sum" ]]`)
	verify := strings.Index(check, "sha256sum -c /verify/SHA256SUMS")
	if verify < 0 || verify > strings.Index(check, "rpm -U") || verify > strings.Index(check, "dpkg -i") {
		t.Error("check both package digests before installing either package")
	}
	ciWorkflowContains(t, "the installed program's name", check, `[[ $(rimokon version) == "Rimokon $tag" ]]`)
	ciWorkflowExcludes(t, "package checks", check, "beam setup", "install.sh", "sudo", "--nodigest", "--nodeps", "--nogpgcheck")
}

// This exercises the actual release build/check script without downloading a
// packager, running Docker or installing anything on the test host.
func TestLinuxPackageBuildRefusesFailedChecks(t *testing.T) {
	shebang := linuxPackageMockShebang(t)
	const all = "deb\nrpm\nubuntu:24.04\ndebian:stable\nfedora:latest\n"
	for _, tc := range []struct {
		failure, calls, version string
	}{
		{"", all, ""},
		{"the old name", "", "Beam v0.13.0"},
		{"another version", "", "Rimokon v0.12.0"},
		{"deb", "deb\n", ""},
		{"rpm", "deb\nrpm\n", ""},
		{"ubuntu:24.04", "deb\nrpm\nubuntu:24.04\n", ""},
		{"debian:stable", "deb\nrpm\nubuntu:24.04\ndebian:stable\n", ""},
		{"fedora:latest", all, ""},
	} {
		t.Run(tc.failure, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, body string) {
				testFile(t, filepath.Join(dir, name), shebang+"set -eu\n"+body, 0700)
			}
			write("rimokon-linux-amd64", `[[ $1 == version && $RIMOKON_NO_DISCOVERY == 1 ]]

echo "$VERSION_LINE"`)
			write("uname", "echo x86_64")
			write("git", "echo 1700000000")
			if _, err := exec.LookPath("sha256sum"); err != nil {
				write("sha256sum", `exec shasum -a 256 "$@"`)
			}
			write("go", `if [[ $1 == install ]]; then
    cat > "$GOBIN/nfpm" <<'NFPM'
`+shebang+`set -eu
[[ $1 == package && $2 == --config && $4 == --packager && $6 == --target ]]
if [[ $3 == packaging/linux/upgrade-fixture.yaml ]]; then
    [[ $7 == */verify/legacy.$5 && $7 != "$FIXTURE/legacy.$5" ]]
else
    [[ $3 == packaging/linux/nfpm.yaml && $7 == "$FIXTURE/rimokon-linux-amd64.$5" ]]
    echo "$5" >> "$FIXTURE/calls"
    [[ $5 != "$FAILURE" ]]
fi
echo package > "$7"
NFPM
    chmod +x "$GOBIN/nfpm"
else
    [[ $1 == -C && $2 == core && $3 == build && $5 == -o ]]
    touch "$6"
fi`)
			write("docker", `[[ $1 == run && $2 == --rm && $3 == --init && $4 == --network && $5 == none ]]
[[ $7 == *,dst=/packages,readonly && $9 == *,dst=/verify,readonly ]]
verify=${9#*,src=}
verify=${verify%,dst=/verify,readonly}
[[ -s $verify/SHA256SUMS && -s $verify/legacy.deb && -s $verify/legacy.rpm ]]
echo "${10}" >> "$FIXTURE/calls"
[[ ${10} != "$FAILURE" ]]`)
			env := append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"), "RUNNER_TEMP="+dir, "FIXTURE="+dir, "FAILURE="+tc.failure, "VERSION_LINE="+cmp.Or(tc.version, "Rimokon v0.13.0"))
			testFile(t, filepath.Join(dir, "calls"), "", 0600)
			code, out, errOut := ciWorkflowRunScript(t, dir, `bash "$SOURCE" v0.13.0 amd64 "$FIXTURE"`, append(env, "SOURCE="+filepath.Join(packagingRoot(t), "packaging/linux/build-and-check.sh")))
			calls, err := os.ReadFile(filepath.Join(dir, "calls"))
			if err != nil || string(calls) != tc.calls || (code == 0) != (tc.failure == "") {
				t.Fatalf("exit=%d calls=%q (want %q), stdout=%q stderr=%q err=%v", code, calls, tc.calls, out, errOut, err)
			}
		})
	}
}

func TestLinuxInstallDocsPreferReleasePackages(t *testing.T) {
	doc := ciPlanRead(t, "docs/install.md")
	_, section, _ := strings.Cut(doc, "## Ubuntu, Debian, Fedora")
	section, _, _ = strings.Cut(section, "\n## ")
	ciWorkflowContains(t, "install docs", section, "rimokon-linux-amd64.deb", "rimokon-linux-amd64.rpm", "rimokon-linux-arm64", "recommends", "yt-dlp", "ffmpeg")
	ciWorkflowExcludes(t, "install docs", section, "no `.deb`", "python3", "Python 3.")
	if strings.Index(section, "rimokon-linux-amd64.deb") > strings.Index(section, "nix profile install") {
		t.Error("packages must be the first install route")
	}
	readme := ciPlanRead(t, "README.md")
	_, readme, _ = strings.Cut(readme, "### On Ubuntu, Debian or Fedora")
	readme, _, _ = strings.Cut(readme, "\n### ")
	ciWorkflowContains(t, "README install route", readme, ".deb", ".rpm", "release")
	ciWorkflowExcludes(t, "README install route", readme, "no `.deb`")
}

// With --ignore-missing, sha256sum is content when the package has no line in
// SHA256SUMS but another file there does. So each command takes the line of the
// package it installs, and stops without one.
func TestPackageInstallsCheckTheirOwnFile(t *testing.T) {
	installs := regexp.MustCompile(`sudo (?:apt install|dnf install|rpm -U --nosignature) \./(rimokon-linux-\w+)\.(deb|rpm)`)
	found := 0
	for name, text := range installPages(t) {
		if strings.Contains(text, "--ignore-missing") {
			t.Errorf("%s: --ignore-missing passes when the package's own checksum is missing", name)
		}
		for _, m := range installs.FindAllStringSubmatchIndex(text, -1) {
			found++
			check := fmt.Sprintf(`grep ' %s\.%s$' SHA256SUMS | sha256sum --check && `, text[m[2]:m[3]], text[m[4]:m[5]])
			if !strings.HasSuffix(text[:m[0]], check) {
				t.Errorf("%s: %q must come right after %q", name, text[m[0]:m[1]], check)
			}
		}
	}
	if found == 0 {
		t.Error("no command installs a .deb or .rpm")
	}
}
