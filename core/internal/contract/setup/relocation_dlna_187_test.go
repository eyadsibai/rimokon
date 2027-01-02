//go:build linux || darwin

package setup

import (
	"fmt"
	"slices"
	"testing"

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
		r := h.lab.Beam(h.With("BEAM_NO_DISCOVERY="), []contract.Device{now}, k.says("vol", "30")...)
		want(t, r, 0, k.said("30"), "")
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
		r := h.lab.Beam(h.With("BEAM_NO_DISCOVERY="), []contract.Device{speaker}, k.says(words...)...)
		if r.Code != 1 || r.Out != "" || r.Err != k.gone() || h.conf() != before {
			t.Errorf("%q: exit %d, %q, %q; the config is %q", words, r.Code, r.Out, r.Err, h.conf())
		}
		if heard := r.Heard[knownOld].HTTP; !slices.Equal(heard, []string{path}) {
			t.Errorf("%q: it was asked for %q", words, heard)
		}
	}
}
