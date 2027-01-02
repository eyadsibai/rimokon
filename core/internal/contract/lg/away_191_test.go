//go:build linux || darwin

package lg

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// A TV away from home (#191) is asked first: it may be on. A wake packet only reaches the TVs of this
// computer's own network, so none goes, and the way out is said instead. That holds with a wake_relay too, which only
// "on" asks.
const relay = `\w+: .*a wake packet only works on the TV's own network\. rimokon on can .*, once .* is wake_relay .*using-beam\.md#turn-a-tv-on-from-away\n`

func TestAway_On(t *testing.T) {
	for _, mac := range []string{"", "mac = '" + mac + "'"} { // one set up away from home has none saved
		t.Run(mac, func(t *testing.T) {
			h := newTV(t)
			h.Away(mac)
			h.Rimokon("on").Want(0, "already on\n", "")
			h.sim.Set(to{"power": "Screen Off"})
			h.Rimokon("on").Want(0, lit, "")
			h.wantPower("Active")
			for _, power := range []string{"Active Standby", "off"} {
				h.sim.Set(to{"power": power})
				h.Rimokon("on").WantMatch(1, "", relay)
				h.wantPower(power)
			}
		})
	}
}

// At home a key that the TV hasn't seen for a week isn't tried, as the packet goes anyway. From away there's nothing else
// to try, and who asks is often somebody who left home a week ago.
func TestAway_OnWithAKeyNotUsedForAWeek(t *testing.T) {
	h := newTV(t)
	h.Away()
	unused := func() {
		ago := time.Now().Add(-10 * 24 * time.Hour)
		must(t, os.Chtimes(h.Path(key), ago, ago))
	}
	unused()
	h.Rimokon("on").Want(0, "already on\n", "")
	h.sim.Set(to{"power": "Screen Off"})
	unused()
	h.Rimokon("on").Want(0, lit, "")
	h.wantPower("Active")
}

// A TV that was never paired isn't asked, nor is one that has refused the key: it would show its question, and nobody is
// there.
func TestAway_OnWithoutAKeyAsksNothing(t *testing.T) {
	for name, first := range map[string]func(h *home){
		"no key": func(h *home) { must(h.t, os.Remove(h.Path(key))) },
		"refused": func(h *home) {
			h.sim.Set(to{"forget": true})
			h.Rimokon("on").WantMatch(1, "", relay) // it asks this once, as it's shown the key
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newTV(t)
			h.Away()
			first(h)
			before := h.state()
			h.Rimokon("on").WantMatch(1, "", relay)
			if s := h.state(); s.Registrations != before.Registrations || s.Prompts != before.Prompts {
				t.Errorf("it was asked: %+v, before %+v", s, before)
			}
		})
	}
}

// Nor does one go with what else turns a TV on, which then doesn't say that it does.
func TestAway_WhatElseTurnsATVOn(t *testing.T) {
	h := newTV(t)
	h.Away("mac = '"+mac+"'", "wake_relay = 'home-box'")
	h.sim.Set(to{"power": "off"})
	h.Rimokon("youtube", "dQw4w9WgXcQ").WantMatch(1, "", relay)
	h.Rimokon("notify", "--wake", "hello").WantMatch(3, "", relay)
}

// An activity turns the TV on as its scene does: by the computer at home. Then it goes on with the rest from here.
func TestAway_AnActivityAsksTheRelay(t *testing.T) {
	h := newTV(t)
	h.Stub("ssh", `echo "$*" >>"$HOME/ssh-runs"`)
	h.Away("wake_relay = 'home-box'")
	must(t, os.MkdirAll(h.Path(scenes), 0o700))
	h.File(scenes+"/film", "tv on\nwait-tv 20\nvol 20\n", 0o600)
	h.sim.Set(to{"power": "off"})
	p := h.start("activity", "film")
	h.Until("the relay to be asked", func() bool {
		_, err := os.Stat(h.Path("ssh-runs"))
		return err == nil || p.Ended()
	})
	h.sim.Set(to{"power": "Active"})
	p.Wait().WantMatch(0, `wake requested through the home relay\n(?s:.*)`, "")
	if runs := h.read("ssh-runs"); !strings.HasSuffix(runs, "-- home-box rimokon -t '=living' on\n") || strings.Count(runs, "\n") != 1 {
		t.Errorf("ssh ran with %q", runs)
	}
	h.wantVolume(20, false)
}

// A TV asks on its own screen whether to let this computer in, and nobody here sees that.
func TestAway_Pair(t *testing.T) {
	h := newTV(t)
	h.Away()
	h.Rimokon("pair").Want(0, "paired.\n", contract.SomebodyThere+prompt)
}

// An answer that comes too late from a TV at home is waited for from one that isn't.
func TestAway_ALongWay(t *testing.T) {
	for _, tc := range []struct {
		name       string
		late       time.Duration
		args       []string
		home, away func(r *contract.Result)
	}{
		{"on", 3500 * time.Millisecond, []string{"on"}, // at home 2 s, and then the packet goes
			func(r *contract.Result) { r.Want(0, woken, "") },
			func(r *contract.Result) { r.Want(0, "already on\n", "") }},
		{"notify", 6500 * time.Millisecond, []string{"-t", "living", "notify", "--stdin"}, // at home 5 s
			func(r *contract.Result) { r.WantMatch(3, "", `\w+: .*, so the message wasn't shown\. .*\n`) },
			func(r *contract.Result) { r.Want(0, "", "") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			contract.HomeAndAway(t, func(t *testing.T, away bool) {
				h := newTV(t)
				far := contract.Far(t, h.host, lg.Ports...)
				h.tvs("living", tvSettings("living", "lg", far.Host, "mac = '"+mac+"'"))
				if away {
					h.Away()
				}
				h.Rimokon("vol").Want(0, "12\n", "") // it takes the key there too
				far.Late(tc.late)
				run := func() *contract.Result { return h.with(noWOL).input("hello").Rimokon(tc.args...) }
				if away {
					tc.away(run())
					return
				}
				contract.Within(t, tc.late, func() { tc.home(run()) })
			})
		})
	}
}

// What goes straight to the TV works as at home: keys, its volume and its apps. YouTube plays in the TV's own app.
func TestAway_Control(t *testing.T) {
	h := newTV(t)
	h.Away()
	h.Rimokon("key", "up").Want(0, "", "")
	h.Rimokon("vol", "20").Want(0, "", "")
	h.wantVolume(20, false)
	h.Rimokon("app", "netflix").Want(0, "launched Netflix\n", "")
	h.baseWantApp("netflix")
	h.Rimokon("open", "https://films.example/").Want(0, "", "")
	h.baseWantApp(baseBrowser)
	h.baseStopAfterDIALScreen(h.with(noWOL).start("youtube", baseYTVideo))
	h.baseWantApp(baseYouTube)
}
