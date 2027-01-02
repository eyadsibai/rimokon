package installer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckoutLinkOwnership(t *testing.T) {
	f := newFixture(t)
	root := filepath.Dir(f.src)
	sibling := f.src + "-sibling"
	writeFile(t, f.srcPath(".local/bin/rimokon"), "rimokon\n", 0o755)
	writeFile(t, filepath.Join(sibling, "rimokon"), "foreign\n", 0o600)
	writeFile(t, f.homePath(".local/bin/file"), "mine\n", 0o600)
	symlink(t, f.src, filepath.Join(root, "checkout-alias"))
	symlink(t, sibling, f.srcPath("outside"))
	symlink(t, "loop2", f.homePath(".local/bin/loop1"))
	symlink(t, "loop1", f.homePath(".local/bin/loop2"))
	for _, tc := range []struct {
		name, target string
		owned        bool
	}{
		{"direct", f.srcPath(".local/bin/rimokon"), true},
		{"relative", "../../../Rimokon checkout/.local/bin/rimokon", true},
		{"through-alias", filepath.Join(root, "checkout-alias/.local/bin/rimokon"), true},
		{"stale", f.srcPath(".local/share/rimokon/tvcommon.py"), true},
		{"stale-through-alias", filepath.Join(root, "checkout-alias/.local/share/rimokon/tvcommon.py"), true},
		{"missing-then-back", f.src + "/missing/../.local/bin/rimokon", true},
		{"sibling", filepath.Join(sibling, "rimokon"), false},
		{"outside-via-checkout", f.srcPath("outside/rimokon"), false},
		{"outside-then-back", f.src + "/outside/../foreign", false},
		{"file", "", false},
		{"loop1", "", false},
		{"checkout-root", f.src, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := f.homePath(".local/bin/" + tc.name)
			if tc.target != "" {
				symlink(t, tc.target, path)
			}
			if got := ownsLink(f.src, path); got != tc.owned {
				t.Errorf("ownership of %s: %v, want %v", path, got, tc.owned)
			}
		})
	}
}

func TestPruneDoesNotWalkDirectorySymlink(t *testing.T) {
	f := newFixture(t)
	outside := filepath.Join(filepath.Dir(f.src), "foreign-plugin")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(outside, "stale")
	symlink(t, f.srcPath(".local/share/rimokon/old"), link)
	symlink(t, outside, f.homePath(".config/omarchy/plugins/foreign"))
	f.wantCode(0, "--uninstall")
	wantLink(t, link, f.srcPath(".local/share/rimokon/old"))
	wantLink(t, f.homePath(".config/omarchy/plugins/foreign"), outside)
}

func TestPruneDoesNotWalkNestedPluginThroughSymlink(t *testing.T) {
	f := newFixture(t)
	outside := filepath.Join(filepath.Dir(f.src), "other-plugin")
	link := filepath.Join(outside, "tools", "stale")
	symlink(t, f.srcPath("missing"), link)
	symlink(t, outside, f.homePath(plugin))
	f.wantCode(0, "--uninstall")
	wantLink(t, link, f.srcPath("missing"))
	wantLink(t, f.homePath(plugin), outside)
}

func TestHomeAliasOfCheckoutIsRefusedBeforeBuild(t *testing.T) {
	f := newFixture(t)
	old := f.srcPath(".local/bin/rimokon")
	writeFile(t, old, "old rimokon\n", 0o755)
	alias := filepath.Join(filepath.Dir(f.src), "home-alias")
	symlink(t, f.src, alias)
	f.env.Home = alias
	f.wantCode(1, "--force")
	if len(f.commands.commands) != 0 || !strings.Contains(f.err.String(), "checkout and the destination home must be distinct") {
		t.Errorf("unsafe home accepted: %v, %q", f.commandNames(), f.err.String())
	}
	wantFile(t, old, "old rimokon\n")
	wantAbsent(t, old+".bak")
}

func TestInstallDoesNotReplaceCheckoutThroughHomeDirectoryLink(t *testing.T) {
	f := newFixture(t)
	symlink(t, f.srcPath(".local/bin"), f.homePath(".local/bin"))
	f.wantCode(1, "--force")
	wantFile(t, f.srcPath(programRel), "new rimokon\n")
	wantAbsent(t, f.srcPath(programRel+".bak"))
	wantLink(t, f.homePath(".local/bin"), f.srcPath(".local/bin"))
}

