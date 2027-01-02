//go:build linux || darwin

package firetv

import (
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	sim "github.com/eyadsibai/rimokon/core/internal/sim/firetv"
)

func TestMain(m *testing.M) { contract.Main(m, nil) }

func startTV(t *testing.T, as map[string]any) *sim.Sim {
	t.Helper()
	tv, err := sim.Start(sim.Options{Host: contract.Loopback(t), Port: sim.FreePort, DIALPort: sim.FreePort, SSDPPort: sim.FreePort, TV: as})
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
