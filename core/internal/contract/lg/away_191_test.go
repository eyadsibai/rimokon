//go:build linux || darwin

package lg

import "testing"

// A TV away from home (#191) is asked first: it may be on. A wake packet only reaches the TVs of this
// computer's own network, so none goes, and the way out is said instead.
const relay = `lgtv: .*a wake packet only works on the TV's own network\. .*wake_relay.*using-beam\.md#turn-a-tv-on-from-away\n`

func TestAway_On(t *testing.T) {
	for _, mac := range []string{"", "mac = '" + mac + "'"} { // one set up away from home has none saved
		t.Run(mac, func(t *testing.T) {
			h := newTV(t)
			h.Away(mac)
			h.Beam("on").Want(0, "already on\n", "")
			h.sim.Set(to{"power": "Screen Off"})
			h.Beam("on").Want(0, lit, "")
			h.wantPower("Active")
			for _, power := range []string{"Active Standby", "off"} {
				h.sim.Set(to{"power": power})
				h.Beam("on").WantMatch(1, "", relay)
				h.wantPower(power)
			}
		})
	}
}

// Nor does one go with what else turns a TV on, which then doesn't say that it does.
func TestAway_WhatElseTurnsATVOn(t *testing.T) {
	h := newTV(t)
	h.Away("mac = '" + mac + "'")
	h.sim.Set(to{"power": "off"})
	h.Beam("youtube", "dQw4w9WgXcQ").WantMatch(1, "", relay)
	h.Beam("notify", "--wake", "hello").WantMatch(3, "", relay)
}