func TestUninstallDoesNotPruneCheckoutThroughHomeParentLink(t *testing.T) {
	f := newFixture(t)
	symlink(t, f.srcPath(".local"), f.homePath(".local"))
	f.wantCode(1, "--uninstall")
	wantFile(t, f.srcPath(bashCompletion), "completion\n")
	wantLink(t, f.homePath(".local"), f.srcPath(".local"))
}

func TestForeignLoopingPluginSymlinkIsPreserved(t *testing.T) {
	f := newFixture(t)
	loop := f.homePath(pluginsRoot + "/loop")
	symlink(t, "loop", loop)
	f.wantCode(0)
	wantLink(t, loop, "loop")
	wantLink(t, f.homePath(programRel), f.srcPath(programRel))
	f.wantCode(0, "--uninstall")
	wantLink(t, loop, "loop")
	wantAbsent(t, f.homePath(programRel))
}

func TestUninstallLeavesForeignPluginRootFile(t *testing.T) {
	f := newFixture(t)
	f.wantCode(0)
	root := f.homePath(pluginsRoot)
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, "foreign\n", 0o600)
	f.wantCode(0, "--uninstall")
	wantFile(t, root, "foreign\n")
	wantAbsent(t, f.homePath(programRel))
}

func TestUninstallLeavesUnresolvableDirectoryLinks(t *testing.T) {
	f := newFixture(t)
	f.wantCode(0)
	path := f.homePath(pluginsRoot)
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	symlink(t, filepath.Base(path), path)
	f.wantCode(0, "--uninstall")
	wantLink(t, path, filepath.Base(path))
	wantAbsent(t, f.homePath(programRel))
}

func TestHomeResolvesSymlinksBeforeDotDot(t *testing.T) {
	for _, exists := range []bool{false, true} {
		t.Run(map[bool]string{false: "new-home", true: "existing-home"}[exists], func(t *testing.T) {
			f := newFixture(t)
			root := filepath.Dir(f.src)
			a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
			if err := os.MkdirAll(filepath.Join(b, "child"), 0o700); err != nil {
				t.Fatal(err)
			}
			symlink(t, filepath.Join(b, "child"), filepath.Join(a, "alias"))
			actual := filepath.Join(b, "home")
			if exists {
				if err := os.MkdirAll(actual, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			f.env.Home = a + "/alias/../home"
			f.wantCode(0)
			wantLink(t, filepath.Join(actual, programRel), f.srcPath(programRel))
			wantAbsent(t, filepath.Join(a, "home", programRel))
		})
	}
	t.Run("alias-then-parent-is-checkout", func(t *testing.T) {
		f := newFixture(t)
		alias := filepath.Join(filepath.Dir(f.src), "other", "alias")
		symlink(t, f.srcPath("core"), alias)
		f.env.Home = alias + "/.."
		f.wantCode(1)
		wantAbsent(t, f.srcPath(programRel))
		wantAbsent(t, filepath.Join(filepath.Dir(alias), programRel))
	})
}

func TestCanonicalHomeReachesInstallerChild(t *testing.T) {
	f := newFixture(t)
	root := filepath.Dir(f.src)
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	if err := os.MkdirAll(filepath.Join(b, "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	symlink(t, filepath.Join(b, "child"), filepath.Join(a, "alias"))
	rawHome := a + "/alias/../home"
	actual := filepath.Join(b, "home")
	tools := filepath.Join(root, "tools")
	writeFile(t, filepath.Join(tools, "omarchy"), "#!/bin/sh\nexit 0\n", 0o755)
	artifact := filepath.Join(root, "dummy-rimokon")
	writeFile(t, artifact, "#!/bin/sh\nprintf '%s\n' \"$HOME\" > \"$RECEIPT\"\n", 0o755)
	receipt := filepath.Join(root, "receipt")
	commands, err := NewOSCommands(root, []string{"PATH=" + tools, "HOME=" + rawHome, "RECEIPT=" + receipt, "RIMOKON_NO_DISCOVERY=1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.env.Home = rawHome
	f.env.Commands = commands
	f.env.BuiltExecutable = artifact
	f.wantCode(0)
	wantFile(t, receipt, actual+"\n")
	wantLink(t, filepath.Join(actual, programRel), f.srcPath(programRel))
	if !strings.Contains(f.out.String(), "Installed Rimokon into "+rawHome+"\n") {
		t.Errorf("changed supplied HOME display: %q", f.out.String())
	}
}
