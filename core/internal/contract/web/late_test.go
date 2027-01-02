//go:build linux

package web

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
	"github.com/eyadsibai/rimokon/core/internal/sim/firetv"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
	"github.com/eyadsibai/rimokon/core/internal/sim/roku"
	"github.com/eyadsibai/rimokon/core/internal/sim/samsung"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// With the real pipe and commands: while the TV is silent the page is told so for each press, and none
// of them comes once it answers again (#760).
func TestPressesNeverComeLate(t *testing.T) {
	const isnt = "The TV isn't answering"
	for _, kind := range []string{"lg", "samsung", "firetv", "roku", "androidtv"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			w := newRemote(t)
			w.Home = w.Without("RIMOKON_TEST_KEY_WAIT")
			g := simkit.NewGate()
			var did func() []string
			where := ""
			switch kind {
			case "lg":
				sim, err := lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...), Gate: g})
				must(t, err)
				t.Cleanup(func() { sim.Close() })
				where, did = "host='"+sim.Host()+"'\n", func() []string { s := sim.State(); return slices.Concat(s.Keys, s.Media) }
			case "samsung":
				sim, err := samsung.Start(samsung.Options{Host: contract.Loopback(t, samsung.Ports...), Gate: g})
				must(t, err)
				t.Cleanup(func() { sim.Close() })
				where, did = "host='"+sim.Host()+"'\n", func() []string { return sim.State().Keys }
			case "firetv":
				sim, err := firetv.Start(firetv.Options{Host: contract.Loopback(t), Port: firetv.FreePort, DIALPort: firetv.FreePort,
					SSDPPort: firetv.FreePort, Gate: g, TV: map[string]any{"prompt": firetv.Allowed}})
				must(t, err)
				t.Cleanup(func() { sim.Close() })
				names := map[int]string{20: "DOWN"}
				where, did = fmt.Sprintf("host='%s'\napi_port=%d\n", sim.Host(), sim.Port()), func() (keys []string) {
					for _, code := range sim.State().Keys {
						keys = append(keys, cmp.Or(names[code], fmt.Sprint(code)))
					}
					return keys
				}
			case "roku":
				sim, err := roku.Start(roku.Options{Host: contract.Loopback(t), Port: roku.FreePort, SSDPPort: roku.FreePort, Gate: g})
				must(t, err)
				t.Cleanup(func() { sim.Close() })
				r, err := http.Post(fmt.Sprintf("http://%s:%d/launch/837?contentId=abc&mediaType=live", sim.Host(), sim.Port()), "", nil) // a video, for pause
				must(t, err)
				r.Body.Close()
				where, did = fmt.Sprintf("host='%s'\napi_port=%d\n", sim.Host(), sim.Port()), func() []string { return sim.State().Keys }
			case "androidtv": // (paired already, as that asks for a code)
				var sim *atvremote.Sim
				sim, where = w.androidTV(g)
				did = func() (keys []string) {
					for _, k := range sim.State().Keys {
						keys = append(keys, fmt.Sprint(k.Code))
					}
					return keys
				}
			}
			t.Cleanup(g.Release)
			w.ConfigTOML("default='living'\n[tv.living]\nkind='" + kind + "'\n" + where)
			if kind != "androidtv" {
				w.Rimokon("tv", "pair")
			}
			w.Install("cast") // for its status, which has the page know the TV
			w.start(startWeb{})
			w.status()
			first := func(key string) {
				t.Helper()
				w.Until(key, func() bool { return w.api("key", object{"key": key})["ok"] == true }) // (a slow computer)
			}
			first("home")
			up := func() object { return w.api("key", object{"key": "up", "at": time.Now().UnixMilli()}) }
			pause := func() object { return w.api("media", object{"cmd": "pause"}) }
			for _, presses := range [][]func() object{{up, up, up}, {up, pause}} {
				time.Sleep(500 * time.Millisecond) // an LG that answered just now isn't asked again
				before := did()
				g.Hold(simkit.Both)
				if kind == "androidtv" { // nothing asks it before a key, so a silent one is noticed once its connection is gone
					g.Drop()
				}
				began := time.Now()
				told := make(chan object, len(presses))
				for _, press := range presses {
					go func() { told <- press() }()
				}
				for range presses {
					if j := <-told; j["ok"] != false || j["error"] != isnt {
						t.Errorf("the page is told %v", j)
					}
				}
				if took := time.Since(began); took > 15*time.Second {
					t.Errorf("it took %v", took)
				}
				g.Release()
				first("down")
				after := did()[len(before):]
				if slices.ContainsFunc(after, func(k string) bool { return !slices.Contains([]string{"DOWN", "KEY_DOWN", "Down", "20"}, k) }) || len(after) == 0 {
					t.Errorf("the TV got %q", after)
				}
			}
		})
	}
}
