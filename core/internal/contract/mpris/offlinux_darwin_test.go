package mpris

import (
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

func TestMain(m *testing.M) { contract.Main(m, nil) }

// MPRIS is a D-Bus interface, which macOS hasn't: rimokon mpris says so.
func TestOffLinux_ItNeedsLinux(t *testing.T) {
	t.Parallel()
	h := contract.New(t)
	h.Rimokon("mpris").Want(1, "", "rimokon: rimokon mpris needs Linux (MPRIS is a D-Bus interface)\n")
}
