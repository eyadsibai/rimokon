//go:build linux || darwin

package firetv

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	sim "github.com/eyadsibai/rimokon/core/internal/sim/firetv"
)

const asks = `On the TV: tick "Always allow from this computer", then choose OK.` + "\n"

// shortly is a home whose commands wait for somebody at the TV for a second only.
func (h *home) shortly() *contract.Home { return h.With("RIMOKON_TEST_FIRETV_WAIT=1") }

func (h *home) key() string {
	h.t.Helper()
	b, err := os.ReadFile(h.Path(keyFile))
	if err != nil {
		h.t.Fatal(err)
	}
	return string(b)
}

func (h *home) prompts(want int) {
	h.t.Helper()
	if got := h.tv.State().Prompts; got != want {
		h.t.Errorf("the TV asked %d times, want %d", got, want)
	}
}

func TestPair(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := unpaired(t, map[string]any{"fire_os": version, "prompt": sim.Allowed})
		h.Run("rimokon", "pair").Want(0, asks+"paired.\n", "")
		if st, err := os.Stat(h.Path(keyFile)); err != nil || st.Mode().Perm() != 0o600 {
			t.Errorf("the key's file: %v %v", st, err)
		}
		h.did("key", "up")
		h.Run("rimokon", "pair").Want(0, "paired.\n", "") // it knows this computer, and has nothing to ask
		h.prompts(1)
	})
}

// Any command has a TV that's new to this computer ask, and goes on once it's allowed.
func TestACommandPairs(t *testing.T) {
	h := unpaired(t, map[string]any{"prompt": sim.Allowed})
	h.Run("rimokon", "key", "up").Want(0, "", asks)
	h.keys(19)
}

// Status never has the TV ask: it's asked again and again by the remotes. Nor does what else the bar, the apps and
// the phone's page do by themselves, or a remote that connects again (RIMOKON_NO_PAIRING).
func TestStatusNeverAsks(t *testing.T) {
	h := unpaired(t, map[string]any{"prompt": sim.Allowed})
	h.Run("rimokon", "tv", "status").WantMatch(1, `(?s).*`, `(?s).*hasn't allowed this computer yet\. Run: rimokon -t den pair.*`)
	h.Run("rimokon", "status", "--all").WantMatch(0, `(?s).*\nden +firetv +no answer .*\n`, "") // as for every kind
	for _, args := range [][]string{{"status", "--json"}, {"status", "--all", "--json"}, {"apps", "--json", "--refresh"}, {"apps", "--all", "--json"}} {
		h.Run("rimokon", args...)
	}
	h.With("RIMOKON_NO_PAIRING=1").Run("rimokon", "tv", "pipe", "--target").Want(1, "", "rimokon: The TV isn't paired. On the computer, run: rimokon pair\n")
	h.prompts(0)
	if _, err := os.Stat(h.Path(keyFile)); err == nil {
		t.Error("it made a key")
	}
}

// Nobody answers, or somebody chooses Cancel, which a TV doesn't tell. An OK that's given later counts.
func TestNobodyAnswers(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := unpaired(t, map[string]any{"fire_os": version})
		h.shortly().Run("rimokon", "pair").WantMatch(1, asks, `(?s)rimokon: .*nobody allowed this computer on the Fire TV.*chose Cancel.*choose OK within 2 minutes\..*`)
		h.prompts(1)
		key := h.key()
		h.Run("rimokon", "tv", "status").WantMatch(1, `(?s).*`, `(?s).*hasn't allowed this computer.*`)
		h.set(map[string]any{"prompt": sim.Allowed}) // the question is still on its screen
		h.did("key", "up")
		h.prompts(1)
		if h.key() != key {
			t.Error("the key that was allowed isn't there any more")
		}
	})
}

func TestTheTVHangsUp(t *testing.T) {
	h := unpaired(t, map[string]any{"prompt": sim.HungUp})
	h.Run("rimokon", "pair").WantMatch(1, asks, `(?s)rimokon: .*the Fire TV refused this computer.*choose OK on the TV\..*`)
}

// Without "Always allow" the TV asks each time. Pairing notices, and has it ask once more.
func TestAllowedOnce(t *testing.T) {
	h := unpaired(t, map[string]any{"prompt": sim.AllowedOnce})
	h.Run("rimokon", "pair").WantMatch(0, `(?s)On the TV: .*for this one time only\. It asks again now: .*
paired, but "Always allow from this computer" wasn't ticked, so the TV will ask each time\. To change that, run: rimokon -t den pair
`, "")
	h.prompts(2)
}

// An older TV tells only the first connection that it's allowed. Another one gets in all the same.
func TestAllowedUnsaid(t *testing.T) {
	h := unpaired(t, map[string]any{"prompt": sim.AllowedMute})
	h.Run("rimokon", "pair").Want(0, asks+"paired.\n", "")
	h.prompts(1)
}

