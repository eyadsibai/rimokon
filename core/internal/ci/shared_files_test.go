package ci

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// What each package must have, written out here on its own: packaging/shared-files must not be the
// only thing that says what's right. A line is "TO < FILE", "TO/ < FOLDER/" (each file in it) or,
// for what a package has of its own, "TO -> what the link says".
const (
	wantEverywhere = `
share/bash-completion/completions/rimokon < .local/share/bash-completion/completions/rimokon
share/fish/vendor_completions.d/rimokon.fish < .config/fish/completions/rimokon.fish
`
	wantOnLinux = `
share/applications/rimokon.desktop < .local/share/applications/rimokon.desktop
`
	wantAURAndNix = wantEverywhere + `
share/rimokon/examples/config.toml < examples/config.toml
share/rimokon/examples/scenes/ < examples/scenes/
share/rimokon/skills/rimokon/SKILL.md < skills/rimokon/SKILL.md
share/zsh/site-functions/_rimokon < .local/share/zsh/site-functions/_rimokon
`
	wantAURAndNixOnLinux = wantAURAndNix + wantOnLinux + `
share/rimokon/apps/linux/ < apps/linux/
share/rimokon/omarchy-plugin/ < .config/omarchy/plugins/eyad.rimokon/
`
)

// wantedFiles has a line's "-> link" or "< file" for each path, and a folder's for each file in it.
func wantedFiles(t *testing.T, lines string) map[string]string {
	t.Helper()
	want := map[string]string{}
	add := func(to, from string) {
		if _, twice := want[to]; twice {
			t.Fatalf("%s is there twice", to)
		}
		want[to] = from
	}
	for line := range strings.Lines(lines) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		to, from, _ := strings.Cut(line, " ")
		folder, isFolder := strings.CutPrefix(from, "< ")
		if !isFolder || !strings.HasSuffix(folder, "/") {
			add(to, from)
			continue
		}
		files := 0
		root := filepath.Join(packagingRoot(t), folder)
		if err := filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
			if err != nil || !entry.Type().IsRegular() {
				return err
			}
			rel, err := filepath.Rel(root, file)
			files++
			add(to+filepath.ToSlash(rel), from+filepath.ToSlash(rel))
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if files == 0 {
			t.Fatalf("%s has no files", folder)
		}
	}
	return want
}

// checkInstalled compares a folder's files, links, contents and modes with the wanted ones.
func checkInstalled(t *testing.T, root string, want map[string]string) {
	t.Helper()
	left := maps.Clone(want)
	if err := filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			if mode := info.Mode().Perm(); rel != "." && mode != 0o755 {
				t.Errorf("the folder %s has mode %o", rel, mode)
			}
			return nil
		}
		from, wanted := left[rel]
		delete(left, rel)
		if !wanted {
			t.Errorf("%s doesn't belong in this package", rel)
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			if to, err := os.Readlink(file); err != nil || "-> "+to != from {
				t.Errorf("%s is a link to %q (%v), want %s", rel, to, err, from)
			}
			return nil
		}
		source, isFile := strings.CutPrefix(from, "< ")
		if !isFile {
			t.Errorf("%s is a file, want %s", rel, from)
			return nil
		}
		if packagingRead(t, file) != packagingRead(t, filepath.Join(packagingRoot(t), source)) {
			t.Errorf("%s isn't %s", rel, source)
		}
		if mode := info.Mode().Perm(); mode != 0o644 {
			t.Errorf("%s has mode %o", rel, mode)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, rel := range slices.Sorted(maps.Keys(left)) {
		t.Errorf("%s isn't installed (%s)", rel, left[rel])
	}
}

func sharedInstall(t *testing.T, dir, prefix string, packages ...string) packagingResult {
	t.Helper()
	script := filepath.Join(packagingRoot(t), "packaging/install-shared.sh")
	// The builder's umask must not make a package's folders private
	return runPackaging(t, dir, packagingTools(t, "bash", "install", "find", "mkdir"), nil, false,
		append([]string{"-c", `umask 077; exec bash "$0" "$@"`, script, prefix}, packages...)...)
}

func TestSharedFilesOfEachPackage(t *testing.T) {
	flake := packagingRead(t, filepath.Join(packagingRoot(t), "flake.nix"))
	packagingRequireContains(t, flake,
		`bash packaging/install-shared.sh $out nix${lib.optionalString stdenvNoCC.hostPlatform.isLinux " nix-linux"}`)
	packagingRequireContains(t, packagingRead(t, aurFile(t, "install-files.sh")),
		"\nbash packaging/install-shared.sh \"$pkgdir/usr\" aur\n")
	for _, tc := range []struct {
		name, want string
		packages   []string
	}{
		{"aur", wantAURAndNixOnLinux, []string{"aur"}},
		{"nix on a Mac", wantAURAndNix, []string{"nix"}},
		{"nix on Linux", wantAURAndNixOnLinux, []string{"nix", "nix-linux"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prefix := filepath.Join(t.TempDir(), "usr")
			if r := sharedInstall(t, packagingRoot(t), prefix, tc.packages...); r.code != 0 {
				t.Fatalf("install-shared.sh: %+v", r)
			}
			checkInstalled(t, prefix, wantedFiles(t, tc.want))
		})
	}
}

