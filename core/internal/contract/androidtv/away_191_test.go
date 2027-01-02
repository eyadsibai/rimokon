//go:build linux || darwin

package androidtv

import "testing"

// A TV away from home (#191) is asked first: in standby it takes the power key. A wake packet only reaches
// the TVs of this computer's own network, so none goes, and the way out is said instead.
func TestAway_On(t *testing.T) {
	for saved, l := range map[string]line{"a MAC saved": {}, "none": {noMAC: true}} { // (as on one set up away from home)
		t.Run(saved, func(t *testing.T) {
			h := newTV(t)
			h.tv(l)
			h.Away()
			h.Beam("on").Want(0, "on\n", "")
			h.wantKeys()
			h.sim.Set(to{"power": "standby"})
			h.Beam("on").Want(0, "on\n", "")
			h.wantKeys("POWER")
			h.sim.Close()
			h.Beam("on").WantMatch(1, "", `androidtv: .*a wake packet only works on the TV's own network\. .*wake_relay.*using-beam\.md#turn-a-tv-on-from-away\n`)
		})
	}
}
