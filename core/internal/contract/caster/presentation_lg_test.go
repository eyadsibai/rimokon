//go:build linux || darwin

package caster

import (
	"path/filepath"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// presentingLG has as its TV an LG that loads each page as load says.
func presentingLG(t *testing.T, load lg.Load) (*fixture, *lg.Sim) {
	t.Helper()
	f := bareFixture(t)
	f.realMediaTools("ffmpeg", "ffprobe")
	sim, err := lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...), DLNA: true, LoadTransition: load})
	must(t, err)
	t.Cleanup(func() { must(t, sim.Close()) })
	f.configure(tvConfig{"living", "lg", sim.Host()})
	t.Cleanup(f.end)
	return f, sim
}

// An LG writes over a video that it has no sound for it, which hides the foot of a page.
func TestPresentOnAnLGWithNothingWrittenOverIt(t *testing.T) {
	f, sim := presentingLG(t, lg.Load{})
	p := f.Start("present", "living", filepath.Dir(photoPages(t)[0].path))
	for i, page := range []string{"Page 1/2", "Page 2/2"} {
		if i > 0 {
			p.Write("next\n")
		}
		presentPage(t, f, p, page)
		f.Until("the page was fetched", func() bool { return len(sim.State().DLNA.Fetches) > i })
		if said := sim.State().DLNA.Notice; said != "" {
			t.Errorf("%s: the TV writes %q over it", page, said)
		}
	}
	p.Write("stop\n")
	r := p.Wait()
	r.Want(0, r.Out, "")
}
