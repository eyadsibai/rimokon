//go:build linux || darwin

package web

import (
	"slices"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// The config can't be changed, and has an address where the TV isn't any more (#187). The page's presses, which go down
// the real pipe, its volume and its status go where the TV is remembered to be. Nothing is looked for here.
func TestThePageGoesToARememberedAddress(t *testing.T) {
	t.Parallel()
	w := newRemote(t)
	sim, err := lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...)})
	must(t, err)
	t.Cleanup(func() { must(t, sim.Close()) })
	conf := func(host string) string { return "default='living'\n[tv.living]\nkind='lg'\nhost='" + host + "'\n" }
	w.ConfigTOML(conf(sim.Host()))
	w.Rimokon("tv", "pair")
	const old = "127.0.0.77"
	w.ConfigTOML(conf(old))
	w.File("state/rimokon/learned", "RIMOKON_MOVED_TV_living='lg "+old+" "+sim.Host()+"'\n", 0o600)
	w.Install("cast")
	w.Stub("tv-screen", "exit 1")
	w.start(startWeb{})
	w.Until("a press to reach the TV", func() bool {
		return w.api("key", object{"key": "home"})["ok"] == true && slices.Contains(sim.State().Keys, "HOME")
	})
	louder := sim.State().Volume + 1
	w.accepted("volume", object{"step": "up"})
	w.Until("the volume to go up", func() bool { return sim.State().Volume == louder })
	if tv, _ := w.status()["tv"].(object); tv["reachable"] != true {
		t.Errorf("the page shows %v", tv)
	}
}
