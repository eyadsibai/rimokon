//go:build linux || darwin

package androidtv

import (
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
)

// A TV away from home (#191) is asked first: in standby it takes the power key. A wake packet only reaches
// the TVs of this computer's own network, so none goes, and the way out is said instead.
func TestAway_On(t *testing.T) {
	for saved, l := range map[string]line{"a MAC saved": {}, "none": {noMAC: true}} { // (as on one set up away from home)
		t.Run(saved, func(t *testing.T) {
			h := newTV(t)
			h.tv(l)
			h.Away()
			h.Rimokon("on").Want(0, "on\n", "")
			h.wantKeys()
			h.sim.Set(to{"power": "standby"})
			h.Rimokon("on").Want(0, "on\n", "")
			h.wantKeys("POWER")
			h.sim.Close()
			h.Rimokon("on").WantMatch(1, "", `\w+: .*a wake packet only works on the TV's own network\. .*wake_relay.*using-beam\.md#turn-a-tv-on-from-away\n`)
		})
	}
}

// The code is on the TV's screen, and nobody here sees it.
func TestAway_Pair(t *testing.T) {
	h := newPairedTV(t, atvremote.Options{})
	h.sim.Set(to{"clear": true})
	h.Away()
	h.pair(nil, nil, "pair").Want(0, prompt+"paired.\n", contract.SomebodyThere)
}

// An answer that comes too late from a TV at home, which has 4 s for a status, is waited for from one that
// isn't.
func TestAway_ALongWay(t *testing.T) {
	const late = 5500 * time.Millisecond
	contract.HomeAndAway(t, func(t *testing.T, away bool) {
		h := newTV(t)
		tv := h.sim.Simulator.(*atvremote.Sim)
		far := contract.Far(t, h.host, tv.APIPort(), tv.PairPort())
		h.tv(line{host: far.Host})
		if away {
			h.Away()
		}
		const reachable = `(?s).*"reachable": true,.*`
		h.Rimokon("status", "--json").WantMatch(0, reachable, "")
		far.Late(late)
		if away {
			h.Rimokon("status", "--json").WantMatch(0, reachable, "")
			return
		}
		contract.Within(t, late, func() { h.Rimokon("status", "--json").WantMatch(0, `(?s).*"reachable": false,.*`, "") })
	})
}

// Another device may have the TV's address by now. What goes there by another way than the remote's, as adb does, asks
// first which one it is. A device at home has 2 s to say that, and one away longer.
func TestAway_AnotherAtItsAddress(t *testing.T) {
	contract.HomeAndAway(t, func(t *testing.T, away bool) {
		h := newTV(t)
		tv := h.sim.Simulator.(*atvremote.Sim)
		far := contract.Far(t, h.host, tv.APIPort(), tv.PairPort())
		h.tv(line{host: far.Host})
		h.Rimokon("vol").Want(0, "25\n", "") // it learns the TV's key
		h.tv(line{host: far.Host, mac: otherMAC})
		if away {
			h.Away()
		}
		far.Late(3 * time.Second)
		if away {
			h.Rimokon("tv", "host").Want(1, "", strings.TrimSuffix(anotherDevice("living"), "\n")+
				". If its address has changed, Rimokon can't look for it away from home. Put the new address in config.toml, as its host.\n")
			return
		}
		h.Rimokon("tv", "host").Want(0, far.Host+"\n", "")
	})
}

// What goes straight to the TV works as at home: keys, its volume, an app, a page and YouTube. The TV has the web
// by itself.
func TestAway_Control(t *testing.T) {
	h := newTV(t)
	h.Away()
	h.Rimokon("key", "home").Want(0, "", "")
	h.Rimokon("vol", "up").Want(0, "", "")
	h.wantKeys("HOME", "VOLUME_UP")
	h.Rimokon("open", tokenLink).Want(0, "", "")
	h.Rimokon("youtube", "dQw4w9WgXcQ").Want(0, "", "")
	h.Rimokon("app", "netflix").Want(0, "", "")
	h.wantLaunches(tokenLink, "https://www.youtube.com/watch?v=dQw4w9WgXcQ", market+"com.netflix.ninja")
}
