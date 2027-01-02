package testguard

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
)

// OwnNetwork says whether the test may have this Mac's packet filter drop packets between its own
// connections, for simkit.Deafen: with RIMOKON_TEST_PF=1, on a computer that's there for tests, where sudo asks
// nothing and the filter is on (sudo pfctl -E). A Mac has no network of a test's own.
func OwnNetwork(t *testing.T) (here bool) {
	t.Helper()
	if os.Getenv("RIMOKON_TEST_PF") != "1" {
		t.Skip("it would change this Mac's packet filter: only with RIMOKON_TEST_PF=1")
	}
	t.Cleanup(func() { // whatever the test left deaf
		anchor := fmt.Sprintf("com.apple/rimokon-test-%d", os.Getpid())
		if out, err := exec.Command("sudo", "-n", "pfctl", "-q", "-a", anchor, "-F", "rules").CombinedOutput(); err != nil {
			t.Errorf("pfctl: %v: %s", err, out)
		}
	})
	return true
}
