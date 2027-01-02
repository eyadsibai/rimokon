//go:build linux || darwin

package setup

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

// noted is what adds a line to file for each token a simulated TV is shown, nil without one.
func noted(file string) (func(token string), error) {
	if file == "" {
		return nil, nil
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	return func(token string) { fmt.Fprintln(f, token) }, nil
}

const samsungCable = "02:00:00:00:00:33" // the den's TV's other MAC address

// den is the den's TV at this address, which knows its saved token, and notes the tokens it's shown.
func (h *home) den(ip string) contract.Device {
	d := tv("samsung", ip, "token=saved-token", "heard="+h.Path("shown"))
	d.SSDP = []contract.SSDP{{ST: samsungST, Location: "/", Server: "Samsung"}}
	return d
}

// shown are the tokens that the den's TV was shown since the last time.
func (h *home) shown() string {
	h.t.Helper()
	b, err := os.ReadFile(h.Path("shown"))
	if os.IsNotExist(err) {
		return ""
	}
	must(h.t, err)
	must(h.t, os.Remove(h.Path("shown")))
	return string(b)
}

// cards has the neighbour table give these MAC addresses, by address.
func (h *home) cards(macs map[string]string) {
	h.t.Helper()
	var cases strings.Builder
	for ip, mac := range macs {
		fmt.Fprintf(&cases, "%s) echo \"$3 dev lan0 lladdr %s REACHABLE\";;\n", ip, mac)
	}
	h.Stub("ip", "case \"$3\" in\n"+cases.String()+"esac")
}

// A TV that's plugged into a cable has another MAC address, and so often gets another address too. It isn't followed
// there, and is shown no token, as anything can say that it's the TV. Setup knows it by its Wi-Fi's MAC address and
// asks. After that it's followed from the one to the other, without pairing it again.
func TestToken901ASamsungThatMovedToACable(t *testing.T) {
	h, before := samsungHome(t)
	h.cards(map[string]string{samsungOld: samsung.DefaultMAC, samsungIP: samsungCable})
	key := func(when, at string, code int, shown string) {
		t.Helper()
		r := h.lab.Rimokon(h.With("RIMOKON_NO_DISCOVERY="), []contract.Device{h.den(at)}, "-t", "den", "key", "up")
		if r.Code != code || (r.Err == "") != (code == 0) {
			t.Errorf("%s: exit %d, %q, %q", when, r.Code, r.Out, r.Err)
		}
		if got := h.shown(); got != shown {
			t.Errorf("%s: the TV was shown %q, want %q", when, got, shown)
		}
	}
	key("on Wi-Fi", samsungOld, 0, "saved-token\n")
	key("on the cable", samsungIP, 1, "")
	if h.conf() != before {
		t.Errorf("the config is %q", h.conf())
	}

	r := h.setup([]contract.Device{h.den(samsungIP)}, []contract.Answer{asked("Is it 'den'? [y/N] ", "y")})
	if r.Code != 0 || !strings.Contains(r.Out, samsungIP+" gives the ID of 'den', but its MAC address isn't the one saved.") ||
		!strings.Contains(r.Out, "'den' has another address now: "+samsungIP+" (it was "+samsungOld+")") {
		t.Errorf("setup: exit %d, %q, %q", r.Code, r.Out, r.Err)
	}
	after := strings.Replace(strings.Replace(before, samsungOld, samsungIP, 1), "'attic'", "'den'", 1)
	if got := h.shown(); got != "saved-token\n" || h.conf() != after || h.read(samsungKey) != "saved-token" {
		t.Errorf("setup: the TV was shown %q, the config is %q, the token %q", got, h.conf(), h.read(samsungKey))
	}

	key("on the cable, confirmed", samsungIP, 0, "saved-token\n")
	key("back on Wi-Fi", samsungOld, 0, "saved-token\n")
	if want := strings.Replace(after, samsungIP, samsungOld, 1); h.conf() != want {
		t.Errorf("back on Wi-Fi the config is %q", h.conf())
	}
	key("on the cable again", samsungIP, 0, "saved-token\n")
	if h.conf() != after {
		t.Errorf("on the cable again the config is %q", h.conf())
	}
	key("on Wi-Fi once more", samsungOld, 0, "saved-token\n")
	r = h.setup([]contract.Device{h.den(samsungIP)}, none) // it knows the TV on the cable too now
	if r.Code != 0 || strings.Contains(r.Out, "[y/N]") || h.conf() != after {
		t.Errorf("setup once it's confirmed: exit %d, %q, %q; the config is %q", r.Code, r.Out, r.Err, h.conf())
	}
}

// What took the TV's address, and says that it's the TV, is shown no token: the TV is looked for, and gets the key
// where it is now.
func TestToken901TheTVIsFoundBehindWhatPosesAsIt(t *testing.T) {
	for name, found := range map[string]bool{"the TV is elsewhere": true, "the TV is off": false} {
		t.Run(name, func(t *testing.T) {
			h, before := samsungHome(t)
			posing := anotherSamsung(samsungOld)
			posing.Pages["/api/v2/"] = contract.Page{Body: strings.Replace(posing.Pages["/api/v2/"].Body, samsungOther, samsung.DefaultMAC, 1)}
			devices := []contract.Device{posing}
			if found {
				devices = append(devices, h.den(samsungIP))
			}
			r := h.lab.Rimokon(h.With("RIMOKON_NO_DISCOVERY="), devices, "-t", "den", "key", "up")
			if n := r.Heard[samsungOld].TCP[8002]; n != 0 {
				t.Errorf("its remote's port was connected to %d times", n)
			}
			if found {
				want(t, r, 0, "", "")
				if got := h.shown(); got != "saved-token\n" || h.conf() != strings.Replace(before, samsungOld, samsungIP, 1) {
					t.Errorf("the TV was shown %q, the config is %q", got, h.conf())
				}
				return
			}
			if r.Code != 1 || !strings.Contains(r.Err, "run rimokon setup to confirm it") || h.conf() != before {
				t.Errorf("exit %d, %q, %q; the config is %q", r.Code, r.Out, r.Err, h.conf())
			}
		})
	}
}
