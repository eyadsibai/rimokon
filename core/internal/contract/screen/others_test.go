//go:build linux || darwin

package screen

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract/desktop"
)

// ---------- where it keeps what off acts on: this user's alone, or it doesn't run ----------

// runtimeRefused fails the test unless on, status and off each refuse the runtime folder,
// saying why, and the desktop was never reached.
func runtimeRefused(t *testing.T, h *desktop.Home, why string) {
	t.Helper()
	for _, arg := range []string{"on", "status", "off"} {
		h.Screen(arg).Want(1, "", "beam: won't use "+h.Runtime+": "+why+". Remove it, or set XDG_RUNTIME_DIR.\n")
	}
	if runs := h.Lines("runs"); len(runs) > 0 {
		t.Errorf("the desktop was reached: %q", runs)
	}
}

func TestRuntimeFolder_ALink(t *testing.T) {
	h := newHome(t)
	if err := os.Mkdir(h.Path("elsewhere"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(h.Path("elsewhere"), h.Runtime); err != nil {
		t.Fatal(err)
	}
	runtimeRefused(t, h, "it isn't a folder of yours")
}

func TestRuntimeFolder_AFile(t *testing.T) {
	h := newHome(t)
	h.File("run/tv-screen", "", 0o600)
	runtimeRefused(t, h, "it isn't a folder of yours")
}

func TestRuntimeFolder_OneOthersCanWriteTo(t *testing.T) {
	h := newHome(t)
	if err := os.Mkdir(h.Runtime, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []os.FileMode{0o770, 0o702} {
		if err := os.Chmod(h.Runtime, mode); err != nil {
			t.Fatal(err)
		}
		runtimeRefused(t, h, "other users can write to it")
	}
	os.Chmod(h.Runtime, 0o700)
}

func TestRuntimeFolder_OneOthersCanRead(t *testing.T) {
	h := newHome(t)
	if err := os.Mkdir(h.Runtime, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(h.Runtime, 0o755); err != nil {
		t.Fatal(err)
	}
	h.Screen("status").Want(0, "screen:  off\n", "")
	if fi, err := os.Stat(h.Runtime); err != nil || fi.Mode().Perm() != 0o700 { // put right
		t.Errorf("the runtime folder: %v %v", fi, err)
	}
}

func TestRuntimeFolder_HelpNeedsItToo(t *testing.T) {
	h := newHome(t)
	h.File("run/tv-screen", "", 0o600)
	h.Screen("help").Want(1, "", "beam: won't use "+h.Runtime+": it isn't a folder of yours. Remove it, or set XDG_RUNTIME_DIR.\n")
}

// ---------- beam screen pair --web: Sunshine's own page ----------

const opened = "opened https://localhost:47990 (accept the self-signed certificate to pair Moonlight)\n"

func TestPages_ThePage(t *testing.T) {
	h := newHome(t)
	h.Screen("pair", "--web").Did(opened, "")
	h.Until("the browser", func() bool { return len(h.Lines("acts")) > 0 }) // it doesn't wait for it
	acts(t, h, "xdg-open https://localhost:47990")
}

func TestPages_ThePageOverSSH(t *testing.T) {
	// The browser needs the session's display: its socket in the runtime folder says which
	h := newHome(t)
	h.File("run/wayland-0.lock", "", 0o600)
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: h.Path("run", "wayland-7"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	h.Screen("pair", "--web").Did(opened, "")
	h.Until("the browser", func() bool { return len(h.Lines("acts")) > 0 })
	if got := h.State().Wayland; got == nil || *got != "wayland-7" {
		t.Errorf("the browser was opened on %v", got)
	}
}

// A log a stand-in is writing has only its whole lines: it makes the file, then writes the line.
func TestPages_ALogBeingWrittenHasOnlyItsWholeLines(t *testing.T) {
	h := newHome(t)
	for _, c := range []struct {
		text string
		want []string
	}{{"", nil}, {`["xdg-open", "https://localhost:47990"]` + "\n" + `["xdg-o`, []string{"xdg-open https://localhost:47990"}}} {
		if err := os.WriteFile(filepath.Join(h.Desk, "acts"), []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := h.Lines("acts"); !slices.Equal(got, c.want) {
			t.Errorf("%q has the lines %q, want %q", c.text, got, c.want)
		}
	}
}

// ---------- what beam screen says off Linux ----------

func TestOffLinux_ItNeedsLinux(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("what rimokon screen says off Linux")
	}
	t.Parallel()
	gate.Pass(t)
	desktop.NewHome(t).Beam("screen", "on").Want(1, "", "beam: rimokon screen needs Linux (Hyprland, Sunshine and Moonlight)\n")
}
