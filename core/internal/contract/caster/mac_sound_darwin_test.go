//go:build darwin

package caster

import (
	"os"
	"strings"
	"testing"
)

// Rimokon Sound itself, started by macOS's own open. Only what it hears is made up (contract.RimokonSound).
// macos/test-shell.sh runs it on a Mac; elsewhere on Darwin the Swift compiler may be missing.
func TestMacSoundApp(t *testing.T) {
	if os.Getenv("RIMOKON_MAC_SWIFT_SOUND") != "1" {
		t.Skip("run through macos/test-shell.sh with the Swift toolchain")
	}
	f := newFixture(t)
	running := f.RimokonSound(nil)
	f.ok("play", "--audio", "desktop")
	f.until(object{"state": "playing"})
	f.hears(strings.Repeat("\x34\x12\x78\x56", 2000)) // its tone
	if !running() {
		t.Error("nothing of it runs")
	}
	f.ok("stop")
	f.until(object{"state": "stopped"})
	f.Until("Rimokon Sound to end", func() bool { return !running() })
}