// The whole AUR package, with what it has on its own.
func TestAURPackageHasItsFilesAndNoOthers(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("GNU install")
	}
	program := filepath.Join(t.TempDir(), "program")
	testFile(t, program, "#!/bin/sh\n", 0o700)
	pkgdir := filepath.Join(t.TempDir(), "pkg")
	r := runPackaging(t, packagingRoot(t), packagingTools(t, "bash", "install", "ln", "find", "sed", "mkdir"), nil, false,
		aurFile(t, "install-files.sh"), pkgdir, program, "rimokon-bin")
	if r.code != 0 {
		t.Fatalf("install-files.sh: %+v", r)
	}
	usr := filepath.Join(pkgdir, "usr")
	// These two aren't the checkout's files as they are, and the program has a mode of its own
	for _, name := range []string{"rimokon-devmode-renew", "rimokon-mpris"} {
		unit := filepath.Join(usr, "lib/systemd/user", name+".service")
		want := strings.Replace(packagingRead(t, filepath.Join(packagingRoot(t), "examples/systemd", name+".service")),
			"\nExecStart=%h/.local/bin/rimokon ", "\nExecStart=/usr/bin/rimokon ", 1)
		if text := packagingRead(t, unit); text != want || !strings.Contains(text, "\nExecStart=/usr/bin/rimokon ") {
			t.Errorf("%s is\n%s\nwant\n%s", name, text, want)
		}
		packagingRemove(t, unit)
	}
	installed := filepath.Join(usr, "lib/rimokon/bin/rimokon")
	if info, err := os.Lstat(installed); err != nil || info.Mode() != 0o755 || packagingRead(t, installed) != "#!/bin/sh\n" {
		t.Errorf("the program is %v, %v", info, err)
	}
	packagingRemove(t, installed)
	checkInstalled(t, usr, wantedFiles(t, wantAURAndNixOnLinux+`
bin/rimokon -> /usr/lib/rimokon/bin/rimokon
lib/systemd/user/rimokon-devmode-renew.timer < examples/systemd/rimokon-devmode-renew.timer
share/doc/rimokon/README.md < README.md
share/licenses/rimokon-bin/LICENSE < LICENSE
`))
}

func packagingRemove(t *testing.T, file string) {
	t.Helper()
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
}

// A package that lacks files must not be built.
func TestSharedInstallRefusesWhatItCantInstall(t *testing.T) {
	for _, tc := range []struct{ name, list, pkg, says string }{
		{"no such file", "aur file missing share/x\n", "aur", "no file missing"},
		{"no such folder", "aur tree missing share/x\n", "aur", "no folder missing"},
		{"empty folder", "aur tree empty share/x\n", "aur", "no files in empty"},
		{"folder for a file", "aur file full share/x\n", "aur", "no file full"},
		{"no such kind", "aur link full/file share/x\n", "aur", "a kind that isn't one: link"},
		{"no such package", "aur file full/file share/x\n", "arch", "not a package: arch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, folder := range []string{"packaging", "empty", "full"} {
				packagingMkdir(t, filepath.Join(dir, folder))
			}
			testFile(t, filepath.Join(dir, "full/file"), "x", 0o600)
			testFile(t, filepath.Join(dir, "packaging/shared-files"), tc.list, 0o600)
			if r := sharedInstall(t, dir, filepath.Join(dir, "usr"), tc.pkg); r.code == 0 || !strings.Contains(r.err, tc.says) {
				t.Errorf("got %+v, want a failure that says %q", r, tc.says)
			}
		})
	}
}

const (
	nfpmSharedStart = "  # >>> shared files: written from packaging/shared-files, by core/internal/ci/shared_files_test.go\n"
	nfpmSharedEnd   = "  # <<< shared files\n"
)

// The .deb's and .rpm's shared files are written into nfpm.yaml.
func TestSharedFilesInNfpm(t *testing.T) {
	file := filepath.Join(packagingRoot(t), "packaging/linux/nfpm.yaml")
	spec := packagingRead(t, file)
	before, rest, started := strings.Cut(spec, nfpmSharedStart)
	got, after, ended := strings.Cut(rest, nfpmSharedEnd)
	if !started || !ended {
		t.Fatal("nfpm.yaml hasn't the lines around the shared files")
	}
	var section strings.Builder
	listed := map[string]string{}
	for line := range strings.Lines(packagingRead(t, filepath.Join(packagingRoot(t), "packaging/shared-files"))) {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		if len(fields) != 4 {
			t.Fatalf("shared-files: not PACKAGES KIND FROM TO: %s", line)
		}
		if !slices.Contains(strings.Split(fields[0], ","), "deb-rpm") {
			continue
		}
		from, to := fields[2], fields[3]
		if fields[1] != "file" {
			t.Fatalf("shared-files: nfpm.yaml can't take a %s: %s", fields[1], line)
		}
		listed[to] = "< " + from
		section.WriteString("  - src: " + from + "\n    dst: /usr/" + to + "\n    file_info:\n      mode: 0644\n")
	}
	if want := wantedFiles(t, wantEverywhere+wantOnLinux); !maps.Equal(listed, want) {
		t.Errorf("shared-files gives the .deb and .rpm\n%v\nwant\n%v", listed, want)
	}
	if os.Getenv("RIMOKON_GOLDEN") == "write" {
		testFile(t, file, before+nfpmSharedStart+section.String()+nfpmSharedEnd+after, 0o644)
		return
	}
	if got != section.String() {
		t.Errorf("nfpm.yaml has\n%s\nwant\n%s\nRIMOKON_GOLDEN=write writes it", got, section.String())
	}
}