// Two commands that are the first ever on a TV: both are done, with the one key that's kept.
func TestTwoFirstCommands(t *testing.T) {
	h := unpaired(t, nil)
	one, two := h.Program("rimokon", "key", "up"), h.Program("rimokon", "key", "up")
	h.Until("the TV to ask both", func() bool { return h.tv.State().Open >= 2 && h.tv.State().Prompts >= 1 })
	h.set(map[string]any{"prompt": sim.Allowed})
	for _, p := range []*contract.Process{one, two} {
		if r := p.Wait(); r.Code != 0 {
			t.Errorf("exit %d: %s", r.Code, r.Err)
		}
	}
	h.keys(19, 19)
	h.did("key", "down")
}

// A TV that was reset, or whose owner took the permission away, is asked again with the same key.
func TestTheTVForgot(t *testing.T) {
	h := newTV(t, map[string]any{"prompt": sim.Allowed})
	key := h.key()
	h.set(map[string]any{"forget": true})
	h.Run("rimokon", "tv", "status").WantMatch(1, `(?s).*`, `(?s).*hasn't allowed this computer.*rimokon -t den pair.*`)
	h.Run("rimokon", "key", "up").Want(0, "", asks)
	if h.key() != key {
		t.Error("it made another key")
	}
}

// A file that holds no key is as good as none.
func TestAKeyThatIsNone(t *testing.T) {
	h := unpaired(t, map[string]any{"prompt": sim.Allowed})
	h.haveKey("not a key\n")
	h.Run("rimokon", "pair").Want(0, asks+"paired.\n", "")
	if !strings.Contains(h.key(), "PRIVATE KEY") {
		t.Errorf("the file has %q", h.key())
	}
}

func TestDebuggingIsOff(t *testing.T) {
	h := unpaired(t, nil)
	h.set(map[string]any{"debugging": false})
	h.Run("rimokon", "pair").WantMatch(1, `(?s)ADB debugging is off on this Fire TV.*Developer Options.*7 times.*Vega OS.*`,
		`(?s)rimokon: .*turn on ADB Debugging on the TV, then run it again\n.*`)
	for _, args := range [][]string{{"tv", "status"}, {"key", "up"}, {"app", "netflix"}} {
		h.Run("rimokon", args...).WantMatch(1, `(?s).*`, `(?s)rimokon: .*ADB debugging is off on the Fire TV \(.*Settings > My Fire TV > Developer Options > ADB Debugging.*`)
	}
}

// What stands at the address isn't a Fire TV that Rimokon can control, and it's said what it is.
func TestOtherDevices(t *testing.T) {
	for name, c := range map[string]struct {
		as   map[string]any
		says string
	}{
		"Vega OS, by its model":       {map[string]any{"vega": true, "model": "AFTCA002"}, `the Fire TV Stick 4K Select runs Vega OS, which isn't Android`},
		"Vega OS, a newer model":      {map[string]any{"vega": true, "model": "AFTZZ001"}, `this device isn't Android.*Vega OS`},
		"an Android box":              {map[string]any{"fire_tv": false}, `an Android device, but not a Fire TV`},
		"the port of TLS connections": {map[string]any{"tls": true}, `wireless debugging.*api_port`},
	} {
		t.Run(name, func(t *testing.T) {
			as := map[string]any{"prompt": sim.Allowed}
			for k, v := range c.as {
				as[k] = v
			}
			h := unpaired(t, as)
			h.Run("rimokon", "pair").WantMatch(1, `(?s).*`, `(?s)rimokon: .*`+c.says+`.*`)
		})
	}
}

// A box that lets anyone in has nothing to ask, and one that's starting may ask for the key twice.
func TestOddFirstAnswers(t *testing.T) {
	for name, as := range map[string]map[string]any{"no prompt": {"no_prompt": true}, "a second token": {"second_token": true, "prompt": sim.Allowed}} {
		t.Run(name, func(t *testing.T) {
			h := unpaired(t, as)
			h.Run("rimokon", "pair").WantMatch(0, `(?s).*paired\.\n`, "")
			h.did("key", "up")
		})
	}
}

// RIMOKON_FIRETV_HOST is for another TV, for one command. Its key isn't the saved TV's.
func TestAnotherAddressForOneCommand(t *testing.T) {
	if contract.OneLoopback() {
		t.Skip("two TVs need two addresses")
	}
	h := newTV(t, nil)
	other := startTV(t, map[string]any{"prompt": sim.Allowed})
	h.ConfigTOML(fmt.Sprintf("default = 'den'\n[tv.den]\nkind = 'firetv'\nhost = '%s'\napi_port = %d\n", h.tv.Host(), other.Port()))
	key := h.key()
	h.With("RIMOKON_FIRETV_HOST="+other.Host()).Run("rimokon", "key", "up").Want(0, "", asks)
	if got := other.State().Keys; len(got) != 1 {
		t.Errorf("the other TV got %v", got)
	}
	h.keys()
	if h.key() != key {
		t.Error("the saved TV's key changed")
	}
}

// The folder of keys can't be written: nothing is asked at the TV, as the answer couldn't be kept.
func TestNoPlaceForTheKey(t *testing.T) {
	h := unpaired(t, map[string]any{"prompt": sim.Allowed})
	h.File("config/rimokon/keys", "", 0o600)
	h.Run("rimokon", "pair").WantMatch(1, "", `rimokon: .*can't save this computer's key for the Fire TV: .*\n`)
	h.prompts(0)
}
