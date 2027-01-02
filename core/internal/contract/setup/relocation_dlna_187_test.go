//go:build linux || darwin

package setup

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// theDLNATV is the kind among those that aren't paired.
func theDLNATV() knownKind {
	return knownKinds[slices.IndexFunc(knownKinds, func(k knownKind) bool { return k.kind == "dlna" })]
}

// Its player may have another port after a restart. The TV is where it was all the same, and nothing is
// searched for.
func TestRelocation187ADLNATVThatRestarted(t *testing.T) {
	k := theDLNATV()
	h, before := knownHome(t, k, "")
	h.macs(knownOld, knownMAC)
	for _, port := range []int{dlnaPort + 1, dlnaPort + 2} {
		now := k.device(knownOld, k.id)
		now.Run, now.SSDP = append(now.Run, fmt.Sprintf("port=%d", port)), dlnaTV(knownOld, port)
		r := h.lab.Rimokon(h.With("RIMOKON_NO_DISCOVERY="), []contract.Device{now}, k.says("vol", "30")...)
		want(t, r, 0, "", "")
		if how := k.searched(r.Heard[knownOld]); len(how) != 0 || h.conf() != before {
			t.Errorf("at port %d: a search by %q, and the config is %q", port, how, h.conf())
		}
	}
}

// A speaker at the TV's address has a player too, in one of the devices of its description, as a Sonos does. It
// isn't the TV, and its volume stays as it is.
func TestRelocation187ASpeakerAtADLNATVsAddress(t *testing.T) {
	k := theDLNATV()
	h, before := knownHome(t, k, "")
	const path = "/xml/device_description.xml"
	service := func(st string) string {
		return "<service><serviceType>" + st + "</serviceType><controlURL>/control</controlURL></service>"
	}
	speaker := contract.Device{IP: knownOld, HTTPPort: 1400, Pages: map[string]contract.Page{path: {Body: "<root><device>" +
		"<deviceType>urn:schemas-upnp-org:device:ZonePlayer:1</deviceType><UDN>uuid:RINCON_020000000052</UDN><serviceList/><deviceList><device>" +
		"<deviceType>" + renderer + "</deviceType><UDN>uuid:RINCON_020000000052_MR</UDN><serviceList>" + service(volumes) + service(player) +
		"</serviceList></device></deviceList></device></root>"}}}
	for _, st := range []string{renderer, player, volumes} {
		speaker.SSDP = append(speaker.SSDP, contract.SSDP{ST: st, Location: "http://" + knownOld + ":1400" + path})
	}
	for _, words := range [][]string{{"vol", "30"}, {"mute"}, {"tv", "status"}} {
		r := h.lab.Rimokon(h.With("RIMOKON_NO_DISCOVERY="), []contract.Device{speaker}, k.says(words...)...)
		if r.Code != 1 || r.Out != "" || r.Err != k.gone() || h.conf() != before {
			t.Errorf("%q: exit %d, %q, %q; the config is %q", words, r.Code, r.Out, r.Err, h.conf())
		}
		if heard := r.Heard[knownOld].HTTP; !slices.Equal(heard, []string{path}) {
			t.Errorf("%q: it was asked for %q", words, heard)
		}
	}
}

// slowAt is a DLNA TV with this id that takes longer than a second to answer a search, as it may. Its player is at a
// port where none was before.
func (k knownKind) slowAt(ip, id string) contract.Device {
	d := k.device(ip, id)
	d.Run, d.SSDP, d.Late = append(d.Run, fmt.Sprintf("port=%d", dlnaPort+3)), dlnaTV(ip, dlnaPort+3), 1300*time.Millisecond
	return d
}

// Another TV that takes its time to say who it is gets no command either, and a status shows nothing of it.
func TestRelocation187ASlowTVAtADLNATVsAddress(t *testing.T) {
	k := theDLNATV()
	h, before := knownHome(t, k, "")
	for _, words := range [][]string{{"vol", "30"}, {"tv", "status"}} {
		r := h.lab.Rimokon(h.With("RIMOKON_NO_DISCOVERY="), []contract.Device{k.slowAt(knownOld, k.other)}, k.says(words...)...)
		if r.Code != 1 || r.Out != "" || r.Err != k.gone() || h.conf() != before {
			t.Errorf("%q: exit %d, %q, %q; the config is %q", words, r.Code, r.Out, r.Err, h.conf())
		}
	}
}

// One that takes its time and has moved says where its description is in its answer to the search. It isn't asked for
// that again, which would take it as long once more.
func TestRelocation187ASlowDLNATVThatMoved(t *testing.T) {
	k := theDLNATV()
	h, _ := knownHome(t, k, "")
	r := h.lab.Rimokon(h.With("RIMOKON_NO_DISCOVERY="), []contract.Device{k.slowAt(knownNew, k.id)}, k.says("vol", "30")...)
	want(t, r, 0, "", "")
	if h.conf() != k.conf(knownNew) {
		t.Errorf("the config is %q", h.conf())
	}
}

// A TV that takes its time is learnt by the first command all the same, and by setup.
func TestRelocation187ASlowDLNATVIsLearnt(t *testing.T) {
	k := theDLNATV()
	for _, how := range []string{"a command", "setup"} {
		t.Run(how, func(t *testing.T) {
			h := newHome(t)
			h.macs(knownOld, knownMAC)
			slow := []contract.Device{k.slowAt(knownOld, k.id)}
			if how == "setup" {
				ended(t, h.setup(slow, nil))
			} else {
				h.write(k.conf(knownOld))
				want(t, h.lab.Rimokon(h.With("RIMOKON_NO_DISCOVERY="), slow, k.says("vol", "10")...), 0, "", "")
			}
			known, _ := filepath.Glob(h.Path("state/*/known/dlna.*.json"))
			if len(known) != 1 {
				t.Fatalf("it isn't known; the config is %q", h.conf())
			}
			if who, _ := os.ReadFile(known[0]); !strings.Contains(string(who), k.id) || !strings.Contains(string(who), knownMAC) {
				t.Errorf("known as %s", who)
			}
		})
	}
}
