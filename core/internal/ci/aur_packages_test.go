package ci

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

var aurPackages = []string{"rimokon-bin", "rimokon"}
var quotedFieldItem = regexp.MustCompile(`'[^']*'|"[^"]*"`)

// packageField reads the quoted items as the PKGBUILD writes them (one per
// line or on one line), distinguishing an absent field from an empty array.
func packageField(pkgbuild, name string) []string {
	m := regexp.MustCompile(`(?ms)^` + regexp.QuoteMeta(name) + `=\((.*?)\)\s*$`).FindStringSubmatch(pkgbuild)
	if m == nil {
		return nil
	}
	return append([]string{}, quotedFieldItem.FindAllString(m[1], -1)...)
}

func aurFile(t *testing.T, parts ...string) string {
	t.Helper()
	return filepath.Join(append([]string{packagingRoot(t), "packaging", "aur"}, parts...)...)
}

func aurPKGBUILD(t *testing.T, name string) string {
	t.Helper()
	return packagingRead(t, aurFile(t, name, "PKGBUILD"))
}

func packagingRequireContains(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("missing %q in %s", part, text)
		}
	}
}

func packagingRequireAll(t *testing.T, got []string, expected ...string) {
	t.Helper()
	for _, want := range expected {
		if !slices.Contains(got, want) {
			t.Errorf("%q missing %q", got, want)
		}
	}
}

func unquoteFields(fields []string) []string {
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		out = append(out, strings.Trim(field, `'"`))
	}
	return out
}

func packagingSortedSet(values []string) []string {
	out := slices.Clone(values)
	slices.Sort(out)
	return slices.Compact(out)
}

func TestAURPackagesNeedSamePrograms(t *testing.T) {
	// The same program, so both packages have the same dependency arrays.
	for _, name := range []string{"depends", "optdepends"} {
		want := packageField(aurPKGBUILD(t, "rimokon"), name)
		got := packageField(aurPKGBUILD(t, "rimokon-bin"), name)
		if len(want) == 0 || !slices.Equal(got, want) {
			t.Errorf("%s: rimokon-bin %q, rimokon %q", name, got, want)
		}
	}
}

func TestAURDefaultInstallKeepsFFmpegAndOptionalExtractor(t *testing.T) {
	for _, name := range aurPackages {
		t.Run(name, func(t *testing.T) {
			text := aurPKGBUILD(t, name)
			if got := packageField(text, "depends"); !slices.Equal(got, []string{"'ffmpeg'"}) {
				t.Errorf("depends = %q, want ['ffmpeg']", got)
			}
			var optional []string
			for _, item := range unquoteFields(packageField(text, "optdepends")) {
				pkg, _, _ := strings.Cut(item, ":")
				optional = append(optional, pkg)
			}
			packagingRequireAll(t, optional, "yt-dlp", "iproute2", "quickshell", "ttf-jetbrains-mono-nerd")
		})
	}
	if packageField(aurPKGBUILD(t, "rimokon"), "checkdepends") != nil {
		t.Error("fast source check should not require full-CI dependencies")
	}
	if packageField(aurPKGBUILD(t, "rimokon-bin"), "checkdepends") != nil {
		t.Error("prebuilt package unexpectedly declares test dependencies")
	}
}

func TestOtherPackagesDoNotWrapOptionalOrTestTools(t *testing.T) {
	root := packagingRoot(t)
	brew := packagingRead(t, filepath.Join(root, "packaging", "homebrew", "Formula", "rimokon.rb"))
	var deps []string
	for _, m := range regexp.MustCompile(`(?m)^  depends_on "([^"]+)"(.*)$`).FindAllStringSubmatch(brew, -1) {
		if m[2] == "" {
			deps = append(deps, m[1])
		}
	}
	if got := packagingSortedSet(deps); !slices.Equal(got, []string{"ffmpeg"}) {
		t.Errorf("Homebrew runtime dependencies %q, want ffmpeg", got)
	}
	packagingRequireContains(t, brew, "brew install yt-dlp")
	nix := packagingRead(t, filepath.Join(root, "flake.nix"))
	packagingRequireContains(t, nix, "nativeBuildInputs = [ makeBinaryWrapper ];")
	var pathLines []string
	for _, line := range strings.Split(nix, "\n") {
		if strings.Contains(line, "--prefix PATH") || strings.Contains(line, "--suffix PATH") {
			pathLines = append(pathLines, line)
		}
	}
	if len(pathLines) == 0 {
		t.Fatal("no wrapped PATH")
	}
	paths := strings.Join(pathLines, "\n")
	packagingRequireContains(t, paths, "ffmpeg-headless")
	if regexp.MustCompile(`\b(?:python3?|uv|jq|yt-dlp|iproute2|bash|fish|zsh|nodejs|go|quickshell)\b`).MatchString(paths) {
		t.Errorf("Nix wrapped optional/test tool in PATH: %s", paths)
	}
}

