// Package route describes how the selected TV can be reached. It never
// resolves a name just to guess the route, or sends a network probe.
package route

import (
	"errors"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync/atomic"
)

// Path is the evidence reported to status, independent of the network address range.
type Path string

const (
	Direct    Path = "direct"
	Routed    Path = "routed"
	Tailscale Path = "tailscale"
	Unknown   Path = "unknown"
)

func (p Path) Remote() bool { return p == Tailscale || p == Routed }

var ErrMedia = errors.New("this TV uses a remote route. Run Rimokon at home to serve files, convert video or share a screen, or use the TV’s own app. A link straight to a video or music file can be cast from here. If the TV can reach this computer through your router, set remote = false under that TV in config.toml")

// RelayGuide is where the guide sets up a wake relay.
const RelayGuide = "https://github.com/eyadsibai/rimokon/blob/main/docs/using-beam.md#turn-a-tv-on-from-away"

var ErrWake = errors.New("this TV uses a remote route, and a wake packet only works on the TV's own network. rimokon on can ask a computer at home to turn the TV on, once that computer's SSH alias is wake_relay under the TV in config.toml. The steps are in " + RelayGuide)

type link struct {
	name   string
	prefix netip.Prefix
}

// Tunnel rejects tunnel links for discovery, even those whose owner
// cannot be inferred (a macOS utun can also be a local Apple service).
func Tunnel(iface string) bool {
	return strings.HasPrefix(iface, "utun") || Over(iface) != Unknown
}

// Over is the way through an interface, as far as its name tells: Tailscale, Routed for another VPN, or Unknown.
func Over(iface string) Path {
	switch {
	case strings.HasPrefix(iface, "tailscale"):
		return Tailscale
	case strings.HasPrefix(iface, "wg"), strings.HasPrefix(iface, "tun"), strings.HasPrefix(iface, "zt"):
		return Routed
	}
	return Unknown
}

// tailnet are the addresses that Tailscale gives: some of a range that providers and other VPNs use too, and one of its own.
var tailnet = []netip.Prefix{netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("fd7a:115c:a1e0::/48")}

func inTailnet(addr netip.Addr) bool {
	return slices.ContainsFunc(tailnet, func(p netip.Prefix) bool { return p.Contains(addr) })
}

// tailscaleName says whether host is a name that Tailscale gives to a device (MagicDNS).
func tailscaleName(host string) bool {
	name, ok := strings.CutSuffix(strings.ToLower(strings.TrimSuffix(host, ".")), ".ts.net")
	return ok && name != ""
}

func classify(dst, src netip.Addr, links []link) Path {
	for _, l := range links {
		if !src.IsValid() || src != l.prefix.Addr() {
			continue
		}
		if p := Over(l.name); p.Remote() {
			return p
		}
		switch {
		case strings.HasPrefix(l.name, "utun"):
			// A Mac calls every tunnel utun, its own services' too. With an address that Tailscale gives, it's away from
			// home: the TV's, or this computer's in the tunnel to a TV that's behind another one (a subnet route)
			if inTailnet(dst) || inTailnet(src) {
				return Tailscale
			}
			return Unknown
		case l.prefix.Contains(dst):
			return Direct
		}
	}
	return Unknown
}

var inspect = pathFor

// Ask the kernel for the selected source address. Connect on a UDP socket
// sends no datagram. Other routes stay unknown, a utun that nothing tells from
// a service of the Mac's own included.
func pathFor(dst netip.Addr) Path {
	c, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(dst, 9)))
	if err != nil {
		return Unknown
	}
	src := c.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()
	c.Close()
	interfaces, err := net.Interfaces()
	if err != nil {
		return Unknown
	}
	// Look at the route chosen for this destination. A tunnel's
	// presence alone is irrelevant on a split network.
	for _, i := range interfaces {
		if i.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			p, err := netip.ParsePrefix(a.String())
			if err == nil && p.Addr() == src {
				return classify(dst, src, []link{{i.Name, p}})
			}
		}
	}
	return Unknown
}

// To is per operation. A CGNAT address alone proves no VPN: a provider's network
// has them too. Of the names, only Tailscale's own say the route.
// The TOML reader gives us "1", "0" and "" for true, false and unset.
// A home router may carry return traffic over the very same tunnel.
func To(host, setting string) Path {
	switch setting {
	case "0":
		return Direct
	case "1":
		return Routed
	}
	if tailscaleName(host) {
		return Tailscale
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || !addr.IsValid() || addr.IsUnspecified() || addr.IsMulticast() {
		return Unknown
	}
	if addr.IsLoopback() {
		return Direct
	}
	return inspect(addr.Unmap())
}

// Selected and Local carry this invocation's exact host to drivers and
// children which receive only an address. Clear both when changing selection.
const Selected = "RIMOKON_REMOTE_HOST"
const Local = "RIMOKON_LOCAL_HOST"

// saved is what the settings say of the devices that have a remote setting, by their addresses: "1" or "0".
var saved atomic.Pointer[map[string]string]

// Saved replaces what's known from the settings: each time they're read, as a driver has only its device's address.
func Saved(hosts map[string]string) { saved.Store(&hosts) }

// Said is what the owner says of host: "1" for a remote route, "0" for none, "" when nothing is said. What this
// invocation was given goes before the settings.
func Said(host string) string {
	switch host {
	case "":
		return ""
	case os.Getenv(Selected):
		return "1"
	case os.Getenv(Local):
		return "0"
	}
	if hosts := saved.Load(); hosts != nil {
		return (*hosts)[host]
	}
	return ""
}

// Unselected is env without this invocation's host: for a service that stays, and goes by the settings.
func Unselected(env []string) []string {
	return slices.DeleteFunc(env, func(kv string) bool {
		return strings.HasPrefix(kv, Selected+"=") || strings.HasPrefix(kv, Local+"=")
	})
}

// Marked says whether the owner says that host is on a remote route.
func Marked(host string) bool { return Said(host) == "1" }

// Remote says whether host is on a remote route, by what its owner says or else by what the route shows.
func Remote(host string) bool { return host != "" && To(host, Said(host)).Remote() }

// Lost is said, that a device doesn't answer at host, and what to do about it when it's away. At home a device that
// moved is looked for: a search doesn't get through a tunnel.
func Lost(host, said string) string {
	if !Remote(host) {
		return said
	}
	if !strings.HasSuffix(said, ".") && !strings.HasSuffix(said, "?") {
		said += "."
	}
	return said + " If its address has changed, Rimokon can't look for it away from home. Put the new address in config.toml, as its host."
}
