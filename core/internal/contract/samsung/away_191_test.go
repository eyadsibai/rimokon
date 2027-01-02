//go:build linux || darwin

package samsung

import (
	"strings"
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
			h.Rimokon("on").Want(0, "already on\n", "")
			h.sim.Set(to{"power": "standby"})
			h.Rimokon("on").WantMatch(1, "", relay)
			h.sim.Close()
			h.Rimokon("on").WantMatch(1, "", relay)
		})
	}
}

// At home a TV that doesn't answer is off. Away from home the way to it may be what's missing, so nothing is claimed.
func TestAway_Off(t *testing.T) {
	h := newTV(t)
	h.Away()
	h.sim.Set(to{"power": "standby"})
	h.Rimokon("off").Want(0, "already off\n", "")
	h.sim.Close()
	h.Rimokon("off").Want(1, "", strings.TrimSuffix(notReachable, "\n")+
		". If its address has changed, Rimokon can't look for it away from home. Put the new address in config.toml, as its host.\n")
}

// A TV asks on its own screen whether to let this computer in, and nobody here sees that: at the address that's
// saved, and at one that's given.
func TestAway_Pair(t *testing.T) {
	h := newTV(t)
	h.Away()
	h.Rimokon("pair").Want(0, prompt+"paired.\n", contract.SomebodyThere)
	h.Rimokon("pair", h.host).WantMatch(0, `(?s).*\n`, contract.SomebodyThere)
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
		answer := h.Rimokon("tv", "status")
		if away {
			far.Late(late)
			h.Rimokon("tv", "status").Want(answer.Code, answer.Out, answer.Err)
			return
		}
		answer.WantMatch(1, `(?s).*power:   on\n`, `(?s).*`)
		far.Late(late)
		contract.Within(t, late, func() { h.Rimokon("tv", "status").Want(1, "", notReachable) })
	})
}

// The TV says its volume over DLNA, once it has answered a search for that. A search is UDP, and its answer may not get
// back over a remote route (nor does it here). The TV is on all the same, and takes keys. At home it's this computer's
// firewall that drops the answer, which is said, as it can be mended.
func TestAway_WithoutItsVolume(t *testing.T) {
	contract.HomeAndAway(t, func(t *testing.T, away bool) {
		h := newTV(t)
		h.tv(contract.Far(t, h.host, samsung.Ports...).Host)
		if away {
			h.Away()
			h.Rimokon("status").WantMatch(0, `tv: .*\npower:   on\n`, "")
			h.Rimokon("status", "--json").WantMatch(0, `(?s).*"reachable": true,\n    "power": "on",.*"on": true,.*"volume": null,.*`, "")
			h.Rimokon("wait-tv", "5").WantMatch(0, `.*\n`, "")
			h.Rimokon("vol", "up").Want(0, "", "")
			h.Rimokon("vol", "20").WantMatch(1, "", `.*its answer may not get through the remote route\..*\n`)
			return
		}
		h.Rimokon("status").WantMatch(0, `tv: .*\npower:   on\n`, `(?s).*rimokon firewall\n`)
		h.Rimokon("status", "--json").WantMatch(0, `(?s).*"reachable": false,\n    "power": "on",.*`, "")
	})
}
