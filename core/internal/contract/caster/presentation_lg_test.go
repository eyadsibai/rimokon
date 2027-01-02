//go:build linux || darwin

package caster

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	dlnasim "github.com/eyadsibai/rimokon/core/internal/sim/dlna"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// presentingLG has as its TV an LG that loads each page as load says.
func presentingLG(t *testing.T, load lg.Load) (*fixture, *lg.Sim) {
	t.Helper()
	f := bareFixture(t)
	f.realMediaTools("ffmpeg", "ffprobe")
	sim, err := lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...), DLNA: true, LoadTransition: load, Saver: 2 * time.Second})
	must(t, err)
	t.Cleanup(func() { must(t, sim.Close()) })
	f.configure(tvConfig{"living", "lg", sim.Host()})
	t.Cleanup(f.end)
	return f, sim
}

// A real LG refused a page just after the one before it was stopped, and took others the same way. So a page
// that's refused is offered again. One that's refused each time ends it, with what the TV answered.
func TestPresentOnAnLGThatRefusesAPage(t *testing.T) {
	f, sim := presentingLG(t, lg.Load{})
	dir := filepath.Dir(photoPages(t)[0].path)
	for _, last := range []string{"stop", "prev"} { // the second time, the TV still names the last page of the first
		sim.FailLoads(1, lg.PlayRefused)
		p := f.Start("present", "living", dir)
		presentPage(t, f, p, "Page 1/2")
		sim.FailLoads(2, lg.PlayRefused)
		p.Write("next\n")
		presentPage(t, f, p, "Page 2/2")
		sim.FailLoads(99, lg.PlayRefused)
		p.Write(last + "\n")
		r := p.Wait()
		if last == "stop" {
			r.Want(0, r.Out, "")
		} else if r.Code != 1 || !strings.Contains(r.Err, "the TV refused the presentation page (HTTP 500, UPnP error 701)") || strings.Contains(r.Err, "another video") {
			t.Errorf("a page that's refused each time: %d %q", r.Code, r.Err)
		}
		if state := sim.State().DLNA.State; state != "STOPPED" {
			t.Errorf("after %s the TV was left %s", last, state)
		}
		presentGone(t, f)
	}
}

// A real LG held its answer to Play for half a minute, now and then, just after another clip had ended: it showed this
// one meanwhile, or never did. So a page is seen to play before the answer comes, and one that hangs is loaded again.
func TestPresentOnAnLGThatHoldsPlay(t *testing.T) {
	for _, c := range []struct {
		name  string
		load  lg.Load
		hangs int
		loads int
	}{
		{"and shows the page", lg.Load{Held: 30 * time.Second}, 0, 2},
		{"and hangs", lg.Load{}, 1, 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			atOnce(t)
			f, sim := presentingLG(t, c.load)
			p := f.Start("present", "living", filepath.Dir(photoPages(t)[0].path))
			presentPage(t, f, p, "Page 1/2")
			sim.HangStarts(c.hangs)
			asked := time.Now()
			p.Write("next\n")
			presentPage(t, f, p, "Page 2/2")
			if took := time.Since(asked); took > 20*time.Second {
				t.Errorf("the second page took %v", took)
			}
			if n := loads(sim); n != c.loads {
				t.Errorf("%d loads, not %d", n, c.loads)
			}
			p.Write("stop\n")
			r := p.Wait()
			r.Want(0, r.Out, "")
			mediaEqual(t, sim.State().DLNA.State, "STOPPED")
		})
	}
}

// In standby an LG plays the pages unseen, and with its picture off they can't be seen either. So that's said before a
// page is drawn or sent, and no other TV gets one.
func TestPresentOnAnLGThatsOff(t *testing.T) {
	f, sim := presentingLG(t, lg.Load{})
	if r := f.Beam("vol"); r.Code != 0 {
		t.Fatalf("pair LG simulator: %+v", r)
	}
	dir, names, bedroom := filepath.Dir(photoPages(t)[0].path), "living", (*dlnasim.Sim)(nil)
	if !contract.OneLoopback() {
		tv, err := dlnasim.Start(dlnasim.Options{Host: contract.Loopback(t, 1900), Name: "bedroom TV"})
		must(t, err)
		t.Cleanup(func() { must(t, tv.Close()) })
		f.configure(tvConfig{"living", "lg", sim.Host()}, tvConfig{"bedroom", "dlna", tv.Host()})
		names, bedroom = "bedroom,living", tv
	}
	for power, why := range map[string]string{
		"Active Standby": "is off, so nothing was shown. To turn it on: rimokon -t living on",
		"Screen Off":     "has its picture off, so nothing was shown. To turn it on: rimokon -t living tv screen on",
	} {
		must(t, sim.Set(object{"quick_start": true, "power": power}))
		f.Beam("present", names, dir).Want(1, "", "beam: the living TV "+why+"\n")
		if n := loads(sim); n != 0 || bedroom != nil && slices.Contains(bedroom.State().Actions, "SetAVTransportURI") {
			t.Errorf("%s: a page was sent", power)
		}
		if is := sim.State().Power; is != power {
			t.Errorf("%s: the TV is now %s", power, is)
		}
		presentGone(t, f)
	}
	must(t, sim.Set(object{"power": "Active"}))
	p := f.Start("present", "living", dir)
	presentPage(t, f, p, "Page 1/2")
	p.Write("stop\n")
	r := p.Wait()
	r.Want(0, r.Out, "")
}

// A page stays on the screen for as long as somebody talks about it: a TV's screen saver covers a video that's been
// paused for a while, a real LG's after 2 to 2.5 minutes, the simulated one's after 2 s here.
func TestPresentedPagesStayOnTheScreen(t *testing.T) {
	f, sim := presentingLG(t, lg.Load{})
	p := f.Start("present", "living", filepath.Dir(photoPages(t)[0].path))
	for _, page := range []string{"Page 1/2", "Page 2/2"} {
		presentPage(t, f, p, page)
		time.Sleep(3 * time.Second)
		if st := sim.State().DLNA.State; p.Ended() || st != "PLAYING" || sim.Covered() {
			t.Errorf("%s: 3 s later the TV is %s, covered: %v", page, st, sim.Covered())
		}
		p.Write("next\n")
	}
	p.Write("stop\n")
	r := p.Wait()
	r.Want(0, r.Out, "")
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