// Arch's makepkg makes a -debug package beside each by default, and yay installs it. The two have
// the same file, so a move from one package to the other would fail.
func TestAURPackagesHaveNoDebugPackages(t *testing.T) {
	for _, pkg := range aurPackages {
		packagingRequireAll(t, unquoteFields(packageField(aurPKGBUILD(t, pkg), "options")), "!debug")
	}
}

// The packages from before the new name have some of the same files: pacman takes them away after
// one yes. Nothing says that it provides them, as their commands are gone.
func TestAURPackagesTakeThePlaceOfTheOldOnes(t *testing.T) {
	old := []string{"beam-tv", "beam-tv-bin"}
	for _, tc := range []struct {
		pkg, other string
		provides   []string
	}{{"rimokon", "rimokon-bin", nil}, {"rimokon-bin", "rimokon", []string{"rimokon=$pkgver"}}} {
		spec := aurPKGBUILD(t, tc.pkg)
		for field, want := range map[string][]string{
			"conflicts": append([]string{tc.other, "beam-tv-git"}, old...), "replaces": old, "provides": tc.provides,
		} {
			if got := packagingSortedSet(unquoteFields(packageField(spec, field))); !slices.Equal(got, packagingSortedSet(want)) {
				t.Errorf("%s: %s %q, want %q", tc.pkg, field, got, want)
			}
		}
	}
}

func TestOnlyTheTwoAURPackagesAreThere(t *testing.T) {
	recipes, err := filepath.Glob(aurFile(t, "*", "PKGBUILD"))
	if err != nil || len(recipes) != len(aurPackages) {
		t.Errorf("the recipes are %q (%v), want those of %q", recipes, err, aurPackages)
	}
	for _, workflow := range []string{"aur.yml", "release.yml"} {
		ciWorkflowExcludes(t, workflow, ciPlanRead(t, ".github/workflows/"+workflow), "beam", "Beam", "BEAM")
	}
}

func TestAURReleaseWorkflowLinesToFillIn(t *testing.T) {
	for _, tc := range []struct {
		pkg      string
		prefixes []string
	}{
		{"rimokon", []string{"pkgver=", "sha256sums="}},
		{"rimokon-bin", []string{"pkgver=", "sha256sums=", "sha256sums_x86_64=", "sha256sums_aarch64="}},
	} {
		text := aurPKGBUILD(t, tc.pkg)
		for _, prefix := range tc.prefixes {
			matches := regexp.MustCompile(`(?m)^`+regexp.QuoteMeta(prefix)).FindAllString(text, -1)
			if len(matches) != 1 {
				t.Errorf("%s: %s appears %d times, want 1", tc.pkg, prefix, len(matches))
			}
		}
	}
	workflow := packagingRead(t, filepath.Join(packagingRoot(t), ".github", "workflows", "release.yml"))
	for _, asset := range []string{"rimokon-linux-amd64", "rimokon-linux-arm64"} {
		packagingRequireContains(t, workflow, asset)
		packagingRequireContains(t, aurPKGBUILD(t, "rimokon-bin"), asset)
	}
}

// Someone who had Beam installs this package, and someone who had v0.13 updates it: both are told
// what to do with their settings, by a link that leads somewhere.
func TestAURMessageSaysWhatToDoNext(t *testing.T) {
	const moved = "docs/install.md#coming-from-013-or-older"
	for _, hook := range []string{"post_install", "post_upgrade"} {
		tools := packagingTools(t, "bash", "cat")
		result := runPackaging(t, t.TempDir(), tools, nil, false, "-e", "-c", `source "$1"; `+hook, "_", aurFile(t, "rimokon.install"))
		if result.code != 0 {
			t.Fatal(result.err)
		}
		packagingRequireContains(t, result.out, "https://github.com/eyadsibai/rimokon/blob/main/"+moved, "rimokon setup",
			"rimokon menu install", "rimokon remote --window, rimokon cast --window", "ttf-jetbrains-mono-nerd",
			"/usr/share/rimokon/omarchy-plugin/", "omarchy plugin enable eyad.rimokon", "/usr/share/rimokon/skills/rimokon/SKILL.md")
		said := map[string]bool{}
		for _, line := range strings.Split(result.out, "\n") {
			if said[line] && strings.HasPrefix(line, "==> ") {
				t.Errorf("%s says it twice: %s", hook, line)
			}
			said[line] = true
		}
	}
	packagingRequireContains(t, packagingRead(t, filepath.Join(packagingRoot(t), "docs/install.md")), "\n## Coming from 0.13 or older\n")
}

