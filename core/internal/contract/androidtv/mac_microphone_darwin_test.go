package androidtv

import (
	"os"
	"syscall"
	"testing"
	"time"
)

// Rimokon Sound itself, started by macOS's own open, gives the TV all that's said to it, and ends. Only what's said is
// made up (contract.RimokonSound): no microphone is touched, and nobody is asked for one. macos/test-shell.sh runs it on a
// Mac; elsewhere on Darwin the Swift compiler may be missing.
func TestMacMicrophoneApp(t *testing.T) {
	if os.Getenv("RIMOKON_MAC_SWIFT_VOICE") != "1" {
		t.Skip("run through macos/test-shell.sh with the Swift toolchain")
	}
	h := newTV(t)
	h.sim.Set(to{"features": features | 0x8, "voice_mode": "accept"})
	said, err := os.ReadFile(spokenFile())
	must(t, err)
	running := h.RimokonSound(map[string][]byte{"said.pcm": said})
	gone := func() bool { return !running() }

	began := time.Now()
	tm := h.Terminal("voice")
	tm.WaitFor(listening)
	t.Logf("the TV listened after %v", time.Since(began))
	if gone() {
		t.Error("nothing of it runs")
	}
	tm.Type("\r")
	tm.WantEnd(0)
	h.wantHeard(0)
	h.Until("Rimokon Sound to end", gone)

	// Nothing may leave the microphone on
	tm = h.Terminal("voice")
	tm.WaitFor(listening)
	tm.Signal(syscall.SIGKILL)
	tm.WantEnd(-int(syscall.SIGKILL))
	h.Until("Rimokon Sound to end with the rimokon that was killed", gone)
}
