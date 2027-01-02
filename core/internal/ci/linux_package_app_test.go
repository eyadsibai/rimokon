package ci

import (
	"io/fs"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
)

// The .deb and .rpm have the remote and caster windows (#773): each file of the app, and for RPM,
// which leaves the folders it isn't told about, each folder.
func TestLinuxPackagesHaveTheWindows(t *testing.T) {
	const installed = "/usr/share/rimokon/apps/linux"
	spec := ciPlanRead(t, "packaging/linux/nfpm.yaml")
	app := filepath.Join(packagingRoot(t), "apps/linux")
	err := filepath.WalkDir(app, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(app, file)
		if err != nil {
			return err
		}
		to := path.Join(installed, filepath.ToSlash(rel))
		switch {
		case entry.IsDir():
			ciWorkflowContains(t, "RPM owns the app's folders", spec, "dst: "+to+"\n    type: dir\n    packager: rpm")
		case entry.Type()&fs.ModeSymlink != 0:
			// open-window is for key bindings from before `rimokon remote --window`: no package had it here
			ciWorkflowExcludes(t, "the checkout's own link", spec, rel)
		case path.Ext(rel) == "": // a qmldir
			ciWorkflowContains(t, "the app's files", spec, "src: apps/linux/"+filepath.ToSlash(rel)+"\n    dst: "+to+"\n    file_info:\n      mode: 0644")
		default:
			from := path.Join("apps/linux", path.Dir(filepath.ToSlash(rel)), "*"+path.Ext(rel))
			ciWorkflowContains(t, "the app's files", spec, "src: "+from+"\n    dst: "+path.Dir(to)+"\n    file_info:\n      mode: 0644")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ciWorkflowContains(t, "RPM owns the folder above", spec, "dst: /usr/share/rimokon/apps\n    type: dir\n    packager: rpm")
	ciWorkflowContains(t, "the desktop entry", spec, "src: .local/share/applications/rimokon.desktop\n    dst: /usr/share/applications/rimokon.desktop")
	// What the windows need isn't in every release: the packages recommend it, and install without it
	ciWorkflowExcludes(t, "package relations", spec, "depends:")
	deb, _, _ := strings.Cut(after(t, spec, "  deb:\n    recommends:\n"), "  rpm:\n")
	rpm, _, _ := strings.Cut(after(t, spec, "  rpm:\n    recommends:\n"), "\n\n")
	qt := strings.Fields(after(t, installhint.Qt.Debian, "apt install "))
	for _, list := range []struct {
		name, got string
		want      []string
	}{
		{"deb", deb, append([]string{"ffmpeg", "yt-dlp", "libnotify-bin"}, qt...)}, // notify-send isn't on Debian's desktops
		{"rpm", rpm + "\n", []string{"ffmpeg", "yt-dlp", "quickshell"}},
	} {
		if want := "      - " + strings.Join(list.want, "\n      - ") + "\n"; list.got != want {
			t.Errorf("the .%s recommends\n%s\nnot\n%s", list.name, list.got, want)
		}
	}
	ciWorkflowContains(t, "the entry's changes are checked", ciWorkflowRead(t, ".github/workflows/linux-packages.yml").head, "'.local/share/applications/**'")
}

// The entry is there without Quickshell, as Qt's own command opens the windows too, and where neither is installed a
// notice says what to do (cli's openWindow). On Wayland the windows of plain Qt go by StartupWMClass.
func TestDesktopEntryIsThereWithoutQuickshell(t *testing.T) {
	entry := ciPlanRead(t, ".local/share/applications/rimokon.desktop")
	main, _, _ := strings.Cut(entry, "[Desktop Action")
	ciWorkflowContains(t, "desktop entry", main, "\nExec=rimokon remote --window\n", "\nStartupWMClass=rimokon.qml\n")
	ciWorkflowExcludes(t, "desktop entry", main, "TryExec")
}

func after(t *testing.T, text, start string) string {
	t.Helper()
	_, rest, found := strings.Cut(text, start)
	if !found {
		t.Fatalf("no %q", start)
	}
	return rest
}

func TestInstalledPackageCheckCoversTheWindows(t *testing.T) {
	build := ciPlanRead(t, "packaging/linux/build-and-check.sh")
	check := ciPlanRead(t, "packaging/linux/check-installed.sh")
	ciWorkflowContains(t, "the app's checksums", build, `"$scratch/verify/APP_SHA256SUMS"`)
	ciWorkflowContains(t, "the installed windows", check,
		"cd /usr/share/rimokon/apps/linux && sha256sum --quiet -c /verify/APP_SHA256SUMS",
		"test -s /usr/share/applications/rimokon.desktop",
		"needs Quickshell", "the $window window opens with")
	// The real windows, with what each package recommends for them and no more
	windows := ciPlanRead(t, "packaging/linux/check-windows.sh")
	ciWorkflowContains(t, "the windows from the packages", windows, "for image in ubuntu:24.04 debian:stable fedora:latest; do", "--network none", "Recommends",
		"--no-install-recommends", "install_weak_deps=False", "rimokon remote --window", "rimokon cast --window", "nothing_runs")
	ciWorkflowExcludes(t, "the windows from the packages", windows, "sudo", "--nodigest", "--nodeps", "--nogpgcheck", "beam setup", "rimokon setup")
	workflow := ciWorkflowRead(t, ".github/workflows/linux-packages.yml").jobs["packages"]
	if built, opened := strings.Index(workflow, "packaging/linux/build-and-check.sh"), strings.Index(workflow, `packaging/linux/check-windows.sh "$ARCH" "$PWD/dist"`); built < 0 || opened < built {
		t.Error("the package workflow opens the windows once it has built the packages")
	}
	removed := check[strings.LastIndex(check, "dpkg -r rimokon"):]
	ciWorkflowContains(t, "nothing is left", removed, "/usr/share/rimokon /usr/share/beam-tv /usr/share/applications/rimokon.desktop")
	ciWorkflowExcludes(t, "the windows are there", check, "aren't in the .deb and .rpm packages")
}

func TestDocumentsSayThePackagesHaveTheWindows(t *testing.T) {
	for file, text := range oldNameDocs(t) {
		if strings.HasPrefix(file, "docs/release-notes/") {
			continue
		}
		if strings.Contains(text, "issues/773") || strings.Contains(text, "aren't in these packages") {
			t.Errorf("%s still says the .deb and .rpm have no windows", file)
		}
	}
	guide := ciPlanRead(t, "docs/install.md")
	// The commands that the program says, and that CI installs (TestTheWindowsAreTestedOnUbuntusOwnQt)
	ciWorkflowContains(t, "what the windows need on each system", guide, "| `"+installhint.Qt.Debian+"` |", "| Ubuntu 24.04 or newer, Debian 12 or newer |",
		"`sudo dnf install quickshell`", "`sudo pacman -S quickshell`")
	// The README and the other guides send people to that heading
	ciWorkflowContains(t, "the heading that others link to", guide, "\n## Ubuntu, Debian, Fedora\n")
}

// #162 is done: nothing calls a window without Quickshell planned, or says that the windows need Quickshell alone.
func TestNoPageCallsTheWindowsWithoutQuickshellPlanned(t *testing.T) {
	pages, root := oldNameDocs(t), packagingRoot(t)
	for _, pattern := range []string{"site/*.html", "site/tv/*.html"} {
		files, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil || len(files) == 0 {
			t.Fatalf("no %s (%v)", pattern, err)
		}
		for _, file := range files {
			pages[strings.TrimPrefix(file, root+"/")] = packagingRead(t, file)
		}
	}
	for file, text := range pages {
		if strings.HasPrefix(file, "docs/release-notes/") || strings.HasPrefix(file, "docs/design/") {
			continue
		}
		for _, old := range []string{"issues/162", "need Quickshell", "needs Quickshell", "needs [Quickshell]", "need [Quickshell]", "(Quickshell)", "with Quickshell)", "with Quickshell."} {
			if strings.Contains(text, old) {
				t.Errorf("%s still says %q", file, old)
			}
		}
	}
}
