//go:build linux || darwin

package firetv

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	sim "github.com/eyadsibai/rimokon/core/internal/sim/firetv"
)

// Setup of a Fire TV that's found by DIAL, or at the port of its debugging.

const setupKey = "config/rimokon/keys/firetv.firetv-adb-key"

// newHouse is a home with nothing set up, and a Fire TV on its own ports there.
func newHouse(t *testing.T, as map[string]any) *home {
	t.Helper()
	with := map[string]any{"name": "Den's Fire TV"}
	for k, v := range as {
		with[k] = v
	}
	tv, err := sim.Start(sim.Options{Host: contract.Loopback(t, sim.DefaultPort, sim.DefaultDIALPort, sim.DefaultSSDPPort), TV: with})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tv.Close() })
	h := &home{contract.New(t), t, tv}
	t.Cleanup(h.check)
	return h
}

func (h *home) setup() *contract.Process {
	h.t.Helper()
	return h.Program("rimokon", "setup", h.tv.Host())
}

// isSetUp says whether the TV is in the settings with its address and its MAC address, and its key is there.
func (h *home) isSetUp() {
	h.t.Helper()
	b, _ := os.ReadFile(h.Path("config/rimokon/config.toml"))
	want := fmt.Sprintf("default = 'firetv'\n[tv.firetv]\nkind = 'firetv'\nhost = '%s'\nmac = '%s'\n", h.tv.Host(), h.tv.State().MAC)
	if string(b) != want {
		h.t.Errorf("the settings are %q, want %q", b, want)
	}
	if st, err := os.Stat(h.Path(setupKey)); err != nil || st.Mode().Perm() != 0o600 {
		h.t.Errorf("the key's file: %v %v", st, err)
	}
}

// nothingSaved says whether all is as before setup.
func (h *home) nothingSaved() {
	h.t.Helper()
	for _, name := range []string{"config/rimokon/config.toml", setupKey} {
		if b, err := os.ReadFile(h.Path(name)); err == nil && len(b) > 0 {
			h.t.Errorf("%s is there", name)
		}
	}
}

func (h *home) ends(p *contract.Process, code int, says ...string) {
	h.t.Helper()
	r := p.Wait()
	if r.Code != code {
		h.t.Errorf("exit %d, want %d", r.Code, code)
	}
	rest := r.Out + "\n--- stderr ---\n" + r.Err
	for _, s := range says { // in this order, stdout first
		_, after, found := strings.Cut(rest, s)
		if !found {
			h.t.Errorf("it doesn't say %q (there): %s\n--- stderr ---\n%s", s, r.Out, r.Err)
			return
		}
		rest = after
	}
}

func TestSetup(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newHouse(t, map[string]any{"fire_os": version, "prompt": sim.Allowed})
		h.ends(h.setup(), 0, "  1) Den's Fire TV — "+h.tv.Host()+"  (Fire TV: control over ADB debugging)\n", "done.",
			"setting up Den's Fire TV ("+h.tv.Host()+") as firetv\n"+asks+"paired.\n")
		h.isSetUp()
		h.did("key", "up")
		// Once more: the TV has nothing to ask, and stays the one it is
		h.ends(h.setup(), 0, "[set up as firetv]\n", "paired.\n")
		h.isSetUp()
		h.prompts(1)
	})
}

// Debugging is off, as on every new Fire TV: setup says where it is, and goes on by itself once it's on.
func TestSetupWaitsForDebugging(t *testing.T) {
	h := newHouse(t, map[string]any{"debugging": false})
	p := h.setup()
	h.Until("the steps", func() bool { return strings.Contains(p.Err(), "Waiting for it. Ctrl+C stops.\n") })
	for _, step := range []string{"ADB debugging is off on this Fire TV", "My Fire TV > Developer Options", "press the select button 7 times", "Vega OS"} {
		if !strings.Contains(p.Err(), step) {
			t.Errorf("the steps don't say %q: %s", step, p.Err())
		}
	}
	h.set(map[string]any{"debugging": true, "prompt": sim.Allowed})
	h.ends(p, 0, "Waiting for it. Ctrl+C stops.\n"+asks+"paired.\n")
	h.isSetUp()
}

