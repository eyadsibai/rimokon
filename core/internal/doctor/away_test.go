package doctor

import (
	"os"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

// A TV or speaker that's reached over a remote route (#191). What can't work from here is said as that, and not as
// something to fix; and nothing is said to look for it, as that only reaches this computer's own network.

const awayTV = "[tv.box]\nkind = \"lg\"\nhost = \"192.0.2.10\"\n"

// through has this computer reach the TV over path, whatever its settings say of it.
func (l *lab) through(path route.Path) {
	l.path = func(host, setting string) route.Path {
		if host == "192.0.2.10" && setting == "" {
			return path
		}
		return route.To(host, setting)
	}
}

func TestTheRouteAwayFromHome(t *testing.T) {
	const (
		linux = "so casting files and the wireless screen don't work from here"
		mac   = "so casting files doesn't work from here"
		byTOM = "away from home, as remote = true in config.toml says, "
	)
	here := Check{Status: Warn, Detail: "remote = true in config.toml, but this computer is in the TV's own network now: casting files and the wireless screen are refused for nothing",
		Fix: "take remote = true out of [tv.box] in config.toml while you're at home"}
	hereOnAMac := here
	hereOnAMac.Detail = strings.Replace(here.Detail, "casting files and the wireless screen are", "casting files is", 1)
	for _, tc := range []struct {
		name, more string
		linux      bool
		ip         [2]string // what ip says, "" when it isn't asked
		path       route.Path
		want       Check
	}{
		{"its setting", "remote = true", true, [2]string{away, "wlan0"}, route.Direct, Check{Status: OK, Detail: byTOM + linux}},
		{"its setting, without ip", "remote = true", true, [2]string{}, route.Direct, Check{Status: OK, Detail: byTOM + linux}},
		{"its setting, at home over a VPN", "remote = true", true, [2]string{atHome, "tailscale0"}, route.Tailscale, Check{Status: OK, Detail: byTOM + linux}},
		{"its setting, and at home again", "remote = true", true, [2]string{atHome, "wlan0"}, route.Direct, here},
		{"a tailnet", "", true, [2]string{away, "tailscale0"}, route.Tailscale,
			Check{Status: OK, Detail: "through Tailscale (tailscale0); this computer isn't in the TV's network now, " + linux}},
		{"another VPN", "", true, [2]string{away, "wg0"}, route.Routed, Check{Status: OK, Detail: "through wg0; this computer isn't in the TV's network now, " + linux}},
		{"another router at home", "", true, [2]string{away, "wlan0"}, route.Unknown, Check{Status: OK, Detail: "through wlan0; this computer isn't in the TV's network now"}},
		{"a router at home with a tunnel", "remote = false", true, [2]string{away, "wg0"}, route.Direct,
			Check{Status: OK, Detail: "through wg0; this computer isn't in the TV's network now"}},
		{"a Mac, its setting", "remote = true", false, [2]string{}, route.Unknown, Check{Status: OK, Detail: byTOM + mac}},
		{"a Mac, its setting, and at home again", "remote = true", false, [2]string{}, route.Direct, hereOnAMac},
		{"a Mac at home", "", false, [2]string{}, route.Direct, Check{Status: OK, Detail: "in the TV's own network"}},
		// Its interface may have the VPN's name, though most are called utun. On Linux that's all without ip
		{"a Mac on a tailnet", "", false, [2]string{}, route.Tailscale, Check{Status: OK, Detail: "through Tailscale; this computer isn't in the TV's network now, " + mac}},
		{"a Mac on another VPN", "", false, [2]string{}, route.Routed, Check{Status: OK, Detail: "through a VPN; this computer isn't in the TV's network now, " + mac}},
		{"a tailnet, without ip", "", true, [2]string{}, route.Tailscale, Check{Status: OK, Detail: "through Tailscale; this computer isn't in the TV's network now, " + linux}},
		{"a Mac that can't tell", "", false, [2]string{}, route.Unknown, Check{Status: Skip, Detail: "this Mac isn't in the TV's own network now, and can't tell how it gets there",
			Fix: "if it's over a VPN such as Tailscale, set remote = true under [tv.box] in config.toml"}},
		{"a Mac that's told", "remote = false", false, [2]string{}, route.Unknown, Check{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := newLab(t, awayTV+tc.more+"\n")
			l.linux = tc.linux
			if tc.ip[0] != "" {
				l.ip(tc.ip[0], tc.ip[1])
			}
			l.through(tc.path)
			if tc.want != (Check{}) {
				tc.want.Group, tc.want.Title = "tv box", "route"
			}
			if got := l.check("tv box", "route"); got != tc.want {
				t.Errorf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

// Nobody can be told to look for the TV from here, or to wake it with a packet.
func TestATVAwayThatDoesntAnswer(t *testing.T) {
	for _, more := range []string{"remote = true\n", "remote = true\nmac = \"aa:bb:cc:dd:ee:01\"\n", "remote = true\nwake_relay = \"home-box\"\n", ""} {
		l := newLab(t, awayTV+more)
		l.through(route.Tailscale)
		c := l.check("tv box", "answers")
		wakes := strings.Contains(more, "wake_relay")
		if c.Status != Warn || !strings.Contains(c.Detail, "doesn't answer") || strings.Contains(c.Detail, "MAC") || strings.Contains(c.Fix, "rimokon setup") ||
			!strings.Contains(c.Fix, "can't look for it away from home") || strings.Contains(c.Fix, "rimokon -t box tv on") != wakes {
			t.Errorf("with %q: %+v", more, c)
		}
	}
	l := newLab(t, awayTV) // at home
	if c := l.check("tv box", "answers"); !strings.Contains(c.Fix, "rimokon setup") || strings.Contains(c.Fix, "away from home") {
		t.Errorf("at home: %+v", c)
	}
}

func TestWhatWakesATVAway(t *testing.T) {
	for more, want := range map[string]Check{
		"remote = true": {Status: Skip, Detail: "not from here: a wake packet only works on the TV's own network",
			Fix: "a computer at home can do it: set wake_relay (" + route.RelayGuide + ")"},
		"remote = true\nmac = \"aa:bb:cc:dd:ee:01\"": {Status: Skip, Detail: "not from here: a wake packet only works on the TV's own network",
			Fix: "a computer at home can do it: set wake_relay (" + route.RelayGuide + ")"},
		"remote = true\nwake_relay = \"home-box\"": {Status: OK, Detail: "by home-box, its wake_relay"},
		"": {Status: Warn, Detail: "no MAC address saved, so `rimokon tv on` can't wake it from standby", Fix: "run rimokon setup while the TV is on"},
	} {
		l := newLab(t, awayTV+more+"\n")
		l.open["192.0.2.10:3001"] = true
		want.Group, want.Title = "tv box", "can be woken"
		if c := l.check("tv box", "can be woken"); c != want {
			t.Errorf("with %q:\ngot  %+v\nwant %+v", more, c, want)
		}
	}
}

// The firewall only matters to a TV that fetches from this computer.
func TestTheFirewallAndATVAway(t *testing.T) {
	for _, more := range []string{"remote = true\n", ""} {
		l := newLab(t, awayTV+more)
		l.tools["ufw"], l.tools["sunshine"] = true, true
		l.write(l.root+"/etc/ufw/user.rules", "### tuple ### allow any 8765 0.0.0.0/0 any 192.0.2.11 in\n")
		l.write(os.Getenv("HOME")+sunshine, "")
		for _, group := range []string{"casting", "screen"} {
			if c := l.check(group, "firewall lets box in"); (c == Check{}) != (more != "") {
				t.Errorf("%s with %q: %+v", group, more, c)
			}
		}
	}
}

func TestASpeakerAwayThatDoesntAnswer(t *testing.T) {
	for more, away := range map[string]bool{"remote = true\n": true, "": false} {
		l := newLab(t, "[speaker.arc]\nkind = \"sonos\"\nhost = \"192.0.2.9\"\n"+more)
		c := l.check("speaker arc", "answers")
		if c.Status != Fail || strings.Contains(c.Fix, "rimokon setup") == away || strings.Contains(c.Fix, "away from home") != away {
			t.Errorf("with %q: %+v", more, c)
		}
	}
}
