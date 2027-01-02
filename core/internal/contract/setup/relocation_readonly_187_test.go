//go:build linux || darwin

package setup

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
	"github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

// A config that can't be changed, as home-manager writes it, keeps the address where a device was (#187). The one
// where it is now is remembered beside it, so that only the first command looks for it.

// managedKind is a kind of device that such a config has as den.
type managedKind struct {
	kind         string
	was, is      string // its addresses: in the config, and now
	mac, another string // its MAC address, and another one's
	home         func(t *testing.T) (h *home, conf string)
	den, other   func(ip string) contract.Device // den's device, and another one of the kind
	do           []string                        // a command for it
	gone         func(ip string) string          // what it says with another device at ip
	// sent is what another device was sent besides the question who it is, nil where the simulator can't tell
	sent func(ip string, heard contract.Heard) string
}

// later is an address where none of them was before.
const later = "192.0.2.29"

func managedKinds() (all []managedKind) {
	all = []managedKind{managedLG(), managedSamsung(), managedAndroid()}
	gone := func(text string) func(string) string { return func(string) string { return text } }
	for _, k := range knownKinds {
		all = append(all, managedKind{kind: k.kind, was: knownOld, is: knownNew, mac: knownMAC, another: knownOther,
			home: func(t *testing.T) (*home, string) { return knownHome(t, k, "") },
			den:  func(ip string) contract.Device { return k.device(ip, k.id) }, other: func(ip string) contract.Device { return k.device(ip, k.other) },
			do: k.says("vol", "30"), gone: gone(k.gone())})
	}
	for _, k := range receiverKinds {
		all = append(all, managedKind{kind: k.kind, was: knownOld, is: knownNew, mac: knownMAC, another: knownOther,
			home: func(t *testing.T) (*home, string) { return k.home(t, "") },
			den:  func(ip string) contract.Device { return k.device(ip, k.id) }, other: func(ip string) contract.Device { return k.device(ip, k.other) },
			do: k.doIt(), gone: gone(k.gone())})
	}
	return all
}

func managedLG() managedKind {
	return managedKind{kind: "lg", was: lgOld, is: lgIP, mac: lg.DefaultMAC, another: lgOtherMAC,
		home: func(t *testing.T) (*home, string) {
			h := newHome(t)
			conf := "default = 'den'\n[tv.den]\nkind = 'lg'\nhost = '" + lgOld + "'\nmac = '" + lg.DefaultMAC + "'\n"
			h.write(conf)
			must(t, os.MkdirAll(h.Path(keys), 0o700))
			h.File(keys+"/den.lg-client-key", "saved-pairing", 0o600)
			h.Stub("avahi-resolve", "exit 1")
			return h, conf
		},
		den: func(ip string) contract.Device { return tv("lg", ip, "knows=saved-pairing") }, other: func(ip string) contract.Device { return tv("lg", ip, "deny") },
		do:   []string{"-t", "den", "vol", "30"},
		gone: func(string) string { return strings.Replace(samsungGone, "den: ", "", 1) }} // (it's the only TV)
}

func managedSamsung() managedKind {
	return managedKind{kind: "samsung", was: samsungOld, is: samsungIP, mac: samsung.DefaultMAC, another: samsungOther,
		home: samsungHome,
		den: func(ip string) contract.Device {
			d := tv("samsung", ip)
			d.SSDP = moved().SSDP
			return d
		},
		other: anotherSamsung,
		do:    []string{"-t", "den", "vol", "30"},
		gone:  func(string) string { return samsungGone },
		sent: func(_ string, heard contract.Heard) string {
			if heard.TCP[8002]+heard.TCP[9197] != 0 {
				return "a connection to its remote or its volume"
			}
			return strings.Join(strings.Fields(strings.ReplaceAll(strings.Join(heard.HTTP, " "), "/api/v2/", "")), " ")
		}}
}

func managedAndroid() managedKind {
	var house *atvHouse
	before := 0 // the lines that the TVs at that address had heard before the other one was there
	return managedKind{kind: "androidtv", was: atvOld, is: atvIP, mac: atvremote.DefaultMAC, another: atvOther,
		home: func(t *testing.T) (*home, string) {
			house = androidHome(t)
			return house.home, house.before
		},
		den: func(ip string) contract.Device { return house.theDens(ip) },
		other: func(ip string) contract.Device {
			before = len(house.lines(ip))
			return house.other(ip)
		},
		do:   []string{"-t", "den", "key", "HOME"},
		gone: func(string) string { return atvGone },
		sent: func(ip string, _ contract.Heard) string { return strings.Join(house.lines(ip)[before:], " ") }}
}