// Each way that it ends without the TV: what was wrong is told apart, and nothing stays behind.
func TestSetupWithoutAnAnswer(t *testing.T) {
	for name, c := range map[string]struct {
		as   map[string]any
		says []string
	}{
		"debugging stays off": {map[string]any{"debugging": false}, []string{"Waiting for it.",
			"ADB debugging is off on the Fire TV (", "Likely: ADB Debugging is off on the TV.\nTry: turn it on there: Settings > My Fire TV > "}},
		"nobody answers, or Cancel": {nil, []string{asks, "nobody allowed this computer on the Fire TV",
			"somebody chose Cancel: the TV doesn't say which.\n", "choose OK within 2 minutes.\n"}},
		"the TV refuses": {map[string]any{"prompt": sim.HungUp}, []string{asks, "the Fire TV refused this computer", "choose OK on the TV.\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHouse(t, c.as)
			h.ends(h.shortly().Program("rimokon", "setup", h.tv.Host()), 1, append(c.says, "pairing didn't finish; run rimokon setup again\n")...)
			h.nothingSaved()
		})
	}
}

// Ctrl+C while setup waits for somebody at the TV: it ends at once, and nothing stays behind.
func TestSetupIsStopped(t *testing.T) {
	for name, c := range map[string]struct {
		as   map[string]any
		then string
	}{
		"waiting for debugging":  {map[string]any{"debugging": false}, "Waiting for it."},
		"waiting for the prompt": {nil, strings.TrimSpace(asks)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHouse(t, c.as)
			p := h.setup()
			h.Until(name, func() bool { return strings.Contains(p.Err(), c.then) })
			p.Signal(syscall.SIGINT)
			h.ends(p, -int(syscall.SIGINT)) // a shell sees that it was stopped
			h.nothingSaved()
		})
	}
}

// The newest sticks answer the search like the others, but have no Android. Nothing is asked of them, and nobody is
// sent to look for a setting that isn't there.
func TestSetupOfAStickWithVegaOS(t *testing.T) {
	h := newHouse(t, map[string]any{"vega": true, "model": "AFTCA002", "debugging": false})
	h.ends(h.setup(), 1, "Den's Fire TV ("+h.tv.Host()+"): the Fire TV Stick 4K Select runs Vega OS, which isn't Android, so Rimokon can't control it\n",
		"no other TV or speaker found\n")
	h.nothingSaved()
}

// A device that shows nothing but its debugging is a Fire TV or another one with Android: pairing finds out.
func TestSetupOfAnAndroidDeviceWithDebugging(t *testing.T) {
	for name, c := range map[string]struct {
		fireTV bool
		code   int
		says   string
	}{
		"a Fire TV":      {true, 0, "paired.\n"},
		"another device": {false, 1, "what answers there is an Android device, but not a Fire TV\n"},
	} {
		t.Run(name, func(t *testing.T) {
			tv, err := sim.Start(sim.Options{Host: contract.Loopback(t, sim.DefaultPort), DIALPort: sim.FreePort, SSDPPort: sim.FreePort,
				TV: map[string]any{"fire_tv": c.fireTV, "prompt": sim.Allowed}})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { tv.Close() })
			h := &home{contract.New(t), t, tv}
			h.ends(h.setup(), c.code, "  1) Android device with ADB debugging — "+tv.Host(), asks, c.says)
			if c.code == 0 {
				h.isSetUp()
			} else {
				h.nothingSaved()
			}
		})
	}
}

// Only the one address is asked, as the owner says what stands there.
func TestSetupOfATVElsewhere(t *testing.T) {
	h := newHouse(t, map[string]any{"prompt": sim.Allowed})
	h.ends(h.Program("rimokon", "setup", "--remote", h.tv.Host(), "--kind", "firetv", "--name", "den"), 0, asks+"paired.\n")
	h.did("key", "up")
	h.prompts(1)
}
