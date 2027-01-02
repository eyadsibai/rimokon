//go:build linux || darwin

package samsung

import "testing"

// A TV away from home (#191) is asked first: it may be on. A wake packet only reaches the TVs of this
// computer's own network, so none goes, and the way out is said instead.
func TestAway_On(t *testing.T) {
	const relay = `samsungtv: .*a wake packet only works on the TV's own network\. .*wake_relay.*using-beam\.md#turn-a-tv-on-from-away\n`
	for _, saved := range []bool{true, false} {
		t.Run(map[bool]string{true: "a MAC saved", false: "none"}[saved], func(t *testing.T) {
			h := newTV(t)
			if !saved { // as on one set up away from home
				h.noMAC()
			}
			h.Away()
			h.Beam("on").Want(0, "already on\n", "")
			h.sim.Set(to{"power": "standby"})
			h.Beam("on").WantMatch(1, "", relay)
			h.sim.Close()
			h.Beam("on").WantMatch(1, "", relay)
		})
	}
}
