//go:build linux || darwin

package web

import (
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

func TestVolumePolicyWeb(t *testing.T) {
	w := newRemote(t)
	sim := contract.NewSim(t, func() (contract.Simulator, error) {
		return lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...)})
	})
	w.ConfigTOML("default='living'\n[tv.living]\nkind='lg'\nhost='" + sim.Host() + "'\n" + `
[volume_limits]
timezone="UTC"
[volume_limits.tv.living]
quiet_hours=[{from="00:00",to="12:00",max=25},{from="12:00",to="00:00",max=25}]
`)
	// Pair in this scratch home before the browser sends commands.
	w.Rimokon("vol").Want(0, "12\n", "Accept the pairing prompt on the TV...\n")
	sim.Set(map[string]any{"volume": 25})
	w.start(startWeb{})
	w.refused("volume", object{"step": "5dB"})
	r := w.api("volume", object{"step": "up"})
	equals(t, r["ok"], false)
	if !strings.Contains(r["error"].(string), "volume limit is 25 right now") {
		t.Fatalf("missing refusal: %v", r)
	}
	var state lg.State
	sim.State(&state)
	equals(t, state.Volume, 25)
	w.accepted("volume", object{"step": "down"})
	sim.State(&state)
	equals(t, state.Volume, 24)
}

// An app that opens without its startup volume: the page gets the line too, by whatever button it was opened (#789).
// The volume stays as it was.
func TestThePageSaysThatAStartupVolumeWasntSet(t *testing.T) {
	w := newRemote(t)
	sim := contract.NewSim(t, func() (contract.Simulator, error) {
		return lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...)})
	})
	w.ConfigTOML("default='living'\n[tv.living]\nkind='lg'\nhost='" + sim.Host() + "'\n" + `
[show.film]
service="Netflix"
id="movie:111"
[volume_limits]
timezone="UTC"
[volume_limits.tv.living]
app_startup={netflix=20,amazon=20}
`)
	w.Rimokon("vol").Want(0, "12\n", "Accept the pairing prompt on the TV...\n")
	w.scene("evening")
	w.File("config/rimokon/scenes/evening", "app Netflix\napp prime\n", 0o600)
	w.Install("cast")
	w.Stub("tv-screen", "exit 1")
	w.start(startWeb{})
	w.statusWithApps()
	for _, tc := range []struct {
		action string
		body   object
		said   int // how many apps it opens
	}{{"app", object{"app": "netflix"}, 1}, {"show", object{"name": "film", "tv": "living"}, 1}, {"scene", object{"name": "evening"}, 2}} {
		sim.Set(map[string]any{"volume": 12, "errors": map[string]any{"ssap://audio/setVolume": "401 denied"}})
		said, _ := w.accepted(tc.action, tc.body)["data"].(string)
		equals(t, strings.Count(said, ", but couldn't set its startup volume (20): "), tc.said)
		contains(t, said, "opened Netflix, but")
		var state lg.State
		sim.State(&state)
		equals(t, state.Volume, 12)
		// Once it can be set there's nothing to say, but a show's own words
		sim.Set(map[string]any{"errors": map[string]any{}})
		quiet := w.accepted(tc.action, tc.body)["data"]
		if words, _ := quiet.(string); tc.action != "show" && quiet != nil || strings.Contains(words, "couldn't") {
			t.Errorf("%s: %v", tc.action, quiet)
		}
		sim.State(&state)
		equals(t, state.Volume, 20)
	}
}