// rewritten is the config once its dotfiles manager has written another one.
func (h *home) rewritten(text string) {
	h.t.Helper()
	store := h.Path("store")
	must(h.t, os.Chmod(store, 0o755))
	must(h.t, os.Remove(store+"/config"))
	must(h.t, os.WriteFile(store+"/config", []byte(text), 0o444))
	must(h.t, os.Chmod(store, 0o555))
}

// hears is something in the lab that hears every search of the network, and is no TV or speaker.
var hears = contract.Device{IP: "192.0.2.30", SSDP: []contract.SSDP{{ST: "urn:lab:service:none:1", Location: "/"}}, MDNS: [][]byte{{0}}}

func TestRelocation187BesideAConfigThatCantBeChanged(t *testing.T) {
	for _, k := range managedKinds() {
		t.Run(k.kind, func(t *testing.T) {
			h, conf := k.home(t)
			h.readOnly(conf)
			h.Stub("tv-screen", "exit 1")
			run := func(words []string, devices ...contract.Device) (r *contract.LabResult, searched bool) {
				t.Helper()
				r = h.lab.Rimokon(h.With("RIMOKON_NO_DISCOVERY="), append(devices, hears), words...)
				heard := r.Heard[hears.IP]
				return r, len(heard.SSDP)+len(heard.MDNS) > 0
			}
			done := func(what string, r *contract.LabResult) {
				t.Helper()
				if r.Code != 0 || r.Out != "" {
					t.Errorf("%s: exit %d, %q, %q", what, r.Code, r.Out, r.Err)
				}
				if strings.Contains(r.Err, "address") {
					t.Errorf("%s: it said %q", what, r.Err)
				}
			}

			h.macs(k.was, k.another, k.is, k.mac)
			r, searched := run(k.do, k.den(k.is))
			if done("moved", r); !searched {
				t.Error("the first command found it without a search, so this shows nothing")
			}
			if log := h.read(logFile); strings.Count(log, "has another address now; saved") != 1 || strings.Contains(log, k.mac) || strings.Contains(log, k.is) {
				t.Errorf("the log says %q", log)
			}
			for _, what := range []string{"the next command", "the one after it"} {
				r, searched = run(k.do, k.den(k.is))
				if done(what, r); searched {
					t.Errorf("%s searched the network", what)
				}
			}
			r, searched = run([]string{"status", "--all", "--json"}, k.den(k.is))
			if den := regexp.MustCompile(`\{"id":"den"[^{}]*`).FindString(r.Out); r.Code != 0 || searched || !strings.Contains(den, `"reachable":true`) {
				t.Errorf("a status: exit %d, a search: %v, %q, %q", r.Code, searched, r.Out, r.Err)
			}
			if h.conf() != conf {
				t.Errorf("the config is %q", h.conf())
			}

			// Another one gets that address: nothing but the question who it is goes to it
			h.macs(k.is, k.another)
			r, _ = run(k.do, k.other(k.is))
			if want(t, r, 1, "", k.gone(k.is)); k.sent != nil && k.sent(k.is, r.Heard[k.is]) != "" {
				t.Errorf("another one at the remembered address got %q", k.sent(k.is, r.Heard[k.is]))
			}

			// The config is corrected: that's where it is from now on, whatever was remembered
			h.rewritten(strings.Replace(conf, k.was, later, 1))
			h.macs(k.is, k.another, later, k.mac)
			r, searched = run(k.do, k.den(later), k.other(k.is))
			if done("corrected", r); searched {
				t.Error("with the address in the config corrected, a command searched the network")
			}
			asked := strings.Join(r.Heard[k.is].HTTP, " ")
			if k.sent != nil {
				asked += k.sent(k.is, r.Heard[k.is])
			}
			if asked != "" {
				t.Errorf("the remembered address was asked too: %q", asked)
			}
		})
	}
}

