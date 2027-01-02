//go:build linux || darwin

package samsung

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// The TV's token goes only where this computer's neighbour table has a MAC address that's known for the TV (#901).
// What a device says of itself doesn't count: a TV tells its Wi-Fi's MAC address to anyone. So a TV that's on a
// cable since today is asked about once, in setup.

const (
	cable  = "02:00:00:00:00:33" // the TV's other MAC address
	newMAC = "something answers at the TV's address with a MAC address that isn't known for the TV, so the pairing token wasn't sent. " +
		"If the TV changed between Wi-Fi and a cable, run rimokon setup to confirm it\n"
	isIt = "Is it 'living'? [y/N] "
)

// at has the neighbour table say that the TV's address is at this MAC address.
func (h *home) at(mac string) {
	h.t.Helper()
	h.Stub("ip", `echo "$3 dev lan0 lladdr `+mac+` REACHABLE"`)
}

// wantShown checks which tokens the TV was shown since the last time.
func (h *home) wantShown(when string, tokens ...string) {
	h.t.Helper()
	h.shown.mu.Lock()
	defer h.shown.mu.Unlock()
	if !slices.Equal(h.shown.all, tokens) {
		h.t.Errorf("%s: the TV was shown the tokens %q, want %q", when, h.shown.all, tokens)
	}
	h.shown.all = nil
}

// onACable is a TV that was paired on Wi-Fi, and is on a cable now.
func onACable(t *testing.T) *home {
	t.Helper()
	h := newUnpaired(t)
	h.at(mac)
	h.sim.Set(to{"next_token": "10203040"})
	h.Rimokon("pair").Want(0, prompt+"paired.\n", "")
	h.Rimokon("key", "up").Want(0, "", "")
	h.wantShown("on Wi-Fi", "10203040")
	h.sim.Set(to{"clear": true, "next_token": "34567890"})
	h.at(cable)
	return h
}

// Another device that has the TV's address gets no token, whatever it says of itself.
func TestToken901StaysHereAtAnotherMACAddress(t *testing.T) {
	for name, says := range map[string]any{"it gives the TV's Wi-Fi address": nil, "it gives none": "no_device"} {
		t.Run(name, func(t *testing.T) {
			h := onACable(t)
			h.sim.Set(to{"garbled": says})
			before := h.read(config)
			for _, words := range [][]string{{"key", "up"}, {"tv", "key", "home"}, {"open", "youtube"}, {"off"}} {
				if says == nil || words[0] != "off" { // which isn't for what gives no device info
					h.Rimokon(words...).WantMatch(1, "", ".*"+regexp.QuoteMeta(newMAC))
				}
			}
			// the remotes' connection, which goes on
			h.input("key up\nkey down\n").Rimokon("tv", "pipe").WantMatch(1, "", "(?s).*"+regexp.QuoteMeta(newMAC)+".*")
			h.wantShown("at another MAC address")
			h.wantKeys()
			h.Rimokon("vol", "20").Want(0, "", "") // what the TV does for anyone
			h.Rimokon("app", "netflix").Want(0, "launched Netflix\n", "")
			h.wantLaunches(overREST("3201907018807"))
			// The TV's own list would need the token: the apps that Rimokon knows are listed, and why
			why := "(?s).*" + regexp.QuoteMeta(newMAC+"rimokon: these are the apps that Rimokon knows, not the TV's own list\n")
			h.Rimokon("app").WantMatch(0, regexp.QuoteMeta(table(known)), why)
			h.Rimokon("tv", "apps", "--json").WantMatch(0, regexp.QuoteMeta(toolJSON(false, known)), why)
			h.Rimokon("apps", "--all").WantMatch(1, "", "(?s).*"+regexp.QuoteMeta(newMAC))
			h.wantShown("for its apps")
			h.wantTokens(map[string]string{"living.samsung-token": "10203040"})
			if got := h.read(config); got != before {
				t.Errorf("the config is %q", got)
			}
			h.at(mac)
			h.sim.Set(to{"garbled": nil})
			h.Rimokon("key", "up").Want(0, "", "")
			h.wantShown("at its own again", "10203040")
			h.wantPrompts(0)
		})
	}
}