func TestAURPackagesShareInstallMessage(t *testing.T) {
	want := packagingRead(t, aurFile(t, "rimokon.install"))
	for _, name := range aurPackages {
		if got := packagingRead(t, aurFile(t, name, "rimokon.install")); got != want {
			t.Errorf("%s: install message differs from common hook", name)
		}
	}
}

func TestAURInstallFilesLaysOutRimokon(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("GNU install and find")
	}
	if _, err := exec.LookPath("install"); err != nil {
		t.Skip("GNU install and find")
	}
	tmp := t.TempDir()
	pkgdir, program := filepath.Join(tmp, "pkg"), filepath.Join(tmp, "program")
	testFile(t, program, "#!/bin/sh\n", 0o600)
	// This is the package() layout helper, not install.sh. The only destination
	// is a temporary package tree, and the input program is a dummy file.
	tools := packagingTools(t, "bash", "install", "ln", "find", "sed", "mkdir", "cat", "grep")
	home := t.TempDir()
	xdg := filepath.Join(home, "managed-config")
	for _, dir := range []string{filepath.Join(home, ".config"), xdg} {
		packagingMkdir(t, filepath.Join(dir, "beam", "keys"))
		testFile(t, filepath.Join(dir, "beam", "keys", "sentinel"), "paired", 0600)
	}
	env := []string{"HOME=" + home, "XDG_CONFIG_HOME=" + xdg}
	result := runPackaging(t, packagingRoot(t), tools, env, false, aurFile(t, "install-files.sh"), pkgdir, program, "rimokon-bin")
	if result.code != 0 {
		t.Fatalf("install-files.sh: %+v", result)
	}
	hook := runPackaging(t, packagingRoot(t), tools, env, false, "-c", `source "$1"; post_install; post_upgrade`, "_", aurFile(t, "rimokon.install"))
	if hook.code != 0 {
		t.Fatalf("package hook: %+v", hook)
	}
	var installedPlugin struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(packagingRead(t, filepath.Join(pkgdir, "usr/share/rimokon/omarchy-plugin/manifest.json"))), &installedPlugin); err != nil {
		t.Fatal(err)
	}
	if installedPlugin.ID != "eyad.rimokon" {
		t.Errorf("the message says to enable eyad.rimokon, and the widget is %q", installedPlugin.ID)
	}
	for _, dir := range []string{filepath.Join(home, ".config"), xdg} {
		if _, err := os.Lstat(filepath.Join(dir, "rimokon")); !os.IsNotExist(err) {
			t.Fatalf("package or hook created new settings directory: %v", err)
		}
		if got := packagingRead(t, filepath.Join(dir, "beam", "keys", "sentinel")); got != "paired" {
			t.Fatalf("legacy pairing changed: %q", got)
		}
	}
	if err := filepath.WalkDir(pkgdir, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && (strings.HasSuffix(path, "/.config/rimokon") || strings.HasSuffix(path, "/etc/xdg/rimokon")) {
			t.Errorf("package contains a new settings directory: %s", path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join(pkgdir, "usr", "lib", "rimokon", "bin")
	installed := filepath.Join(lib, "rimokon")
	info, err := os.Lstat(installed)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o100 == 0 || packagingRead(t, installed) != packagingRead(t, program) {
		t.Fatalf("rimokon is not the executable input file: %v", info.Mode())
	}
	examples := filepath.Join(pkgdir, "usr", "share", "rimokon", "examples")
	configFile := filepath.Join(examples, "config.toml")
	if info, err := os.Lstat(configFile); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("packaged TOML example is not a regular file: %v", err)
	}
	if got, err := os.ReadFile(configFile); err != nil || string(got) != packagingRead(t, filepath.Join(packagingRoot(t), "examples", "config.toml")) {
		t.Errorf("packaged TOML example is missing or differs from the source: %v", err)
	}

	license, err := os.Stat(filepath.Join(pkgdir, "usr", "share", "licenses", "rimokon-bin", "LICENSE"))
	if err != nil || !license.Mode().IsRegular() {
		t.Fatalf("license missing: %v", err)
	}
	if got, err := os.Readlink(filepath.Join(pkgdir, "usr/bin/rimokon")); err != nil || got != "/usr/lib/rimokon/bin/rimokon" {
		t.Errorf("rimokon link = %q, %v", got, err)
	}
	app := filepath.Join(pkgdir, "usr", "share", "rimokon", "apps", "linux")
	for _, name := range []string{"shell.qml", "RemoteWindow.qml", "CastWindow.qml", "Rimokon/Style.qml", "i18n/ar.json"} {
		file := filepath.Join(app, name)
		stat, err := os.Lstat(file)
		if err != nil || !stat.Mode().IsRegular() || stat.Mode().Perm()&0o111 != 0 {
			t.Fatalf("%s is not an ordinary nonexecutable app file: %v", name, err)
		}
		if packagingRead(t, file) != packagingRead(t, filepath.Join(packagingRoot(t), "apps", "linux", name)) {
			t.Errorf("%s: installed contents differ from the app source", name)
		}
	}
	desktop := filepath.Join(packagingRoot(t), ".local/share/applications/rimokon.desktop")
	if _, err := os.Stat(desktop); err == nil {
		path := filepath.Join(pkgdir, "usr/share/applications/rimokon.desktop")
		if packagingRead(t, path) != packagingRead(t, desktop) {
			t.Error("installed desktop entry differs from the source")
		}
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(lib, "../../../share/rimokon/apps/linux"))
	resolvedApp, appErr := filepath.EvalSymlinks(app)
	if err != nil || appErr != nil || resolved != resolvedApp {
		t.Errorf("application directory relative to the installed binary: %q, %v; expected %q, %v", resolved, err, resolvedApp, appErr)
	}

	if packagingRead(t, filepath.Join(pkgdir, "usr/share/rimokon/skills/rimokon/SKILL.md")) != packagingRead(t, filepath.Join(packagingRoot(t), "skills/rimokon/SKILL.md")) {
		t.Error("installed skill is not the current source skill")
	}
	unit := packagingRead(t, filepath.Join(pkgdir, "usr", "lib", "systemd", "user", "rimokon-mpris.service"))
	packagingRequireContains(t, unit, "\nExecStart=/usr/bin/rimokon mpris\n")
}

func TestNativeContributorAndAURDocumentation(t *testing.T) {
	readme := packagingRead(t, filepath.Join(packagingRoot(t), "README.md"))
	if strings.Contains(readme, "uvx ruff") || !strings.Contains(readme, "go vet") {
		t.Error("contributor checks should name Go checks")
	}
	aur := packagingRead(t, aurFile(t, "README.md"))
	if !strings.Contains(aur, "rimokon-linux-") {
		t.Error("AUR documentation doesn't name the release's executable")
	}
}

func TestVersionIsDocumented(t *testing.T) {
	for _, path := range []string{"README.md", "docs/using-beam.md", "skills/rimokon/SKILL.md", "site/index.html"} {
		if text := packagingRead(t, filepath.Join(packagingRoot(t), path)); !strings.Contains(text, "rimokon version") {
			t.Errorf("%s omits the installed version command", path)
		}
	}
}

func TestNixVersionNamesRevision(t *testing.T) {
	flake := packagingRead(t, filepath.Join(packagingRoot(t), "flake.nix"))
	declaration := regexp.MustCompile(`(?m)^\s*version = [^;]+;`).FindString(flake)
	if !strings.Contains(declaration, "self.shortRev") || !strings.Contains(declaration, "self.dirtyShortRev") || strings.Contains(declaration, "lastModifiedDate") {
		t.Errorf("Nix version does not identify its commit: %q", declaration)
	}
	// A flake can't see its tag, so the release is the newest one with notes (#803)
	ciWorkflowContains(t, "Nix version", declaration, `"${release}+${`)
	ciWorkflowContains(t, "Nix release", flake, "builtins.readDir ./docs/release-notes", "builtins.compareVersions a b > 0")
	notes, err := os.ReadDir(filepath.Join(packagingRoot(t), "docs/release-notes"))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range notes {
		if !regexp.MustCompile(`^v\d+\.\d+\.\d+\.md$`).MatchString(n.Name()) {
			t.Errorf("docs/release-notes/%s: Nix takes the names in this folder for releases", n.Name())
		}
	}
}

func TestHomebrewHintsSayRimokon(t *testing.T) {
	formula := packagingRead(t, filepath.Join(packagingRoot(t), "packaging/homebrew/Formula/rimokon.rb"))
	_, hints, _ := strings.Cut(formula, "def caveats")
	hints, _, _ = strings.Cut(hints, "\n    EOS")
	if !strings.Contains(hints, "rimokon setup") || strings.Contains(hints, "Beam") {
		t.Errorf("the formula's hints say Beam, or aren't found:\n%s", hints)
	}
}

// The Mac permission instructions must name the executable shipped by Brew
// and the release. Keep this check runnable on Linux as well.
func TestMacFirewallNamesTheInstalledProgram(t *testing.T) {
	source := packagingRead(t, filepath.Join(packagingRoot(t), "core/internal/cli/firewall.go"))
	if !strings.Contains(source, "allow rimokon for casting") {
		t.Error("the Mac firewall advice must name rimokon")
	}
}
