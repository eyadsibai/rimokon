package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/mqtt"
	"github.com/eyadsibai/rimokon/core/internal/schedule"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	simlg "github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// A schedule and a dashboard (MQTT) act by themselves, without ever looking for a TV. They go where it's remembered
// to be beside a config that can't be changed (#187), and one that was made before the TV moved stays good.
func TestWhatActsByItselfGoesToARememberedAddress(t *testing.T) {
	const old = "127.0.0.80"
	conf := func(host string) string {
		return "[tv.den]\nkind = 'lg'\nhost = '" + host + "'\nmac = '" + simlg.DefaultMAC + "'\n"
	}
	sim, err := simlg.Start(simlg.Options{Host: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	defer sim.Close()
	home, _ := sleepHome(t, conf(sim.Host()))
	pairLG(t, "den", sim.Host())
	rewrite(t, home, conf(old))
	before, err := config.Settings()
	if err != nil {
		t.Fatal(err)
	}
	plan, err := compileSchedule(before, schedule.Selection{}, strings.Fields("-t =den mute"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(config.ConfigFile(), 0o400); err != nil {
		t.Fatal(err)
	}
	if config.ConfigWritable() {
		t.Skip("root writes what's read-only")
	}
	if moved, err := config.MoveTV("lg", "den", old, sim.Host()); !moved || err != nil {
		t.Fatalf("%v, %v", moved, err)
	}
	if err := runSchedulePlan(t.Context(), plan); err != nil || !sim.State().Muted {
		t.Errorf("the schedule: %v; the TV is at %+v", err, sim.State())
	}
	d := exported(t, mqtt.Export{Kind: "tv", Name: "den"})[0].Device
	if err := d.Set(t.Context(), "mute", "OFF"); err != nil || sim.State().Muted {
		t.Errorf("the dashboard: %v; the TV is at %+v", err, sim.State())
	}
}