// What has only the remote's port open gets none either, and may be the TV while it starts. Once the TV is known
// on its cable, it's taken for the TV then too.
func TestToken901OfATVThatStarts(t *testing.T) {
	h := onACable(t)
	h.sim.Set(to{"info_shut": true})
	h.Rimokon("key", "up").WantMatch(1, "", ".*doesn't say which TV it is, so the pairing token wasn't sent. If the TV is starting, try again in a minute\n")
	h.wantShown("with only its remote's port open")
	h.sim.Set(to{"info_shut": false})
	h.confirm().WantMatch(0, "(?s).*", "(?s).*")
	h.wantShown("in setup", "10203040")
	h.sim.Set(to{"info_shut": true})
	h.Rimokon("key", "up").Want(0, "", "")
	h.wantShown("known on its cable", "10203040")
}

// A TV that was paired on its cable is known there, and on Wi-Fi by its saved MAC address: nothing is asked.
func TestToken901OfATVPairedOnItsCable(t *testing.T) {
	h := newUnpaired(t)
	h.at(cable)
	h.sim.Set(to{"next_token": "10203040"})
	h.Rimokon("pair").Want(0, prompt+"paired.\n", "")
	h.Rimokon("key", "up").Want(0, "", "")
	h.Rimokon("setup", h.host).WantMatch(0, "(?s).*", "(?s).*")
	h.at(mac)
	h.Rimokon("key", "up").Want(0, "", "")
	h.wantShown("where it was paired, and on Wi-Fi", "10203040", "10203040", "10203040")
	h.wantPrompts(1)
}

// confirm runs setup, where the user says that it's the TV.
func (h *home) confirm() *contract.Result {
	h.t.Helper()
	return h.OnATerminal([]contract.Answer{{After: isIt, Type: "y"}}, "setup", h.host)
}

// Setup asks whether it's the TV, and keeps the token: the TV isn't paired again. That's asked once, and the TV may
// change between its cable and Wi-Fi from then on.
func TestToken901SetupConfirmsTheTV(t *testing.T) {
	h := onACable(t)
	before := h.read(config)
	r := h.confirm()
	r.WantMatch(0, "(?s).*", "(?s).*")
	ask := h.host + " has a MAC address that isn't known for 'living'. That's right if 'living' went from Wi-Fi to a cable, or back."
	if !strings.Contains(r.Out, ask) || strings.Contains(r.Out, "another address now") {
		t.Errorf("setup says %q", r.Out)
	}
	h.wantShown("in setup", "10203040")
	h.Rimokon("key", "up").Want(0, "", "")
	h.Rimokon("setup", h.host).WantMatch(0, "(?s).*", "(?s).*")
	h.at(mac)
	h.Rimokon("key", "up").Want(0, "", "")
	h.at(cable)
	h.Rimokon("key", "up").Want(0, "", "")
	h.wantShown("from then on", "10203040", "10203040", "10203040", "10203040")
	h.wantPrompts(0)
	h.wantTokens(map[string]string{"living.samsung-token": "10203040"})
	if got := h.read(config); got != before {
		t.Errorf("the config is %q", got)
	}
	h.at("02:00:00:00:00:34")
	h.Rimokon("key", "up").WantMatch(1, "", ".*"+regexp.QuoteMeta(newMAC))
	h.wantShown("at yet another MAC address")
}

// Without a yes the token stays here, and nothing changes. The TV that's there can be set up as another one.
func TestToken901SetupWithoutAYes(t *testing.T) {
	const asNew = "as a new TV all the same? [y/N] "
	for name, tc := range map[string]struct {
		answers []contract.Answer
		says    string
		tokens  map[string]string
	}{
		"no":            {[]contract.Answer{{After: isIt, Type: "n"}, {After: asNew, Type: "n"}}, "isn't set up", nil},
		"Enter":         {[]contract.Answer{{After: isIt}, {After: asNew}}, "isn't set up", nil},
		"no terminal":   {nil, "isn't set up. If it's a TV of yours, run rimokon setup in a terminal", nil},
		"another TV":    {[]contract.Answer{{After: isIt, Type: "n"}, {After: asNew, Type: "y"}, {After: "[samsung] ", Type: "den"}}, "", map[string]string{"den.samsung-token": "34567890"}},
		"stopped there": {[]contract.Answer{{After: isIt, Type: "\x04"}}, "", nil},
	} {
		t.Run(name, func(t *testing.T) {
			h := onACable(t)
			before := h.read(config)
			var r *contract.Result
			if tc.answers == nil {
				r = h.Rimokon("setup", h.host)
			} else {
				r = h.OnATerminal(tc.answers, "setup", h.host)
			}
			if !strings.Contains(r.Out, tc.says) {
				t.Errorf("exit %d, it says %q, %q", r.Code, r.Out, r.Err)
			}
			tokens := map[string]string{"living.samsung-token": "10203040"}
			for file, token := range tc.tokens {
				tokens[file] = token
			}
			h.wantTokens(tokens)
			if got := h.read(config); tc.tokens == nil && got != before {
				t.Errorf("the config is %q", got)
			}
			h.wantPrompts(len(tc.tokens))
			h.shown.mu.Lock()
			if slices.Contains(h.shown.all, "10203040") {
				t.Error("the TV was shown living's token")
			}
			h.shown.mu.Unlock()
			h.Rimokon("-t", "living", "key", "up").WantMatch(1, "", ".*"+regexp.QuoteMeta(newMAC))
		})
	}
}

