//go:build linux

package status

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/drivers/androidtv/remotev2"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
	"github.com/eyadsibai/rimokon/core/internal/sim/firetv"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
	rokusim "github.com/eyadsibai/rimokon/core/internal/sim/roku"
	"github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

const (
	quiet    = "127.0.0.47"        // nothing answers there
	ownMAC   = "02:00:00:00:00:71" // the TV's own, as it's saved
	otherMAC = "02:00:00:00:00:72" // what another device's is
)

// whyNot is what status --json says of a TV beside what it shows: why it can't be controlled.
type whyNot struct {
	Reason    any    `json:"reason"` // nil: it doesn't say
	Paired    any    `json:"paired"`
	Reachable bool   `json:"reachable"`
	Power     string `json:"power"`
}

func asked(t *testing.T, h *contract.Home) (tv whyNot) {
	t.Helper()
	r := h.Rimokon("status", "--json")
	if r.Code != 0 || r.Err != "" {
		t.Fatalf("status --json: exit %d %q", r.Code, r.Err)
	}
	s := struct{ TV *whyNot }{&tv}
	must(t, json.Unmarshal([]byte(r.Out), &s))
	return tv
}

// only is a home whose one TV is living, of this kind, with these settings.
func only(t *testing.T, kind string, settings ...string) *contract.Home {
	t.Helper()
	h := contract.New(t)
	h.ConfigTOML("default = 'living'\n[tv.living]\nkind = '" + kind + "'\n" + strings.Join(settings, "\n") + "\n")
	return h
}

func at(host string) string { return "host = '" + host + "'" }

// neighbour has this computer's neighbour table give another device's MAC address for whatever it has reached.
func neighbour(h *contract.Home) {
	h.Stub("ip", `echo "$3 dev lan0 lladdr `+otherMAC+` REACHABLE"`)
}

func samsungAt(t *testing.T, opts samsung.Options) *contract.Sim {
	t.Helper()
	opts.Host = contract.Loopback(t, samsung.Ports...)
	return contract.NewSim(t, func() (contract.Simulator, error) { return samsung.Start(opts) })
}

// android is a home that has a certificate to pair Android TVs with, and a TV that knows it or doesn't.
func android(t *testing.T, knows bool, settings ...string) (*contract.Home, *contract.Sim) {
	t.Helper()
	cert, key, err := remotev2.MakeIdentity("Rimokon")
	must(t, err)
	opts := atvremote.Options{Host: contract.Loopback(t)}
	if knows {
		b, _ := pem.Decode(cert)
		c, err := x509.ParseCertificate(b.Bytes)
		must(t, err)
		opts.Paired = []*x509.Certificate{c}
	}
	port := 0
	sim := contract.NewSim(t, func() (contract.Simulator, error) {
		s, err := atvremote.Start(opts)
		if err == nil {
			port = s.APIPort()
		}
		return s, err
	})
	h := only(t, "androidtv", append([]string{at(sim.Host()), fmt.Sprintf("api_port = %d", port)}, settings...)...)
	must(t, os.MkdirAll(h.Path("config/rimokon/keys"), 0o700))
	h.File("config/rimokon/keys/androidtv-cert.pem", string(cert), 0o600)
	h.File("config/rimokon/keys/androidtv-key.pem", string(key), 0o600)
	return h, sim
}

// fireTV is a home and its Fire TV, which has allowed this computer.
func fireTV(t *testing.T) (*contract.Home, *firetv.Sim) {
	t.Helper()
	sim, err := firetv.Start(firetv.Options{Host: contract.Loopback(t), Port: firetv.FreePort, DIALPort: firetv.FreePort, SSDPPort: firetv.FreePort,
		TV: to{"prompt": firetv.Allowed}})
	must(t, err)
	t.Cleanup(func() { sim.Close() })
	h := only(t, "firetv", at(sim.Host()), fmt.Sprintf("api_port = %d", sim.Port()))
	if r := h.Rimokon("pair"); r.Code != 0 {
		t.Fatalf("pair: exit %d %q", r.Code, r.Err)
	}
	return h, sim
}

func roku(t *testing.T, settings ...string) (*contract.Home, *rokusim.Sim) {
	t.Helper()
	sim, err := rokusim.Start(rokusim.Options{Host: contract.Loopback(t), Port: rokusim.FreePort, SSDPPort: rokusim.FreePort})
	must(t, err)
	t.Cleanup(func() { sim.Close() })
	return only(t, "roku", append([]string{at(sim.Host()), fmt.Sprintf("api_port = %d", sim.Port())}, settings...)...), sim
}

