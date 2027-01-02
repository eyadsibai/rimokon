package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/mqtt"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
	simlg "github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// scenesOff are scenes of Home Assistant's for an LG that's off in this way, by their names.
func scenesOff(t *testing.T, tv *simlg.Sim, off map[string]any, lines map[string]string) map[string]mqtt.Device {
	t.Helper()
	sandbox(t, fmt.Sprintf("[tv.den]\nkind='lg'\nhost='%s'\nmac='%s'\n[show.film]\nservice='Netflix'\nid='movie:5039'\n[show.news]\nservice='Plex'\nid='show/the-news'\n", tv.Host(), simlg.DefaultMAC))
	t.Setenv("RIMOKON_TEST_NO_WOL", "1") // a wake packet is made, not sent
	t.Cleanup(discover.NobodyThere())
	pairLG(t, "den", tv.Host())
	exports := []mqtt.Export{{Kind: "tv", Name: "den"}}
	for name, does := range lines {
		if err := os.WriteFile(filepath.Join(scenesDir(), name), []byte(does), 0o600); err != nil {
			t.Fatal(err)
		}
		exports = append(exports, mqtt.Export{Kind: "scene", Name: name, TV: "den"})
	}
	targets, err := mqttTargets(mqtt.Profile{Export: exports})
	if err != nil {
		t.Fatal(err)
	}
	scenes := map[string]mqtt.Device{}
	for _, target := range targets[1:] {
		scenes[target.Name] = target.Device
	}
	if err := tv.Set(off); err != nil {
		t.Fatal(err)
	}
	return scenes
}

// Only `on` turns a TV on while nobody is there. A show alone doesn't, and isn't opened unseen either.
func TestMQTTSceneWithAShowTurnsNoTVOn(t *testing.T) {
	for _, power := range []string{"Active Standby", "off"} {
		t.Run(power, func(t *testing.T) {
			tv := lgSim(t)
			scenes := scenesOff(t, tv, map[string]any{"power": power}, map[string]string{"film": "show film\n", "news": "show news\n"})
			for name, scene := range scenes {
				if err := scene.Set(t.Context(), "activate", "PRESS"); err == nil {
					t.Errorf("%s: went well", name)
				}
			}
			marks, err := filepath.Glob(filepath.Join(config.StateDir(), "lg-wake-*"))
			if s := tv.State(); err != nil || len(marks) != 0 || s.Power != power || len(s.Launches) != 0 {
				t.Errorf("woken: %q (%v), power %q, opened %+v", marks, err, s.Power, s.Launches)
			}
		})
	}
}

// `on`, `wait-tv 40` and the show: an LG in standby answers wait-tv at once, while it's still turning on. The show
// waits for it then.
func TestMQTTSceneWithAShowWaitsForATVThatTurnsOn(t *testing.T) {
	for _, show := range []struct{ name, app string }{{"film", "netflix"}, {"news", "cdp-30"}} {
		t.Run(show.name, func(t *testing.T) {
			tv := lgSim(t)
			// (`on` asks first, for a screen that's off)
			scenes := scenesOff(t, tv, map[string]any{"power": "Active Standby", "wakes_after": 2},
				map[string]string{"evening": "on\nwait-tv 40\nshow " + show.name + "\n"})
			if err := scenes["evening"].Set(t.Context(), "activate", "PRESS"); err != nil {
				t.Error(err)
			}
			if l := tv.State().Launches; len(l) != 1 || l[0].ID != show.app || l[0].Power != "" {
				t.Errorf("opened %+v, want just %s, on the TV that's on", l, show.app)
			}
		})
	}
}
