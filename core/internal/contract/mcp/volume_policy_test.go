//go:build linux || darwin

package mcp

import (
	"os"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

func TestVolumePolicyMCP(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	sim := realLG(t, f, "living")
	f.ConfigTOML("default='living'\n[tv.living]\nkind='lg'\nhost='" + sim.Host() + "'\n" + `
[volume_limits]
timezone="UTC"
[volume_limits.tv.living]
quiet_hours=[{from="00:00",to="12:00",max=25},{from="12:00",to="00:00",max=25}]
`)
	c := f.launch(f.Home)
	r := c.call("volume", object{"action": "set", "level": 40})
	same(t, r["isError"], true)
	if !strings.Contains(content(t, r), "volume limit is 25 right now") {
		t.Fatalf("missing refusal: %s", content(t, r))
	}
	var state lg.State
	sim.State(&state)
	same(t, state.Volume, 12)
	c.ok("volume", object{"action": "set", "level": 25})
	sim.State(&state)
	same(t, state.Volume, 25)
}

// An agent can't see the TV or hear it, so it's told too that an app opened without its startup volume (#789).
func TestAnAgentHearsThatAStartupVolumeWasntSet(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	sim := realLG(t, f, "living")
	f.ConfigTOML("default='living'\n[tv.living]\nkind='lg'\nhost='" + sim.Host() + "'\n[volume_limits]\ntimezone='UTC'\n[volume_limits.tv.living]\napp_startup={netflix=20}\n")
	must(t, os.MkdirAll(f.Path("config/rimokon/scenes"), 0o700))
	f.File("config/rimokon/scenes/evening", "app Netflix\n", 0o600)
	c := f.launch(f.Home)
	sim.Set(object{"errors": object{"ssap://audio/setVolume": "401 denied"}})
	const line = "warning: opened Netflix, but couldn't set its startup volume (20): "
	for name, args := range map[string]object{"open_app": {"app": "netflix"}, "run_scene": {"name": "evening"}} {
		if said := c.ok(name, args); !strings.Contains(said, "launched Netflix\n") || !strings.Contains(said, line) {
			t.Errorf("%s: %q", name, said)
		}
	}
	var state lg.State
	sim.State(&state)
	same(t, state.Volume, 12)
	sim.Set(object{"errors": object{}})
	same(t, c.ok("open_app", object{"app": "netflix"}), "launched Netflix")
}