// A TV that can't be controlled comes with the reason in status --json, which each remote says in words of its own
// (#185): another device at its address isn't a TV that's off, nor is one that this computer isn't paired with.
func TestStatusSaysWhyATVCantBeControlled(t *testing.T) {
	for _, c := range []struct {
		name string
		tv   func(t *testing.T) *contract.Home
		want whyNot
	}{
		{"lg, on", func(t *testing.T) *contract.Home {
			f := forgets(t, "lg", to{})
			f.sim.Set(to{"pairing": "accept"})
			f.run(0, "pair")
			return f.Home
		}, whyNot{nil, nil, true, "Active"}},
		{"lg, off", func(t *testing.T) *contract.Home {
			f := forgets(t, "lg", to{})
			f.sim.Set(to{"power": "off"})
			return f.Home
		}, whyNot{"unreachable", nil, false, ""}},
		{"lg, nowhere", func(t *testing.T) *contract.Home { return only(t, "lg", at(quiet), "mac = '"+ownMAC+"'") },
			whyNot{"unreachable", nil, false, ""}},
		{"lg, looked for", func(t *testing.T) *contract.Home { return only(t, "lg", "mac = '"+ownMAC+"'") },
			whyNot{"searching", nil, false, ""}},
		{"lg, another device there", func(t *testing.T) *contract.Home {
			f := forgets(t, "lg", to{})
			f.ConfigTOML("default = 'living'\n[tv.living]\nkind = 'lg'\n" + at(f.host) + "\nmac = '" + ownMAC + "'\n")
			neighbour(f.Home)
			return f.Home
		}, whyNot{"another_device", nil, false, ""}},
		{"lg, never paired", func(t *testing.T) *contract.Home { h, _ := unpaired(t, "lg"); return h },
			whyNot{"not_paired", false, false, ""}},
		{"lg, no longer paired", func(t *testing.T) *contract.Home { return forgets(t, "lg", to{}).Home },
			whyNot{"pairing_refused", false, false, ""}},
		{"lg, on, and it won't say what it shows", func(t *testing.T) *contract.Home {
			f := forgets(t, "lg", to{})
			f.sim.Set(to{"pairing": "accept"})
			f.run(0, "pair")
			f.sim.Set(to{"errors": to{"ssap://com.webos.applicationManager/getForegroundAppInfo": "401 denied"}})
			return f.Home
		}, whyNot{"other", nil, false, "Active"}},
		{"lg at an address given, never paired", func(t *testing.T) *contract.Home {
			if contract.OneLoopback() {
				t.Skip(contract.TwoSimulators)
			}
			f := forgets(t, "lg", to{})
			f.sim.Set(to{"pairing": "accept"})
			f.run(0, "pair") // the one saved
			other := contract.NewSim(t, func() (contract.Simulator, error) {
				return lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...), Pairing: "deny"})
			})
			return f.With("RIMOKON_LG_HOST=" + other.Host())
		}, whyNot{"not_paired", false, false, ""}},

		{"samsung, in standby", func(t *testing.T) *contract.Home {
			sim := samsungAt(t, samsung.Options{})
			h := only(t, "samsung", at(sim.Host()))
			if r := h.Rimokon("pair"); r.Code != 0 {
				t.Fatalf("pair: exit %d %q", r.Code, r.Err)
			}
			sim.Set(to{"power": "standby"})
			return h
		}, whyNot{"off", nil, false, "standby"}},
		{"samsung, in standby and never paired", func(t *testing.T) *contract.Home {
			sim := samsungAt(t, samsung.Options{})
			sim.Set(to{"power": "standby"})
			return only(t, "samsung", at(sim.Host()))
		}, whyNot{"not_paired", false, false, "standby"}},
		{"samsung, nowhere", func(t *testing.T) *contract.Home { return only(t, "samsung", at(quiet)) },
			whyNot{"unreachable", nil, false, ""}},
		{"samsung, silent", func(t *testing.T) *contract.Home {
			sim := samsungAt(t, samsung.Options{})
			sim.Set(to{"silent": []string{"rest"}})
			return only(t, "samsung", at(sim.Host()))
		}, whyNot{"unreachable", nil, false, ""}},
		{"samsung, another device there", func(t *testing.T) *contract.Home {
			h := only(t, "samsung", at(samsungAt(t, samsung.Options{MAC: otherMAC}).Host()), "mac = '"+ownMAC+"'")
			neighbour(h)
			return h
		}, whyNot{"another_device", nil, false, ""}},
		{"samsung, no longer paired", func(t *testing.T) *contract.Home {
			f := forgets(t, "samsung", to{})
			f.looks() // it's heard from the remote's connection, which a status doesn't open
			return f.Home
		}, whyNot{"pairing_refused", false, true, "on"}},

		{"androidtv, on", func(t *testing.T) *contract.Home { h, _ := android(t, true); return h }, whyNot{nil, nil, true, "Active"}},
		{"androidtv, in standby", func(t *testing.T) *contract.Home {
			h, sim := android(t, true)
			sim.Set(to{"power": "standby"})
			return h
		}, whyNot{"off", nil, false, "Standby"}},
		{"androidtv, nowhere", func(t *testing.T) *contract.Home {
			h, _ := android(t, true)
			h.ConfigTOML("default = 'living'\n[tv.living]\nkind = 'androidtv'\n" + at(quiet) + "\n")
			return h
		}, whyNot{"unreachable", nil, false, ""}},
		{"androidtv, another device there", func(t *testing.T) *contract.Home { h, _ := android(t, true, "mac = '"+ownMAC+"'"); return h },
			whyNot{"another_device", nil, false, ""}},
		// Its certificate is for every Android TV, so one that's there says nothing about this TV
		{"androidtv, never paired, and another is", func(t *testing.T) *contract.Home { h, _ := android(t, false); return h },
			whyNot{"not_paired", false, false, ""}},
		{"androidtv, no longer paired", func(t *testing.T) *contract.Home {
			h, sim := android(t, true)
			if tv := asked(t, h); !tv.Reachable {
				t.Fatalf("a paired TV: %+v", tv)
			}
			sim.Set(to{"forget_client": true})
			return h
		}, whyNot{"pairing_refused", false, false, ""}},

		// (another Fire TV at the address is told by this computer's neighbour table: see contract/setup, relocation)
		{"firetv, on", func(t *testing.T) *contract.Home { h, _ := fireTV(t); return h }, whyNot{nil, nil, true, "Active"}},
		{"firetv, asleep", func(t *testing.T) *contract.Home {
			h, sim := fireTV(t)
			must(t, sim.Set(to{"power": "Asleep"}))
			return h
		}, whyNot{"off", nil, false, "Standby"}},
		{"firetv, nowhere", func(t *testing.T) *contract.Home { return only(t, "firetv", at(quiet)) }, whyNot{"unreachable", nil, false, ""}},
		{"firetv, its debugging switched off", func(t *testing.T) *contract.Home {
			h, sim := fireTV(t)
			must(t, sim.Set(to{"debugging": false}))
			return h
		}, whyNot{"unreachable", nil, false, ""}},
		{"firetv, never allowed this computer", func(t *testing.T) *contract.Home {
			h, _ := fireTV(t)
			must(t, os.Remove(h.Path("config/rimokon/keys/living.firetv-adb-key")))
			return h
		}, whyNot{"not_paired", false, false, ""}},
		{"firetv, has forgotten this computer", func(t *testing.T) *contract.Home {
			h, sim := fireTV(t)
			must(t, sim.Set(to{"forget": true}))
			return h
		}, whyNot{"pairing_refused", false, false, ""}},

		{"roku, in standby", func(t *testing.T) *contract.Home {
			h, sim := roku(t)
			must(t, sim.Set(to{"power": "DisplayOff"}))
			return h
		}, whyNot{"off", nil, false, "standby"}},
		{"roku, nowhere", func(t *testing.T) *contract.Home { return only(t, "roku", at(quiet)) }, whyNot{"unreachable", nil, false, ""}},
		{"roku, another there", func(t *testing.T) *contract.Home { h, _ := roku(t, "mac = '"+ownMAC+"'"); return h },
			whyNot{"another_device", nil, false, ""}},
		{"roku, its control by apps switched off", func(t *testing.T) *contract.Home {
			h, sim := roku(t)
			must(t, sim.Set(to{"control": "disabled"}))
			return h
		}, whyNot{"other", nil, false, ""}},

		{"dlna, nowhere", func(t *testing.T) *contract.Home { return only(t, "dlna", at(quiet)) }, whyNot{"unreachable", nil, false, ""}},
		{"chromecast, nowhere", func(t *testing.T) *contract.Home { return only(t, "chromecast", at(quiet)) },
			whyNot{"unreachable", nil, false, ""}},
		{"chromecast, without an address", func(t *testing.T) *contract.Home { return only(t, "chromecast") },
			whyNot{"other", nil, false, ""}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := asked(t, c.tv(t)); got != c.want {
				t.Errorf("it says %+v, want %+v", got, c.want)
			}
		})
	}
}
