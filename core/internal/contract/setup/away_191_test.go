//go:build linux || darwin

package setup

import (
	"encoding/json"
	"image"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
	"github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

// A TV away from home (#191): one with remote = true, or one that this computer reaches through a tunnel
// of its own. The lab has a tailnet (contract.LabTailnet) and a VPN (contract.LabVPN).

// awayTV is the settings of a TV called den.
func awayTV(kind, host string, more ...string) string {
	return "default = 'den'\n[tv.den]\nkind = '" + kind + "'\nhost = '" + host + "'\n" + strings.Join(append(more, ""), "\n")
}

// online is the home with the search on, as people have it.
func (h *home) online() *contract.Home { return h.With("RIMOKON_NO_DISCOVERY=") }

// aways are the ways to a TV away from home: the address, and what the settings say of it.
var aways = []struct{ name, host, setting string }{
	{"its setting", lgIP, "remote = true"},
	{"a tailnet", contract.LabTailnet, ""},
	{"a VPN", contract.LabVPN, ""},
}

const awayMAC = "mac = '" + lg.DefaultMAC + "'"

// What a TV would fetch from this computer: a page, a test pattern, a message's picture. It's refused with the
// reason before anything is made for it, and before the TV is asked a thing.
func TestAwayNothingIsMadeForATVThatCantFetchIt(t *testing.T) {
	h := newHome(t)
	h.Stub("avahi-resolve", "exit 1") // an LG TV is looked for by its name at home
	h.Stub("ffmpeg", `echo ran >>"$HOME/ffmpeg-runs"; exit 1`)
	must(t, os.Mkdir(h.Path("photos"), 0o700))
	photo, err := os.Create(filepath.Join(h.Path("photos"), "one.png"))
	must(t, err)
	must(t, png.Encode(photo, image.NewGray(image.Rect(0, 0, 8, 8))))
	must(t, photo.Close())
	wants := map[string][]string{"present": {"present", "den", h.Path("photos")}, "test-screen": {"test-screen"}, "message": {"message", "Dinner"}}
	made := func() bool {
		ran := h.lines("ffmpeg-runs") != nil
		os.Remove(h.Path("ffmpeg-runs"))
		return ran
	}
	for _, way := range aways {
		t.Run(way.name, func(t *testing.T) {
			h.write(awayTV("lg", way.host, way.setting))
			there := []contract.Device{{IP: way.host, TCP: []int{3000, 3001}}}
			for name, words := range wants {
				r := h.lab.Rimokon(h.online(), there, words...)
				if r.Code != 1 || !strings.Contains(r.Err, ": this TV uses a remote route. Run Rimokon at home to serve files") || strings.Count(r.Err, "\n") != 1 {
					t.Errorf("%s: exit %d, stdout %q, stderr %q", name, r.Code, r.Out, r.Err)
				}
				if made() {
					t.Errorf("%s: it was made first", name)
				}
				if heard := r.Heard[way.host].TCP; heard[3000]+heard[3001] > 0 {
					t.Errorf("%s: the TV was asked first: %v", name, heard)
				}
			}
		})
	}
	// The owner says that this TV reaches this computer: nothing is refused for the way to it
	h.write(awayTV("lg", contract.LabTailnet, "remote = false"))
	for name, words := range wants {
		r := h.lab.Rimokon(h.online(), nil, words...)
		if ran := made(); strings.Contains(r.Err, "remote route") || name == "present" && !ran {
			t.Errorf("%s at home: exit %d, stdout %q, stderr %q", name, r.Code, r.Out, r.Err)
		}
	}
	// Of several, the one is named
	h.write(awayTV("lg", contract.LabTailnet) + "[tv.hall]\nkind = 'dlna'\nhost = '192.0.2.9'\n")
	if r := h.lab.Rimokon(h.online(), nil, "present", "hall,den", h.Path("photos")); r.Code != 1 || !strings.Contains(r.Err, ": den: this TV uses a remote route") || made() {
		t.Errorf("two TVs: exit %d, stdout %q, stderr %q", r.Code, r.Out, r.Err)
	}
}

// A Roku is only controlled: it can't be cast to from home either. That's the reason it gives then, wherever it is,
// as it wouldn't help to run Rimokon at home.
func TestAwayARokuSaysWhatItCantDo(t *testing.T) {
	h := newHome(t)
	h.File("film.mp4", "x", 0o600)
	for _, words := range [][]string{{"cast", h.Path("film.mp4")}, {"cast", "https://films.example/a.mp4"}, {"cast", "https://youtu.be/dQw4w9WgXcQ"},
		{"message", "Dinner"}, {"test-screen"}, {"present", "den", h.Path()}} {
		h.write(awayTV("roku", lgIP))
		home := h.lab.Rimokon(h.online(), nil, words...)
		if home.Code == 0 || strings.Contains(home.Err, "remote route") || !strings.Contains(home.Err, "can't") && !strings.Contains(home.Err, "cannot") {
			t.Fatalf("%q at home: exit %d, stdout %q, stderr %q", words, home.Code, home.Out, home.Err)
		}
		for _, way := range aways {
			h.write(awayTV("roku", way.host, way.setting))
			if r := h.lab.Rimokon(h.online(), nil, words...); r.Code != home.Code || r.Err != home.Err {
				t.Errorf("%q, away by %s: exit %d, stderr %q; at home %d, %q", words, way.name, r.Code, r.Err, home.Code, home.Err)
			}
		}
	}
}

// A broadcast leaves out a TV that's away, and its plan says so, also when only the TV's address shows it.
func TestAwayABroadcastLeavesItOut(t *testing.T) {
	h := newHome(t)
	must(t, os.Remove(h.Path("bin", "cast"))) // the caster itself, which no device hears here
	h.File("film.mp4", "x", 0o600)
	plan := regexp.MustCompile(`\n  tv den \(lg\); [^\n]*; unsupported\n    skipped: it's reached over a remote route\n  tv hall \(dlna\); [^\n]*; supported\n`)
	for _, way := range aways {
		t.Run(way.name, func(t *testing.T) {
			h.write(awayTV("lg", way.host, way.setting) + "[tv.hall]\nkind = 'dlna'\nhost = '192.0.2.9'\n")
			if r := h.lab.Rimokon(h.online(), nil, "cast", "--to", "den", h.Path("film.mp4")); r.Code != 1 || !strings.Contains(r.Err, "skipping den: it's reached over a remote route\n") {
				t.Errorf("exit %d, stdout %q, stderr %q", r.Code, r.Out, r.Err)
			}
			for _, to := range [][]string{{"--to", "den,hall"}, {"--all"}} {
				if r := h.lab.Rimokon(h.online(), nil, append([]string{"cast", "--plan", h.Path("film.mp4")}, to...)...); !plan.MatchString(r.Out) {
					t.Errorf("%q: exit %d, stdout %q, stderr %q", to, r.Code, r.Out, r.Err)
				}
			}
		})
	}
}

// What can't be cast to from here says so in the list of TVs too, where a page finds the others; and what's
// left for it. A router at home may carry a tunnel's packets back, which the owner says.
func TestAwayTVsInTheStatus(t *testing.T) {
	h := newHome(t)
	h.Stub("avahi-resolve", "exit 1")
	h.Stub("tv-screen", "exit 1")
	h.write("default = 'home'\n" +
		"[tv.home]\nkind = 'lg'\nhost = '" + lgIP + "'\n" +
		"[tv.tailnet]\nkind = 'lg'\nhost = '" + contract.LabTailnet + "'\n" +
		"[tv.vpn]\nkind = 'samsung'\nhost = '" + contract.LabVPN + "'\n" +
		"[tv.said]\nkind = 'chromecast'\nhost = '192.0.2.11'\nremote = true\n" +
		"[tv.routed]\nkind = 'lg'\nhost = '192.0.2.130'\nremote = false\n" +
		"[tv.stick]\nkind = 'roku'\nhost = '" + contract.LabVPN + "'\n")
	lists := map[string]bool{"home": true, "tailnet": false, "vpn": false, "said": false, "routed": true, "stick": false}
	yes, no := true, false
	for name, want := range map[string]struct {
		via     string
		canLink *bool // only said of one that's away
	}{"home": {}, "tailnet": {"tailscale", &yes}, "vpn": {"routed", &yes}, "said": {"routed", &yes}, "routed": {}, "stick": {"routed", &no}} {
		r := h.lab.Rimokon(h.online(), nil, "-t", name, "status", "--json")
		var said struct {
			TV struct {
				Via     string
				CanCast bool  `json:"can_cast"`
				CanLink *bool `json:"can_link"`
			}
			TVs []struct {
				ID      string
				CanCast bool `json:"can_cast"`
			}
		}
		if err := json.Unmarshal([]byte(r.Out), &said); r.Code != 0 || err != nil {
			t.Fatalf("%s: exit %d, stdout %q, stderr %q: %v", name, r.Code, r.Out, r.Err, err)
		}
		if said.TV.Via != want.via || said.TV.CanCast != lists[name] || !reflect.DeepEqual(said.TV.CanLink, want.canLink) {
			t.Errorf("%s: %+v", name, said.TV)
		}
		got := map[string]bool{}
		for _, tv := range said.TVs {
			got[tv.ID] = tv.CanCast
		}
		if !maps.Equal(got, lists) {
			t.Errorf("%s: the TVs that can be cast to: %v, want %v", name, got, lists)
		}
	}
}

// A search only reaches this computer's own networks, so nothing goes out to an address on a tunnel.
func TestAwayNothingIsSearchedOnATunnel(t *testing.T) {
	h := newHome(t)
	h.write("")
	for _, host := range []string{contract.LabTailnet, contract.LabVPN} {
		r := h.lab.Rimokon(h.online(), []contract.Device{{IP: host, TCP: []int{3000, 3001}}}, "setup", host)
		want := "rimokon: " + host + " is on a remote route, where Rimokon can't find out what a device is. For a TV, give its kind: rimokon setup --remote " + host + " --kind <kind>\n"
		if r.Code != 1 || r.Out != "" || r.Err != want {
			t.Errorf("exit %d, stdout %q, stderr %q", r.Code, r.Out, r.Err)
		}
		if heard := r.Heard[host].TCP; r.UDPSent > 0 || heard[3000]+heard[3001] > 0 {
			t.Errorf("%s was searched: %d packets, connections %v", host, r.UDPSent, heard)
		}
	}
}

func TestAwayOnSaysHowToSetUpARelay(t *testing.T) {
	h := newHome(t)
	for _, way := range aways {
		t.Run(way.name, func(t *testing.T) {
			for _, mac := range []string{awayMAC, ""} { // a TV set up away from home has none
				h.write(awayTV("lg", way.host, mac, way.setting))
				r := h.lab.Rimokon(h.online(), nil, "on")
				if r.Code != 1 || !strings.Contains(r.Err, "wake_relay") || !strings.Contains(r.Err, "docs/using-beam.md#turn-a-tv-on-from-away") {
					t.Errorf("exit %d, stdout %q, stderr %q", r.Code, r.Out, r.Err)
				}
				if r.UDPSent > 0 {
					t.Errorf("%d packets went out", r.UDPSent)
				}
			}
		})
	}
	// The way out of a wrong guess: a router at home that carries the tunnel. (The lab has no way for a
	// broadcast to go, so it ends there.)
	h.write(awayTV("lg", contract.LabTailnet, awayMAC, "remote = false"))
	if r := h.lab.Rimokon(h.online(), nil, "on"); strings.Contains(r.Err, "remote route") || !strings.Contains(r.Err, "can't send the wake packet") {
		t.Errorf("at home: exit %d, stdout %q, stderr %q", r.Code, r.Out, r.Err)
	}
}

func TestAwayOnAsksTheRelay(t *testing.T) {
	h := newHome(t)
	h.Stub("ssh", `echo "$*" >>"$HOME/ssh-runs"; exit "$(cat "$HOME/ssh-exit")"`)
	relayed := func() []string {
		runs := h.lines("ssh-runs")
		os.Remove(h.Path("ssh-runs"))
		return runs
	}
	h.File("ssh-exit", "0", 0o600)
	for _, way := range aways {
		t.Run(way.name, func(t *testing.T) {
			h.write(awayTV("lg", way.host, awayMAC, way.setting, "wake_relay = 'home-box'"))
			for _, words := range [][]string{{"on"}, {"-t", "den", "tv", "on"}} { // the second is how the caster says it
				r := h.lab.Rimokon(h.online(), nil, words...)
				want(t, r, 0, "wake requested through the home relay\n", "")
				if runs := relayed(); len(runs) != 1 || !strings.HasSuffix(runs[0], "-- home-box rimokon -t '=den' on") {
					t.Errorf("%q: ssh ran with %q", words, runs)
				}
				if r.UDPSent > 0 {
					t.Errorf("%q: %d packets went out", words, r.UDPSent)
				}
			}
		})
	}
	// At home with the same settings, the packet goes from here
	h.write(awayTV("lg", lgIP, awayMAC, "wake_relay = 'home-box'"))
	if r := h.lab.Rimokon(h.online(), nil, "on"); !strings.Contains(r.Err, "can't send the wake packet") || relayed() != nil {
		t.Errorf("at home: exit %d, stdout %q, stderr %q", r.Code, r.Out, r.Err)
	}
	// What the relay couldn't do is this command's failure too
	h.File("ssh-exit", "1", 0o600)
	h.write(awayTV("lg", contract.LabTailnet, awayMAC, "wake_relay = 'home-box'"))
	r := h.lab.Rimokon(h.online(), nil, "on")
	want(t, r, 1, "", whole(`\w+: the wake relay couldn't turn the TV on\. Run rimokon -t den on there to see why: .*\n`))
}

// A device that moved isn't looked for away from home, as a search only reaches this computer's own network. The
// command says so, and what to do then. At home the same device is looked for.
func TestAwayAMovedDeviceIsntLookedFor(t *testing.T) {
	const cant = " If its address has changed, Rimokon can't look for it away from home. Put the new address in config.toml, as its host.\n"
	withMAC := func(kind, mac string) func(t *testing.T) *home {
		return func(t *testing.T) *home {
			h := newHome(t)
			h.write("default = 'den'\n[tv.den]\nkind = '" + kind + "'\nhost = '" + knownOld + "'\nmac = '" + mac + "'\n")
			return h
		}
	}
	type house struct {
		name  string
		home  func(t *testing.T) *home
		words [][]string
	}
	houses := []house{
		{"lg", func(t *testing.T) *home {
			h := withMAC("lg", lg.DefaultMAC)(t)
			must(t, os.MkdirAll(h.Path(keys), 0o700))
			h.File(keys+"/den.lg-client-key", "saved", 0o600)
			return h
		}, [][]string{{"vol", "30"}, {"key", "HOME"}, {"notify", "hello"}}},
		{"samsung", withMAC("samsung", samsung.DefaultMAC), [][]string{{"key", "HOME"}, {"open", "https://films.example/"}}},
		{"roku", withMAC("roku", "02:00:00:00:00:40"), [][]string{{"vol", "up"}, {"key", "HOME"}}},
		{"firetv", withMAC("firetv", knownMAC), [][]string{{"vol", "up"}, {"key", "HOME"}}},
		{"androidtv", func(t *testing.T) *home {
			h := androidHome(t)
			h.write(strings.Replace(h.before, atvOld, knownOld, 1))
			return h.home
		}, [][]string{{"vol", "up"}, {"key", "HOME"}}},
	}
	for _, k := range knownKinds {
		words := [][]string{{"vol", "30"}}
		if k.kind == "sonos" {
			words = append(words, []string{"sonos", "play"})
		}
		houses = append(houses, house{k.kind, func(t *testing.T) *home {
			h, _ := knownHome(t, k, "")
			return h
		}, words})
	}
	for _, tc := range houses {
		t.Run(tc.name, func(t *testing.T) {
			h := tc.home(t)
			h.Stub("avahi-resolve", `echo query >>"$HOME/queries"; exit 1`) // the search for an LG TV
			which := "-t"
			if strings.Contains(h.conf(), "[speaker.den]") {
				which = "-s"
			}
			run := func(words []string) (r *contract.LabResult, looked bool) {
				words = append([]string{which, "den"}, words...)
				if k := theDLNATV(); tc.name == k.kind { // each command asks such a TV at its address over UDP: a search is what another one hears
					r = h.lab.Rimokon(h.online(), []contract.Device{k.device(knownNew, k.other)}, words...)
					return r, len(k.searched(r.Heard[knownNew])) > 0
				}
				r = h.lab.Rimokon(h.online(), nil, words...)
				asked := len(h.lines("queries"))
				os.Remove(h.Path("queries"))
				return r, r.UDPSent+asked > 0
			}
			if r, looked := run(tc.words[0]); !looked || r.Code == 0 || strings.Contains(r.Err, "away from home") {
				t.Errorf("at home: looked for it: %v, exit %d, stderr %q", looked, r.Code, r.Err)
			}
			h.write(h.conf() + "remote = true\n")
			for _, words := range tc.words {
				if r, looked := run(words); looked || r.Code == 0 || !strings.HasSuffix(r.Err, cant) || strings.Count(r.Err, "\n") != 1 {
					t.Errorf("%q away from home: looked for it: %v, exit %d, stderr %q", words, looked, r.Code, r.Err)
				}
			}
			saved, last := strings.ReplaceAll(h.conf(), "remote = true\n", ""), tc.words[len(tc.words)-1]
			h.write(strings.ReplaceAll(saved, knownOld, contract.LabNobody))
			if r, _ := run(last); !strings.HasSuffix(r.Err, cant) {
				t.Errorf("%q where nothing answers: exit %d, stderr %q", last, r.Code, r.Err)
			}
			if !strings.Contains(saved, "mac = ") {
				return // who it is was learnt at its address, and is asked for only there
			}
			h.write(strings.ReplaceAll(saved, knownOld, contract.LabTailnet))
			if r, looked := run(tc.words[0]); looked || !strings.HasSuffix(r.Err, cant) {
				t.Errorf("on a tailnet: looked for it: %v, exit %d, stderr %q", looked, r.Code, r.Err)
			}
		})
	}
}
