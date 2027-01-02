//go:build linux || darwin

package samsung

import (
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

// A TV away from home (#191) is asked first: it may be on. A wake packet only reaches the TVs of this
// computer's own network, so none goes, and the way out is said instead.
func TestAway_On(t *testing.T) {
	const relay = `\w+: .*a wake packet only works on the TV's own network\. .*wake_relay.*using-beam\.md#turn-a-tv-on-from-away\n`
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

// A TV asks on its own screen whether to let this computer in, and nobody here sees that: at the address that's
// saved, and at one that's given.
func TestAway_Pair(t *testing.T) {
	h := newTV(t)
	h.Away()
	h.Beam("pair").Want(0, prompt+"paired.\n", contract.SomebodyThere)
	h.Beam("pair", h.host).WantMatch(0, `(?s).*\n`, contract.SomebodyThere)
}

// An answer that comes too late from a TV at home, which has 3 s, is waited for from one that isn't.
func TestAway_ALongWay(t *testing.T) {
	const late = 4500 * time.Millisecond
	contract.HomeAndAway(t, func(t *testing.T, away bool) {
		h := newTV(t)
		far := contract.Far(t, h.host, samsung.Ports...)
		h.tv(far.Host)
		if away {
			h.Away()
		}
		answer := h.Beam("tv", "status") // (its volume takes UDP, which doesn't go this way)
		answer.WantMatch(1, `(?s).*power:   on\n`, `(?s).*`)
		far.Late(late)
		if away {
			h.Beam("tv", "status").Want(answer.Code, answer.Out, answer.Err)
			return
		}
		contract.Within(t, late, func() { h.Beam("tv", "status").Want(1, "", notReachable(far.Host)) })
	})
}
