//go:build linux || darwin

package roku

import "testing"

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
			h.Run("rimokon", "on").WantMatch(1, "", `rimokon: .*a wake packet only works on the TV's own network\. .*wake_relay.*using-beam\.md#turn-a-tv-on-from-away\n`)
		})
	}
}
