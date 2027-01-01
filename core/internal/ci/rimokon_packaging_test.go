package ci

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Each package installs one command, and its folders have the same name. Where an old name still
// stands, it's the Mac app's identity, or the packages that the AUR's take the place of.
func TestPackagesHaveOneName(t *testing.T) {
	root := packagingRoot(t)
	brew := packagingRead(t, filepath.Join(root, "packaging/homebrew/Formula/rimokon.rb"))
	packagingRequireContains(t, brew, "class Rimokon < Formula", `std_go_args(ldflags: flags), "./cmd/rimokon"`, "assert_equal [bin/\"rimokon\"], bin.children", `(share/"rimokon/apps").install "apps/linux"`, `assert_path_exists share/"rimokon/apps/linux/shell.qml"`)
	cask := packagingRead(t, filepath.Join(root, "packaging/homebrew/Casks/rimokon.rb"))
	packagingRequireContains(t, cask, "cask \"rimokon\"", "Rimokon-macOS.zip", "app \"Rimokon.app\"", "uninstall quit: \"tv.beam.Beam\"")
	nix := packagingRead(t, filepath.Join(root, "flake.nix"))
	packagingRequireContains(t, nix, "pname = \"rimokon\";", "mainProgram = \"rimokon\";", "default = rimokon;", "$out/lib/rimokon/bin/rimokon")

	old := regexp.MustCompile(`\b_?([Bb]eam|tv-screen|open-window)\b|BEAM_|bin/(cast|dlna)\b`)
	stays := regexp.MustCompile(`tv\.beam\.(Beam|devmode-renew)|'beam-tv(-bin|-git)?'|^# beam-tv and beam-tv-bin are the packages from before the new name|^  conflicts_with .*`)
	files := []string{
		"packaging/shared-files", "packaging/install-shared.sh", "packaging/linux/nfpm.yaml", "packaging/linux/build-and-check.sh",
		"packaging/aur/install-files.sh", "packaging/aur/check-arm64.sh", "packaging/aur/rimokon/PKGBUILD", "packaging/aur/rimokon-bin/PKGBUILD",
		"packaging/homebrew/Formula/rimokon.rb", "packaging/homebrew/Casks/rimokon.rb", "packaging/homebrew/tap.sh", "flake.nix",
	}
	err := filepath.WalkDir(filepath.Join(root, "examples"), func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, file)
		files = append(files, rel)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		for i, line := range strings.Split(packagingRead(t, filepath.Join(root, file)), "\n") {
			if said := old.FindString(stays.ReplaceAllString(line, "")); said != "" {
				t.Errorf("%s:%d has the old name %q: %s", file, i+1, said, strings.TrimSpace(line))
			}
		}
	}
}

func TestRimokonBinaryPackageKeepsVerifiedBytes(t *testing.T) {
	packagingRequireAll(t, unquoteFields(packageField(aurPKGBUILD(t, "rimokon-bin"), "options")), "!debug", "!strip")
	for _, workflow := range []string{".github/workflows/aur.yml", ".github/workflows/release.yml"} {
		text := ciPlanRead(t, workflow)
		packagingRequireContains(t, text, "check-arm64.sh")
		packagingRequireContains(t, text, "cmp \"$stage/usr/lib/rimokon/bin/rimokon\"")
	}
	arm := packagingRead(t, filepath.Join(packagingRoot(t), "packaging/aur/check-arm64.sh"))
	packagingRequireContains(t, arm, `PKGDEST="$scratch" makepkg --config "$scratch/makepkg.conf"`, `bsdtar -xf "${archives[0]}"`, `grep -Fxq 'arch = aarch64'`, `cmp "$scratch/stage/usr/lib/rimokon/bin/rimokon" "${input[0]}"`)
}

func TestRimokonHostedPackageUpgrade(t *testing.T) {
	w := ciWorkflowRead(t, ".github/workflows/ci.yml")
	ciWorkflowContains(t, "Homebrew local upgrade fixture", w.jobs["homebrew"], "run: packaging/homebrew/check-upgrade.sh")
	check := "\n" + packagingRead(t, filepath.Join(packagingRoot(t), "packaging/homebrew/check-upgrade.sh"))
	packagingRequireContains(t, check, `in "0.12.0 $v012" "0.13.0 $v013"; do`, "\n  guide beam-tv\n  not_installed formula beam-tv\n",
		// from a tap that isn't trusted: skipped, then updated by the guide's own steps
		"\nbrew untrust --formula eyadsibai/tap/rimokon\n", "\nbrew update\nbrew upgrade\ninstalled formula rimokon 0.13.0 ", "\nguide rimokon\nupgraded ",
		"docs/install.md |", `bash -euxo pipefail "$scratch/commands" </dev/null`)
	if strings.Contains(check, "brew migrate") || regexp.MustCompile(`brew trust [-a-z]`).MatchString(check) {
		t.Error("the Homebrew check does what nobody who upgrades does")
	}
}

func TestRimokonSourceCheckUsesHermeticFastUnits(t *testing.T) {
	for _, tc := range []struct {
		name, version string
		goStatus      string
		pass          bool
		wantGo        bool
	}{
		{"valid", "Rimokon v0.13.0", "0", true, true},
		{"wrong version", "Rimokon v0.12.0", "0", false, false},
		{"unit failure", "Rimokon v0.13.0", "3", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, tools := t.TempDir(), packagingTools(t, "bash", "mktemp", "rm")
			core := filepath.Join(root, "rimokon-0.13.0/core")
			packagingMkdir(t, core)
			shell := "#!" + filepath.Join(tools, "bash") + "\nset -eu\n"
			testFile(t, filepath.Join(core, "rimokon"), shell+`[[ "$1" = version && $RIMOKON_NO_DISCOVERY = 1 && $HOME = "$SOURCE"/.rimokon-check.* ]]
printf '%s\n' "$VERSION"`, 0700)
			testFile(t, filepath.Join(tools, "go"), shell+`[[ "$*" = 'test ./internal/version ./internal/shared/apps ./internal/shared/config' ]]
[[ "$RIMOKON_NO_DISCOVERY" = 1 && $HOME = "$SOURCE"/.rimokon-check.* && $XDG_CONFIG_HOME = "$HOME/config" ]]
printf 'go\n' > "$RECEIPT"
exit "$GO_STATUS"`, 0700)
			receipt := filepath.Join(root, "calls")
			env := []string{"SOURCE=" + root, "VERSION=" + tc.version, "GO_STATUS=" + tc.goStatus, "RECEIPT=" + receipt}
			r := runPackaging(t, root, tools, env, false, "-e", "-c", `source "$1"; pkgver=0.13.0; srcdir="$SOURCE"; check`, "_", aurFile(t, "rimokon", "PKGBUILD"))
			if (r.code == 0) != tc.pass {
				t.Errorf("check result = %+v, want pass %t", r, tc.pass)
			}
			calls, _ := os.ReadFile(receipt)
			if (string(calls) == "go\n") != tc.wantGo {
				t.Errorf("check called go: %q, want %t", calls, tc.wantGo)
			}
		})
	}
}

// (The other packages' entry is in shared_files_test.go.)
func TestHomebrewPackagesTheLinuxDesktopEntry(t *testing.T) {
	brew := packagingRead(t, filepath.Join(packagingRoot(t), "packaging/homebrew/Formula/rimokon.rb"))
	packagingRequireContains(t, brew, `(share/"applications").install ".local/share/applications/rimokon.desktop"`)
}
