//go:build linux || darwin

package setup

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

const (
	lgOld, lgOther = "192.0.2.11", "192.0.2.12"
	lgOtherMAC     = "02:00:00:00:00:99"
	webos          = "urn:lge-com:service:webos-second-screen:1"
)

// askedToRegister says of the simulated LG TVs at these addresses how often a client asked to be let in, with a key
// or for one, and the volume.
func askedToRegister(ips []string) int {
	for _, ip := range ips {
		r, err := (&http.Client{Transport: &http.Transport{}}).Get("http://" + ip + ":1817/_sim/state") // (no proxy)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		var st lg.State
		err = json.NewDecoder(r.Body).Decode(&st)
		r.Body.Close()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Printf("%s: %d, volume %d\n", ip, st.Registrations, st.Volume)
	}
	return 0
}

// A home with two LG TVs, and den has another address now. They both answer the search for LG TVs, the other one
// first, and only one of them has the name that every LG TV answers to. den gets the command, and the other one
// isn't asked for anything.
func TestRelocation187TheRightLGOfTwo(t *testing.T) {
	conf := func(host string) string {
		return "default = 'den'\n[tv.den]\nkind = 'lg'\nhost = '" + host + "'\nmac = '" + lg.DefaultMAC + "'\n"
	}
	for name, tc := range map[string]struct {
		other string // where the other one is
		named string // the address that the name leads to, "" for none
		late  string // den's answer to the search
		off   string // RIMOKON_NO_DISCOVERY
		found bool
	}{
		"the name is the other's":                       {lgOther, lgOther, "late=300ms", "", true},
		"the name and the old address are the other's":  {lgOld, lgOld, "late=300ms", "", true},
		"nobody has the name":                           {lgOther, "", "late=300ms", "", true},
		"a firewall keeps the answer to the search out": {lgOther, lgIP, "late=1m", "", true},
		"neither way finds it":                          {lgOld, lgOld, "late=1m", "", false},
		"discovery is off":                              {lgOld, lgIP, "late=0s", "1", false},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHome(t)
			h.write(conf(lgOld))
			must(t, os.MkdirAll(h.Path(keys), 0o700))
			h.File(keys+"/den.lg-client-key", "saved-pairing", 0o600)
			h.macs(lgIP, lg.DefaultMAC, tc.other, lgOtherMAC)
			h.Stub("avahi-resolve", `[ -n "`+tc.named+`" ] && printf '%s\t`+tc.named+`\n' "$3"`)
			h.Install("asked-to-register")
			h.Stub("moved", `"$1" -t den vol 30; code=$?; asked-to-register "$2" "$3"; exit $code`)
			hears := contract.Device{IP: "192.0.2.14", SSDP: []contract.SSDP{{ST: webos, Location: "http://192.0.2.14:1/"}}}
			r := h.lab.Run(h.With("RIMOKON_NO_DISCOVERY="+tc.off), []contract.Device{tv("lg", tc.other), tv("lg", lgIP, tc.late), hears},
				"moved", h.Path("install/bin/rimokon"), lgIP, tc.other)
			asked, code, host := "1, volume 30", 0, lgIP
			if !tc.found {
				asked, code, host = "0, volume 12", 1, lgOld
			}
			if r.Code != code || r.Out != lgIP+": "+asked+"\n"+tc.other+": 0, volume 12\n" {
				t.Errorf("exit %d, %q, %q", r.Code, r.Out, r.Err)
			}
			if h.conf() != conf(host) {
				t.Errorf("the config is %q", h.conf())
			}
			if !tc.found && !strings.Contains(r.Err, "another device answers at the TV's address. Run rimokon setup") {
				t.Errorf("it said %q", r.Err)
			}
			for _, s := range r.Heard[hears.IP].SSDP {
				if s.How != "multicast" || s.ST != webos || tc.off != "" {
					t.Errorf("a search by %s for %s", s.How, s.ST)
				}
			}
		})
	}
}
