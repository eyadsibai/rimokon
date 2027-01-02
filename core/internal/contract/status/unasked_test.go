//go:build linux

package status

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
	"github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

// unpaired is a home with a TV that isn't paired, where nobody accepts, and how often the TV asked.
func unpaired(t *testing.T, kind string) (h *contract.Home, asked func() int) {
	t.Helper()
	h = contract.New(t)
	host := ""
	contract.NewSim(t, func() (contract.Simulator, error) {
		if kind == "lg" {
			sim, err := lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...), Pairing: "deny"})
			if err == nil {
				host, asked = sim.Host(), func() int { return sim.State().Prompts }
			}
			return sim, err
		}
		sim, err := samsung.Start(samsung.Options{Host: contract.Loopback(t, samsung.Ports...), Pairing: "deny"})
		if err == nil {
			host, asked = sim.Host(), func() int { return sim.State().Prompts }
		}
		return sim, err
	})
	h.ConfigTOML("default='living'\n[tv.living]\nkind='" + kind + "'\nhost='" + host + "'\n")
	return h, asked
}

// What the bar, the apps and the page ask by themselves never has the TV ask whether to pair. What a
// person types does, and so does opening the remote (its pipe).
func TestOnlyAPersonsCommandPairs(t *testing.T) {
	for _, kind := range []string{"lg", "samsung"} {
		for _, c := range []struct {
			words  string
			person bool
		}{
			{"status --json", false}, {"apps --json", false}, {"apps --json --refresh", false}, {"apps --all --json", false}, {"status --all --json", false},
			{"vol up", true}, {"tv key UP", true}, {"apps", true}, {"tv pipe", true},
		} {
			t.Run(kind+"/"+c.words, func(t *testing.T) {
				t.Parallel()
				h, asked := unpaired(t, kind)
				p := h.Start(strings.Fields(c.words)...)
				if c.words != "tv pipe" { // it would end before a Samsung is connected to
					p.CloseInput()
				}
				r := p.Wait()
				time.Sleep(200 * time.Millisecond)
				t.Logf("asked %d times; exit %d %q", asked(), r.Code, r.Err)
				if got := asked() > 0; got != c.person {
					t.Errorf("the TV asked %d times", asked())
				}
			})
		}
	}
}

// A remote that has lost its TV connects again every 3 seconds while it's open, in the Linux app and the Mac's (#185).
// Opening it may have the TV ask. What it does after that never asks twice, also when the TV has forgotten this
// computer meanwhile, which then asks when it's shown the key.
func TestARemoteThatConnectsAgainHasTheTVAskOnce(t *testing.T) {
	refused := func(t *testing.T, h *contract.Home, says string) {
		t.Helper()
		if r := h.Start("tv", "pipe", "--target").Wait(); r.Code != 1 || !strings.Contains(r.Err, says) {
			t.Errorf("a pipe to a TV that isn't paired: exit %d %q", r.Code, r.Err)
		}
	}
	const pairIt = "rimokon pair" // the remote's window may show it
	for kind, denied := range map[string]string{"lg": "403 User denied access", "samsung": "It refuses this computer"} {
		t.Run(kind+", never paired", func(t *testing.T) {
			t.Parallel()
			h, asked := unpaired(t, kind)
			refused(t, h, denied)
			for range 3 {
				refused(t, h.With("RIMOKON_NO_PAIRING=1"), pairIt)
			}
			if n := asked(); n != 1 {
				t.Errorf("the TV asked %d times", n)
			}
		})
		t.Run(kind+", forgotten", func(t *testing.T) {
			t.Parallel()
			f := forgets(t, kind, to{})
			before := f.asked()
			for range 4 {
				refused(t, f.With("RIMOKON_NO_PAIRING=1"), pairIt)
			}
			if n := f.asked() - before; n != 1 {
				t.Errorf("the TV asked %d times", n)
			}
		})
	}
}

// Nor does a sleep timer when it goes off, though a person set it: nobody may be there by then.
func TestASleepTimerDoesntPair(t *testing.T) {
	h := newTV(t) // pairs
	keys, _ := filepath.Glob(h.Path("config/*/keys/*"))
	if len(keys) == 0 {
		t.Fatal("no key to forget")
	}
	for _, k := range keys {
		must(t, os.Remove(k))
	}
	asked := func() int {
		var s lg.State
		h.sim.State(&s)
		return s.Prompts
	}
	before := asked()
	r := h.Rimokon("--sleep-timer", "off", "living")
	if n := asked() - before; n != 0 || r.Code == 0 {
		t.Errorf("the TV asked %d times; exit %d %q", n, r.Code, r.Err)
	}
}
