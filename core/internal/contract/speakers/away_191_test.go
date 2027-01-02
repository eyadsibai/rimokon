//go:build linux || darwin

package speakers

import (
	"fmt"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/denonavr"
)

// An answer that comes too late from a speaker at home is waited for from one away from home (#191).
func TestAway_ALongWay(t *testing.T) {
	for _, tc := range []struct {
		kind string
		late time.Duration
		more string
		port func(t *testing.T, h *home) int
	}{
		{"sonos", 6500 * time.Millisecond, "", func(_ *testing.T, h *home) int { return h.sonos.Port() }},           // at home 5 s
		{"heos", 5500 * time.Millisecond, "pid = '77'\n", func(_ *testing.T, h *home) int { return h.heos.Port() }}, // 4 s
		{"musiccast", 5500 * time.Millisecond, "", func(_ *testing.T, h *home) int { return h.mc.Port() }},
		{"denon-avr", 2 * time.Second, "", func(t *testing.T, _ *home) int { // 0.75 s
			sim, err := denonavr.Start(denonavr.Options{})
			must(t, err)
			t.Cleanup(sim.Close)
			return sim.Port()
		}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			contract.HomeAndAway(t, func(t *testing.T, away bool) {
				h := newSpeakers(t)
				port := tc.port(t, h)
				far := contract.Far(t, loopback, port)
				h.ConfigTOML(speakerTable("den", tc.kind, far.Host, tc.more+fmt.Sprintf("port = %d", port)))
				if away {
					h.Away()
				}
				answer := h.Rimokon("-s", "den", "vol")
				answer.WantMatch(0, `.+\n`, "")
				far.Late(tc.late)
				if away {
					h.Rimokon("-s", "den", "vol").Want(0, answer.Out, "")
					return
				}
				contract.Within(t, tc.late, func() { h.Rimokon("-s", "den", "vol").WantMatch(1, "", `.+\n`) })
			})
		})
	}
}

// So it is when every device is asked at once, where each has 3 s at home.
func TestAway_EveryDevice(t *testing.T) {
	contract.HomeAndAway(t, func(t *testing.T, away bool) {
		h := newSpeakers(t)
		far := contract.Far(t, loopback, h.sonos.Port())
		h.ConfigTOML(speakerTable("den", "sonos", far.Host, fmt.Sprintf("port = %d", h.sonos.Port())))
		if away {
			h.Away()
		}
		far.Late(4 * time.Second)
		h.Rimokon("status", "--all", "--json").WantMatch(0, fmt.Sprintf(`(?s).*"reachable": ?%v.*`, away), "")
	})
}

// What a speaker is told goes straight to it: its volume works as at home, on any way to it.
func TestAway_Control(t *testing.T) {
	h := newSpeakers(t)
	h.ConfigTOML(speakerTable("den", "sonos", loopback, fmt.Sprintf("port = %d", h.sonos.Port())))
	h.Away()
	h.Rimokon("-s", "den", "vol", "30").Want(0, "", "")
	h.Rimokon("-s", "den", "mute").Want(0, "", "")
	if s := h.sonos.State(); s.Volume != 30 || !s.Muted {
		t.Errorf("the speaker is at %d, muted: %v", s.Volume, s.Muted)
	}
}
