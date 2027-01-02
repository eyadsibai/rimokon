//go:build linux || darwin

package roku

import (
	"fmt"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// A Roku TV away from home (#191) is asked first: in standby it may still listen. A wake packet only
// reaches the TVs of this computer's own network, so none goes, and the way out is said instead.
func TestAway_On(t *testing.T) {
	for saved, mac := range map[string]string{"a MAC saved": "mac = '02:00:00:00:00:40'", "none": ""} {
		t.Run(saved, func(t *testing.T) {
			h := newTV(t)
			h.Away(mac)
			h.set(map[string]any{"power": "DisplayOff"})
			h.Run("rimokon", "on").Want(0, "asked the TV to turn on\n", "")
			if h.sim.State().Power != "PowerOn" {
				t.Error("it's still off")
			}
			h.sim.Close()
			h.Run("rimokon", "on").WantMatch(1, "", `\w+: .*a wake packet only works on the TV's own network\. .*wake_relay.*using-beam\.md#turn-a-tv-on-from-away\n`)
		})
	}
}

// An answer that comes too late from a Roku at home, which has 4 s, is waited for from one that isn't.
func TestAway_ALongWay(t *testing.T) {
	const late = 5500 * time.Millisecond
	contract.HomeAndAway(t, func(t *testing.T, away bool) {
		h := newTV(t)
		far := contract.Far(t, h.sim.Host(), h.sim.Port())
		h.ConfigTOML(fmt.Sprintf("default = 'living'\n[tv.living]\nkind = 'roku'\nhost = '%s'\napi_port = %d\n", far.Host, h.sim.Port()))
		if away {
			h.Away()
		}
		answer := h.Run("rimokon", "tv", "status")
		far.Late(late)
		if away {
			h.Run("rimokon", "tv", "status").Want(0, answer.Out, "")
			return
		}
		contract.Within(t, late, func() {
			h.Run("rimokon", "tv", "status").Want(1, "", "rimokon: the Roku at "+far.Host+" didn't answer\n")
		})
	})
}
