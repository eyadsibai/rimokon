//go:build linux || darwin

package setup

import (
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// Two LG TVs, den saved with its MAC address and no host, and the other is the one that answers
// to the name every LG TV has (#834). In the lab, whose addresses the search may ask about.
// While den is off the other one isn't taken for it, and once it's on it's found among the two (#187).
func TestLG_SavedWithOnlyItsMAC(t *testing.T) {
	const (
		denIP  = "192.0.2.9"
		prompt = "Accept the pairing prompt on the TV...\n"
		conf   = "default = 'den'\n[tv.den]\nkind = 'lg'\nmac = '" + lg.DefaultMAC + "'\n"
	)
	h := newHome(t)
	h.write(conf)
	home := h.With("RIMOKON_NO_DISCOVERY=", "RIMOKON_TEST_NO_WOL=1")
	other := tv("lg", lgIP)
	on := []contract.Device{other}
	rimokon := func(args ...string) *contract.LabResult { return h.lab.Rimokon(home, on, args...) }
	named := func(ip string) { h.Stub("avahi-resolve", `printf '%s\t`+ip+`\n' "$3"`) }
	table := func(macs string) { h.Stub("ip", `[ "$1 $2" = "neigh show" ] || exit 1; case "$3" in `+macs+` esac`) }
	h.Stub("arp", "exit 1")
	named(lgIP)
	table(denIP + `) echo "$3 dev lan0 lladdr ` + lg.DefaultMAC + ` REACHABLE" ;; ` + lgIP + `) echo "$3 dev lan0 lladdr 02:00:00:00:00:99 REACHABLE" ;;`)
	refused := "rimokon: an LG TV answers at " + lgIP + ", but its MAC address isn't this TV's; if it's the same TV, set tv.den.host in " + h.Path(config) + "\n"
	want(t, rimokon("vol", "30"), 1, "", refused)
	want(t, rimokon("tv", "host"), 1, "", refused)
	if got, keys := h.conf(), h.keyFiles(); got != conf || len(keys) > 0 {
		t.Errorf("the config is %q, the keys %q", got, keys)
	}
	// It's woken by its MAC address, whoever answers
	if r := rimokon("on"); r.Code != 0 || !strings.HasPrefix(r.Out, "wake packet sent ") || r.Err != "" {
		t.Errorf("on: exit %d, stdout %q, stderr %q", r.Code, r.Out, r.Err)
	}
	// The TV itself is taken, and its address saved: by its answer to the search, and by the name when a
	// firewall keeps that answer out
	for name, tc := range map[string]struct {
		den  contract.Device
		name string
	}{
		"search": {tv("lg", denIP), lgIP}, "name": {tv("lg", denIP, "late=1m"), denIP},
	} {
		h.write(conf)
		named(tc.name)
		on = []contract.Device{tc.den, other}
		want(t, rimokon("vol", "30"), 0, "", prompt)
		if got := h.conf(); !strings.Contains(got, "host = '"+denIP+"'") {
			t.Errorf("%s: the config is %q", name, got)
		}
	}
}

// One whose MAC address isn't known is taken, as ever.
func TestLG_SavedWithOnlyItsMACAndTheOnesFoundUnknown(t *testing.T) {
	h := newHome(t)
	h.write("default = 'den'\n[tv.den]\nkind = 'lg'\nmac = '" + lg.DefaultMAC + "'\n")
	h.Stub("avahi-resolve", `printf '%s\t`+lgIP+`\n' "$3"`)
	h.Stub("ip", "exit 0")
	h.Stub("arp", "exit 1")
	want(t, h.lab.Rimokon(h.With("RIMOKON_NO_DISCOVERY="), []contract.Device{tv("lg", lgIP)}, "vol", "30"), 0, "", "Accept the pairing prompt on the TV...\n")
}
