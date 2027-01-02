package installer

import (
	"slices"
	"strings"
	"testing"
)

// Uninstalling also takes back what `rimokon omarchy install` wrote for Hyprland, where it did; the program itself does
// that, as it does for the menu. If it can't, that's said, and the rest is uninstalled all the same.
func TestUninstallTakesRimokonOutOfHyprland(t *testing.T) {
	asked := func(f *fixture) bool {
		return slices.ContainsFunc(f.commandNames(), func(c string) bool { return strings.HasSuffix(c, " omarchy remove windows keys --yes") })
	}
	f := newFixture(t)
	f.wantCode(0)
	if asked(f) {
		t.Errorf("installing ran %q", f.commandNames())
	}
	f.wantCode(0, "--uninstall")
	if asked(f) {
		t.Errorf("with nothing there, uninstalling ran %q", f.commandNames())
	}
	f.wantCode(0)
	writeFile(t, f.homePath(".config/hypr/rimokon.lua"), "-- Rimokon\n", 0o600)
	f.wantCode(0, "--uninstall")
	if !asked(f) {
		t.Errorf("uninstalling ran %q", f.commandNames())
	}
}
