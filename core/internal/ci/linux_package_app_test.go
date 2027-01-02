package ci

import (
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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
	// Quickshell isn't in every distribution: the packages install without it
	ciWorkflowExcludes(t, "package relations", spec, "quickshell")
	ciWorkflowContains(t, "the entry's changes are checked", ciWorkflowRead(t, ".github/workflows/linux-packages.yml").head, "'.local/share/applications/**'")
}

// What a desktop makes of the entry: one app, by its name in both languages, that opens the remote, and
// the caster as its second action, both without a terminal. It hides an entry whose TryExec it can't
// find: without Quickshell, a click would do nothing.
func TestTheDesktopEntryOpensBothWindows(t *testing.T) {
	groups, group := map[string]map[string]string{}, ""
	for _, line := range strings.Split(ciPlanRead(t, ".local/share/applications/rimokon.desktop"), "\n") {
		if name, ok := strings.CutPrefix(line, "["); ok {
			group = strings.TrimSuffix(name, "]")
			groups[group] = map[string]string{}
		} else if key, value, ok := strings.Cut(line, "="); ok && groups[group] != nil {
			groups[group][strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	app := groups["Desktop Entry"]
	for key, want := range map[string]string{"Type": "Application", "Name": "Rimokon", "Name[ar]": "ريموكون",
		"TryExec": "qs", "Terminal": "false", "Exec": "rimokon remote --window"} {
		if app[key] != want {
			t.Errorf("the desktop entry's %s is %q, want %q", key, app[key], want)
		}
	}
	var opens []string
	for _, name := range strings.FieldsFunc(app["Actions"], func(r rune) bool { return r == ';' }) {
		action := groups["Desktop Action "+name]
		opens = append(opens, action["Exec"])
		if action["Name"] == "" || action["Name[ar]"] == "" {
			t.Errorf("the action %s has no name in English or Arabic: %q", name, action)
		}
	}
	if !slices.Equal(opens, []string{"rimokon cast --window"}) {
		t.Errorf("its actions run %q, want the caster's window", opens)
	}
}

func TestInstalledPackageCheckCoversTheWindows(t *testing.T) {
	build := ciPlanRead(t, "packaging/linux/build-and-check.sh")
	check := ciPlanRead(t, "packaging/linux/check-installed.sh")
	ciWorkflowContains(t, "the app's checksums", build, `"$scratch/verify/APP_SHA256SUMS"`)
	ciWorkflowContains(t, "the installed windows", check,
		"cd /usr/share/rimokon/apps/linux && sha256sum --quiet -c /verify/APP_SHA256SUMS",
		"test -s /usr/share/applications/rimokon.desktop",
		"needs Quickshell", "the $window window opens with")
	removed := check[strings.LastIndex(check, "dpkg -r rimokon"):]
	ciWorkflowContains(t, "nothing is left", removed, "/usr/share/rimokon /usr/share/beam-tv /usr/share/applications/rimokon.desktop")
	ciWorkflowExcludes(t, "the windows are there", check, "aren't in the .deb and .rpm packages")
}
