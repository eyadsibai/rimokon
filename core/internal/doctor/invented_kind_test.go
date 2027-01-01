package doctor

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// What doctor says of a kind that only this test knows: a new driver gets every check from what
// it says of itself, and doctor names no kind for it (#848).
func TestDoctorChecksAKindItHasNeverHeardOf(t *testing.T) {
	device.Register("hologram", device.Kind{Name: "Hologram", Remote: true, WakeOnLAN: true, Ports: []int{4321}, PortFields: []string{"api_port"}, Key: "hologram-key"})
	device.RegisterSpeaker("boombox", device.SpeakerKind{Label: "Boombox", Port: 4444})
	const at = "192.0.2.10"
	tv, speaker := "[tv.box]\nkind = 'hologram'\nhost = '"+at+"'\n", "[speaker.box]\nkind = 'boombox'\nhost = '"+at+"'\n"
	for _, c := range []struct {
		what, conf string
		open       string
		want       []string
	}{
		{"a TV that's on and not paired", tv, "4321", []string{"✗ paired: no pairing key saved on this computer", "! can be woken: no MAC address saved"}},
		{"a TV that's silent", tv, "", []string{"answers: "}},
		{"a TV on a port of its own", tv + "api_port = 7000\n", "7000", []string{"✓ answers: " + at + " accepts a TCP connection"}},
		{"a TV without an address", "[tv.box]\nkind = 'hologram'\n", "", []string{"✗ box: no address"}},
		{"a speaker that's on", speaker, "4444", []string{"✓ answers: " + at + " (Boombox)"}},
		{"a speaker that's silent", speaker, "", []string{"answers: "}},
		{"a speaker on a port of its own", speaker + "port = 7000\n", "7000", []string{"✓ answers: " + at + " (Boombox)"}},
		{"a speaker without an address", "[speaker.box]\nkind = 'boombox'\n", "", []string{"✗ speaker box: no address"}},
	} {
		t.Run(c.what, func(t *testing.T) {
			l := newLab(t, c.conf)
			l.services()
			if c.open != "" {
				l.open[at+":"+c.open] = true
			}
			var said strings.Builder
			for _, check := range l.Run(context.Background()).Checks {
				said.WriteString(strings.ReplaceAll(check.Line(), os.Getenv("HOME"), "<home>") + "\n")
			}
			for _, want := range c.want {
				if !strings.Contains(said.String(), want) {
					t.Errorf("doctor doesn't say %q:\n%s", want, said.String())
				}
			}
			if strings.Contains(said.String(), "unknown kind") {
				t.Errorf("doctor doesn't know the kind:\n%s", said.String())
			}
		})
	}
}
