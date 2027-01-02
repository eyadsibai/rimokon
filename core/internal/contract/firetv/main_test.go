//go:build linux || darwin

package firetv

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	sim "github.com/eyadsibai/rimokon/core/internal/sim/firetv"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

func TestMain(m *testing.M) { contract.Main(m, contract.Programs{"mpv": mpv, "adb": platformTools}) }

// mpv stands in for mpv: it notes its window's title and the size of each picture that it's told to show, and its
// window is closed after the second.
func mpv(args []string) int {
	var sock string
	seen, err := os.Create(filepath.Join(os.Getenv("HOME"), "seen"))
	if err != nil {
		return 1
	}
	defer seen.Close()
	for _, a := range args {
		if s, ok := strings.CutPrefix(a, "--input-ipc-server="); ok {
			sock = s
		} else if title, ok := strings.CutPrefix(a, "--title="); ok {
			fmt.Fprintln(seen, title)
		}
	}
	l, err := net.Listen("unix", sock)
	if err != nil {
		return 1
	}
	conn, err := l.Accept()
	if err != nil {
		return 1
	}
	shown := 0
	for lines := bufio.NewScanner(conn); shown < 2 && lines.Scan(); {
		var line struct{ Command []string }
		if json.Unmarshal(lines.Bytes(), &line) == nil && len(line.Command) == 3 && line.Command[0] == "loadfile" {
			picture, _ := os.ReadFile(line.Command[1])
			fmt.Fprintln(seen, len(picture))
			shown++
		}
	}
	return 0
}

func startTV(t *testing.T, as map[string]any) *sim.Sim {
	t.Helper()
	tv, err := sim.Start(sim.Options{Host: contract.Loopback(t), Port: sim.FreePort, DIALPort: sim.FreePort, SSDPPort: sim.FreePort,
		Gate: simkit.NewGate(), TV: as})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tv.Close() })
	return tv
}

func set(t *testing.T, tv *sim.Sim, changes map[string]any) {
	t.Helper()
	if err := tv.Set(changes); err != nil {
		t.Fatal(err)
	}
}

func waitState(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waiting for %s", what)
		}
	}
}