// A yes for a TV that isn't paired in the end is taken back, with all else that setup saved.
func TestToken901AYesIsTakenBack(t *testing.T) {
	h := onACable(t)
	h.sim.Set(to{"forget": true, "pairing": "deny"})
	h.confirm().WantMatch(1, "(?s).*", "(?s).*")
	h.wantShown("in setup", "10203040")
	h.sim.Set(to{"pairing": "accept"})
	h.Rimokon("key", "up").WantMatch(1, "", ".*"+regexp.QuoteMeta(newMAC))
	h.wantShown("after it")
}

// A TV that has replaced another at its address is paired afresh, and isn't shown that one's token. The TV before it
// may have been saved without its MAC address: then it's known by the one where it took the token.
func TestToken901OfATVThatWasReplaced(t *testing.T) {
	for name, saved := range map[string]bool{"its MAC address saved": true, "none saved": false} {
		t.Run(name, func(t *testing.T) {
			h := newUnpaired(t)
			if h.at(mac); !saved {
				h.noMAC()
			}
			h.sim.Set(to{"next_token": "10203040", "garbled": "no_device"}) // it doesn't say one either
			h.Rimokon("key", "up").Want(0, "", "")
			h.Rimokon("key", "up").Want(0, "", "")
			h.wantShown("the first TV", "10203040", "10203040")

			h.sim.Set(to{"forget": true, "next_token": "34567890", "garbled": nil})
			h.at(cable)
			h.OnATerminal([]contract.Answer{{After: isIt, Type: "n"}, {After: "as a new TV all the same? [y/N] ", Type: "y"},
				{After: "[samsung] ", Type: "living"}, {After: "Replace it with this one? [y/N] ", Type: "y"}}, "setup", h.host).
				WantMatch(0, "(?s).*paired\\.\n.*", "")
			h.wantShown("in setup")
			h.Rimokon("key", "up").Want(0, "", "")
			h.wantShown("the one that replaced it", "34567890")
			h.wantTokens(map[string]string{"living.samsung-token": "34567890"})
		})
	}
}

// So is one behind a router, where this computer sees no MAC address: the TV itself says another one than the one saved.
func TestToken901OfAReplacedTVBehindARouter(t *testing.T) {
	h := newUnpaired(t)
	h.Stub("ip", "")
	h.ConfigTOML("default = 'living'\n[tv.living]\nkind = 'samsung'\nhost = '" + h.host + "'\nmac = '" + cable + "'\n")
	must(t, os.MkdirAll(h.Path("config/rimokon/keys"), 0o700))
	h.File(token("living"), "10203040", 0o600) // the first TV's
	h.sim.Set(to{"next_token": "34567890"})
	h.OnATerminal([]contract.Answer{{After: "[samsung] ", Type: "living"}, {After: "Replace it with this one? [y/N] ", Type: "y"}}, "setup", h.host).
		WantMatch(0, "(?s).*paired\\.\n.*", "")
	h.wantShown("in setup")
	h.Rimokon("key", "up").Want(0, "", "")
	h.wantShown("the one that replaced it", "34567890")
	h.wantTokens(map[string]string{"living.samsung-token": "34567890"})
	if got := h.read(config); strings.Contains(got, cable) || !strings.Contains(got, mac) {
		t.Errorf("the config is %q", got)
	}
}
