//go:build linux || darwin

package caster

import (
	"slices"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// A pause while the video is still starting is kept, and the TV told of it once, when it plays (#684). For
// 4 s after a pause the caster doesn't believe a TV that says it plays (graceSeek), so what status says
// counts once it has looked at the TV after that. A resume before it plays takes the pause back: that's
// internal/caster's TestAPauseBeforeItPlays.
func TestPauseWhileItStarts(t *testing.T) {
	check := func(t *testing.T, f *fixture, plays func(), actions func() []string) {
		t.Helper()
		f.ok("play", f.video("a.mp4", nil, nil))
		f.until(object{"state": "starting"})
		f.ok("pause")
		if st := f.status(); st["state"] != "starting" {
			t.Fatalf("it's to be asked while it starts: %v", st)
		}
		if slices.Contains(actions(), "Pause") {
			t.Error("the TV was told to pause before it played")
		}
		plays()
		f.until(object{"state": "paused"})
		looks := func() int { return count(actions(), "GetTransportInfo") } // one a second
		before := looks()
		f.Until("six more looks at the TV", func() bool { return looks() >= before+6 })
		equal(t, f.status()["state"], "paused")
		equal(t, count(actions(), "Pause"), 1)
		f.ok("resume")
		f.until(object{"state": "playing"})
	}
	t.Run("dlna", func(t *testing.T) {
		atOnce(t)
		f := newFixture(t)
		f.tv.SaysLoading("TRANSITIONING")
		check(t, f, func() { f.tv.SaysLoading("") }, func() []string { return f.tv.State().Actions })
	})
	t.Run("lg", func(t *testing.T) {
		atOnce(t)
		f := bareFixture(t)
		sim, err := lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...), DLNA: true, LoadTransition: lg.RealLoad().Scaled(0.5)})
		must(t, err)
		t.Cleanup(func() { must(t, sim.Close()) })
		f.configure(tvConfig{"living", "lg", sim.Host()})
		t.Cleanup(f.end)
		check(t, f, func() {}, func() []string { return sim.State().DLNA.Actions })
	})
}
