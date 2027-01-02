package netdial

import (
	"net"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/route"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
	"github.com/eyadsibai/rimokon/core/internal/testguard"
)

// The first packet of a connection gets lost, and the system sends it again after a second. A device at home
// has answered long before, so it counts as gone by then; one on a remote route has longer.
func TestTimeoutOnARemoteRoute(t *testing.T) {
	if !testguard.OwnNetwork(t) {
		return
	}
	dial := func(t *testing.T, lost time.Duration) (time.Duration, error) {
		t.Helper()
		var plain net.ListenConfig
		plain.SetMultipathTCP(false) // which can't be deafened
		l, err := plain.Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		if err := simkit.Deafen(l); err != nil {
			t.Fatal(err)
		}
		if lost > 0 {
			defer time.AfterFunc(lost, func() { simkit.Hear(l) }).Stop()
		}
		start := time.Now()
		c, err := Dialer{Timeout: 500 * time.Millisecond}.DialContext(t.Context(), "tcp", l.Addr().String())
		if err == nil {
			c.Close()
		}
		return time.Since(start), err
	}
	t.Run("at home", func(t *testing.T) {
		t.Setenv(route.Selected, "")
		if took, err := dial(t, 0); err == nil || took > time.Second {
			t.Errorf("%v after %v, want to have given up after half a second", err, took)
		}
	})
	t.Run("away", func(t *testing.T) {
		t.Setenv(route.Selected, "127.0.0.1")
		if took, err := dial(t, 200*time.Millisecond); err != nil {
			t.Errorf("gave up after %v: %v", took, err)
		}
	})
}
