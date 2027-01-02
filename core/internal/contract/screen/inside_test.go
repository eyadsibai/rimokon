//go:build linux || darwin

package screen

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract/desktop"
)

// rimokon status asks the screen itself; the answer is the one of rimokon screen status --json.
func TestStatus_TheScreenAskedInside(t *testing.T) {
	t.Parallel()
	states := []struct {
		name string
		make func(h *desktop.Home)
		says string // in the answer
	}{
		{"off", func(*desktop.Home) {}, `"mode": ""`},
		{"the monitor alone", func(h *desktop.Home) { h.Screen("headless", "on") }, `"mode": "headless"`},
		{"streaming", func(h *desktop.Home) { h.Screen("on"); h.Connect(true) }, `"streaming": true`},
		{"mirrored, nobody connected", func(h *desktop.Home) { h.Screen("mirror") }, `"layout": "mirror"`},
		{"the sound here", func(h *desktop.Home) { h.Screen("audio", "local") }, `"audio": "local"`},
		{"the settings' sound", func(h *desktop.Home) { h.Reset(append(desktop.OtherTV, "screen.audio = 'local'")...) }, `"audio": "local"`},
		{"its notes cut off as they're written", func(h *desktop.Home) {
			h.Screen("mirror")
			for name, left := range map[string]string{"layout": "", "stream-output": "HEADL\xc3", "sunshine.conf.running": "log_p"} {
				h.File("run/tv-screen/"+name, left, 0o600)
			}
		}, `"output": "HEADL`},
		{"no Hyprland", func(h *desktop.Home) { os.Remove(h.Path("bin/hyprctl")) }, `"output": ""`},
	}
	for _, s := range states {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			h := desktop.NewHome(t)
			s.make(h)
			inside := h.Beam("status", "--json")
			if inside.Code != 0 || !strings.Contains(inside.Out, s.says) {
				t.Fatalf("exit %d, stderr %q, and no %s in %s", inside.Code, inside.Err, s.says, inside.Out)
			}
			var status struct{ Screen any }
			var alone any
			if err := errors.Join(json.Unmarshal([]byte(inside.Out), &status), json.Unmarshal([]byte(h.Screen("status", "--json").Out), &alone)); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(status.Screen, alone) {
				t.Errorf("status has %v, and the screen alone says %v", status.Screen, alone)
			}
		})
	}
}

// Whoever asks the desktop is the status itself, not a second Rimokon that it started.
func TestStatus_StartsNoSecondRimokon(t *testing.T) {
	t.Parallel()
	h := desktop.NewHome(t)
	asked := h.Path("asked-by")
	for name, says := range map[string]string{"hyprctl": "echo '[]'", "systemctl": "exit 3", "pactl": "exit 1"} {
		os.Remove(h.Path("bin", name))
		h.Stub(name, fmt.Sprintf("echo $PPID >>'%s'; %s", asked, says))
	}
	p := h.Start("status", "--json")
	p.CloseInput()
	if r := p.Wait(); r.Code != 0 || !strings.Contains(r.Out, `"mode": ""`) {
		t.Fatalf("exit %d, %q: %s", r.Code, r.Err, r.Out)
	}
	b, err := os.ReadFile(asked)
	if err != nil {
		t.Fatal(err)
	}
	for _, by := range strings.Fields(string(b)) {
		if by != strconv.Itoa(p.PID()) {
			t.Errorf("process %s asked the desktop, not the status itself (%d)", by, p.PID())
		}
	}
}

// A status whose caller stops waiting takes along what it asked: a desktop that hangs would
// otherwise keep one more program for each look.
func TestStatus_ThatDiesLeavesNothingBehind(t *testing.T) {
	t.Parallel()
	h := desktop.NewHome(t)
	hung := h.Path("hung")
	os.Remove(h.Path("bin/hyprctl"))
	h.Stub("hyprctl", fmt.Sprintf("echo $$ >'%s.new'; mv '%[1]s.new' '%[1]s'; exec tail -f /dev/null", hung))
	p := h.Start("status", "--json")
	pid := 0
	h.Until("the desktop is asked", func() bool {
		b, _ := os.ReadFile(hung)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		return pid != 0
	})
	p.Signal(syscall.SIGKILL)
	h.Until("what it asked is gone", func() bool { return syscall.Kill(pid, 0) != nil })
}