// Casting goes to the remembered address too, and stays with the TV's id.
func TestRelocation187CastingBesideAConfigThatCantBeChanged(t *testing.T) {
	eachKnown(t, func(t *testing.T, k knownKind) {
		if k.table != "tv" {
			t.Skip("it isn't cast to")
		}
		h, conf := knownHome(t, k, "")
		h.readOnly(conf)
		must(t, os.Remove(h.Path("bin/cast")))                                                   // the stand-in: this is the real one
		h.Stub("add", `"$1" cast add "$2"; code=$?; "$1" cast quit >/dev/null 2>&1; exit $code`) // the caster it started ends with it
		for i, searches := range []bool{true, false} {
			r := h.lab.Run(h.With("RIMOKON_NO_DISCOVERY=", "RIMOKON_TV=den"), []contract.Device{k.device(knownNew, k.id), hears},
				"add", h.Path("install/bin/rimokon"), "http://192.0.2.30/film.mp4")
			heard := r.Heard[hears.IP]
			if searched := len(heard.SSDP)+len(heard.MDNS) > 0; searched != searches || strings.Contains(r.Err, "another device") || h.conf() != conf {
				t.Errorf("cast %d: exit %d, a search: %v (%v), %q, %q; the config is %q", i, r.Code, searched, heard, r.Out, r.Err, h.conf())
			}
		}
	})
}

// Whoever writes the config is told the new address, in setup's words for what to add to it.
func TestRelocation187SetupSaysTheAddressToPutIntoAManagedConfig(t *testing.T) {
	k := knownKinds[0]
	h, conf := knownHome(t, k, "")
	h.readOnly(conf)
	want(t, h.lab.Rimokon(h.With("RIMOKON_NO_DISCOVERY="), []contract.Device{k.device(knownNew, k.id)}, k.says("vol", "30")...), 0, "", "")
	r := h.setup([]contract.Device{k.device(knownNew, k.id)}, nil)
	if _, add, _ := strings.Cut(r.Out, "merge these fields into any existing tables:\n"); !strings.Contains(add, "\n  [tv.den]\n  kind = '"+k.kind+"'\n  host = '"+knownNew+"'\n") || h.conf() != conf {
		t.Errorf("exit %d, %q, %q; the config is %q", r.Code, r.Out, r.Err, h.conf())
	}
}

// Setup finds a TV at its new address by itself. That the config already names it as the current one, which can't be
// changed there, doesn't stop setup.
func TestRelocation187SetupWithACurrentTVInAManagedConfig(t *testing.T) {
	k := knownKinds[0]
	h, conf := knownHome(t, k, "")
	conf = "default = 'den'\n" + conf
	h.readOnly(conf)
	r := h.setup([]contract.Device{k.device(knownNew, k.id)}, nil)
	ended(t, r)
	if !strings.Contains(r.Out, k.moved()) || !strings.Contains(r.Out, "\n  host = '"+knownNew+"'\n") || h.conf() != conf {
		t.Errorf("setup said %q, %q; the config is %q", r.Out, r.Err, h.conf())
	}
	again := h.lab.Rimokon(h.With("RIMOKON_NO_DISCOVERY="), []contract.Device{k.device(knownNew, k.id), hears}, "vol", "30")
	want(t, again, 0, "", "")
	if heard := again.Heard[hears.IP]; len(heard.SSDP)+len(heard.MDNS) > 0 {
		t.Error("the next command searched the network")
	}
}

// Setup asks for the name of an LG at a new address. With the one that the TV has already, it's that TV, and stays paired.
func TestRelocation187SetupOfAnLGByTheNameItHas(t *testing.T) {
	for name, readOnly := range map[string]bool{"a config": false, "one that can't be changed": true} {
		t.Run(name, func(t *testing.T) {
			k := managedLG()
			h, conf := k.home(t)
			h.macs(k.was, k.another, k.is, k.mac)
			if readOnly {
				h.readOnly(conf)
			}
			r := h.setup([]contract.Device{k.den(k.is)}, []contract.Answer{asked("(one word, like living_room) [lg] ", "den")})
			ended(t, r)
			if strings.Contains(r.Out, "Accept the pairing prompt") {
				t.Errorf("it was paired anew: %q", r.Out)
			}
			tvs := h.lab.Rimokon(h.Home, nil, "tvs")
			want(t, tvs, 0, "* den            lg         "+k.is+"       mac="+k.mac+"\n", "")
		})
	}
}
