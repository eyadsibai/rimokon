//go:build linux || darwin

package linuxapp

import (
	"os"
	"testing"
)

// The desktop knows Rimokon's windows by the name of its .desktop file: so they have its icon, and a window rule finds
// them (rimokon omarchy). Without that they'd be one more Quickshell.
func TestTheWindowsAreCalledRimokon(t *testing.T) {
	linuxOnly(t)
	for _, line := range [][]string{{"remote", "--window"}, {"cast", "--window"}, {"palette"}} {
		h := appHome(t)
		h.Stub("qs", `case "$*" in
  *" ipc call rimokon state") [ -e "$HOME/qs-up" ] || exit 255; printf '%s\n' '{"windows":["remote","cast"]}'; exit 0 ;;
  *" ipc call "*) [ -e "$HOME/qs-up" ] || exit 255; exit 0 ;;
esac
printf '%s' "${QS_APP_ID:-}" > "$HOME/called"
: > "$HOME/qs-up"`)
		h.Rimokon(line...).Want(0, "", "")
		if got, err := os.ReadFile(h.Path("called")); err != nil || string(got) != "rimokon" {
			t.Errorf("%q: its windows are called %q (%v)", line, got, err)
		}
	}
}
