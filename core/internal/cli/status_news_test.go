package cli

import (
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/mpris"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// listeningPlayer is where a rimokon mpris would hear of what others do and learn.
func listeningPlayer(t *testing.T) *net.UnixConn {
	t.Helper()
	dir, err := os.MkdirTemp("", "look") // short: a socket's path has a limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("XDG_RUNTIME_DIR", dir)
	if err := os.Mkdir(filepath.Join(dir, "cast"), 0o700); err != nil {
		t.Fatal(err)
	}
	player, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: filepath.Join(dir, "cast/mpris.sock"), Net: "unixgram"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { player.Close() })
	return player
}

// A status tells rimokon mpris what it learnt of the default TV, as rimokon tv status would have
// said it, and nothing of any other.
func TestStatusJSON_TellsThePlayer(t *testing.T) {
	player := listeningPlayer(t)

	t.Setenv(config.AddressVariable("lg"), "") // (the tests' own seal)
	settings := config.NewDict()
	settings.Set("RIMOKON_TV", "den")
	settings.Set("RIMOKON_TV_den", "lg 127.0.0.1")
	settings.Set("RIMOKON_TV_hall", "lg 127.0.0.2")
	st := device.Status{Name: "Den TV", Power: "Active", App: "netflix", Volume: device.Volume{Level: 20, Known: true, Muted: true},
		Answered: device.Answered{Power: true, App: true, Volume: true}}
	said := ""
	ask := func(name string, tv answering) {
		tv.info = device.Info{Kind: "lg"}
		c := command{rimokon: &rimokon{settings: settings, stdout: io.Discard, stderr: io.Discard}, tv: name, kind: "lg", drv: answeringDriver{tv}}
		c.statusJSON(t.Context(), config.NewDict(), false, false)
		var lines strings.Builder
		c.stdout = &lines
		c.tvStatusOnly(t.Context())
		said = lines.String()
	}
	heard := func() (l mpris.Look) {
		t.Helper()
		player.SetReadDeadline(time.Now().Add(20 * time.Second)) // (it's told before the status ends)
		b := make([]byte, 1<<16)
		n, err := player.Read(b)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b[:n], &l); err != nil {
			t.Fatal(err)
		}
		return l
	}

	ask("hall", answering{status: st})
	t.Run("another address", func(t *testing.T) {
		t.Setenv(config.AddressVariable("lg"), "127.0.0.3")
		ask("den", answering{status: st})
	})
	before := time.Now()
	ask("den", answering{status: st})
	l := heard()
	if l.Text != said || !strings.Contains(said, "20 (muted)") || l.Code != 0 || l.Config != config.ConfigFile() || l.Started.Before(before) {
		t.Errorf("it told %+v, want %q from after %v", l, said, before)
	}
	ask("den", answering{refused: device.ErrUnreachable})
	if l := heard(); l.Text != "" || l.Code != 1 {
		t.Errorf("of a TV that didn't answer it told %+v", l)
	}
}
