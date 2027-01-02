// Package discover finds TVs on the local network: by an mDNS name, by knocking on a
// port, and by the MAC address the neighbour (ARP) table holds for an address.
package discover

import (
	"cmp"
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/demomode"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// output runs a command for its output, as subprocess.run(capture_output=True, timeout):
// false when it can't start or takes too long (a non-zero exit still gives its output).
func output(ctx context.Context, timeout time.Duration, name string, args ...string) (string, bool) {
	path, err := exec.LookPath(name)
	if err != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Args[0] = name
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", false
	}
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) {
		return "", false
	}
	return string(out), true
}

// Disabled is the person's own choice, [discovery] disabled or RIMOKON_NO_DISCOVERY: Rimokon looks
// for no device it wasn't given the address of, and broadcasts nothing past loopback (no mDNS,
// and Wake-on-LAN only to loopback). Any value but empty or "0" turns it on. Every test run
// sets it; in a Go test binary it's on unless a test sets RIMOKON_NO_DISCOVERY=0 itself (unset or
// empty keep it on), so no go test can reach the network by mistake.
func Disabled() bool {
	if demomode.Active() != nil {
		return true
	}
	v := os.Getenv("RIMOKON_NO_DISCOVERY")
	if testing.Testing() {
		return v != "0"
	}
	return v != "" && v != "0"
}

// unattended is whether nobody is at the computer.
var unattended atomic.Bool

// NobodyThere is said by what runs while nobody is at the computer: a timer, and Home Assistant's
// bridge. Until back is called, Rimokon searches for nothing (Off), and it wakes only a TV that
// it's told to turn on (wol.Asked).
func NobodyThere() (back func()) {
	was := unattended.Swap(true)
	return func() { unattended.Store(was) }
}

// Unattended says whether nobody is there.
func Unattended() bool { return unattended.Load() }

// Off says whether Rimokon searches for nothing: it's Disabled, or nobody is there.
func Off() bool { return Unattended() || Disabled() }

// Allowed says whether a packet of a search may go to addr: always, unless it's Off, and then
// only to a loopback address, which never leaves this machine.
func Allowed(addr string) bool { return allowed(addr, Off()) }

// WakeAllowed is Allowed for a wake packet, which only the person's own choice holds back.
func WakeAllowed(addr string) bool { return allowed(addr, Disabled()) }

func allowed(addr string, home bool) bool {
	if demomode.Active() != nil {
		return false
	}
	if !home {
		return true
	}
	ip := net.ParseIP(addr)
	return ip != nil && ip.IsLoopback()
}

// MDNS is name's IPv4 address (LGwebOSTV.local, say), or "": avahi-resolve where it's
// installed, else the system resolver (Bonjour answers .local names on macOS). "" without
// asking when Off. It takes 5 s at most.
func MDNS(ctx context.Context, name string) string {
	if Off() {
		return ""
	}
	if _, err := exec.LookPath("avahi-resolve"); err == nil {
		out, ok := output(ctx, 5*time.Second, "avahi-resolve", "-4", "-n", name)
		if !ok {
			return ""
		}
		if f := textfmt.Fields(out); len(f) > 1 {
			return f[1]
		}
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	a, err := netdial.ResolveUDP4(ctx, net.JoinHostPort(name, "0"))
	if err != nil {
		return ""
	}
	return a.IP.String()
}

// Knock connects to host's port and lets go: whether it answered within wait.
func Knock(host, port string, wait time.Duration) bool {
	c, err := netdial.Dialer{Timeout: wait}.DialContext(context.Background(), "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return false
	}
	c.Close()
	return true
}

var (
	ipNeigh  = lazy.Pattern(`lladdr ([0-9a-f]{2}(?::[0-9a-f]{2}){5})(?:\s|$)`)
	arpN     = lazy.Pattern(` at ([0-9a-f]{1,2}(?::[0-9a-f]{1,2}){5})(?:\s|$)`)
	ndpN     = lazy.Pattern(`^\S+\s+([0-9a-f]{1,2}(?::[0-9a-f]{1,2}){5})\s`)
	notDigit = lazy.Pattern(`[^0-9a-f]`)
)

// MAC is the MAC address of a host just talked to, from the neighbour table.
// Linux reads the cache directly, with ip and arp as a fallback. On macOS and
// BSD, arp has IPv4 addresses and ndp IPv6 ones, and both may drop leading
// zeros. "" if unknown.
func MAC(host string) string {
	if demomode.Active() != nil {
		return ""
	}
	return neighbour(host, time.Time{})
}

// MACWithin limits the combined time spent on external neighbour tools.
// Only inspect the cached entry for this already connected peer.
func MACWithin(host string, budget time.Duration) string {
	if demomode.Active() != nil {
		return ""
	}
	return neighbour(host, time.Now().Add(budget))
}

func neighbour(host string, deadline time.Time) string {
	if route.Marked(host) {
		return ""
	}
	if mac, found := nativeMAC(host); found {
		return mac
	}
	addr, _ := netip.ParseAddr(host)
	for _, c := range []struct {
		cmd     []string
		pat     *lazy.Regexp
		dev     string // the word before the interface's name, "" when that's the MAC address
		notHere bool   // not for an address of this family: arp would look an IPv6 one up as a name
	}{{[]string{"ip", "neigh", "show", host}, ipNeigh, "dev", false},
		{[]string{"arp", "-n", host}, arpN, "on", addr.Is6()},
		{[]string{"ndp", "-n", host}, ndpN, "", !addr.Is6()}} {
		if c.notHere {
			continue
		}
		timeout := 5 * time.Second
		if !deadline.IsZero() {
			timeout = time.Until(deadline)
			if timeout <= 0 {
				return ""
			}
		}
		out, ok := output(context.Background(), timeout, c.cmd[0], c.cmd[1:]...)
		if !ok {
			continue
		}
		var entries []neighbourEntry
		for line := range strings.Lines(textfmt.Lower(out)) {
			fields := strings.Fields(line)
			if c.cmd[0] == "ip" && len(fields) > 0 {
				switch fields[len(fields)-1] {
				case "none", "incomplete", "failed":
					continue
				}
			}
			if m := c.pat.FindStringSubmatch(line); m != nil {
				parts := strings.Split(m[1], ":")
				for i, p := range parts {
					if len(p) < 2 {
						parts[i] = "0" + p
					}
				}
				e := neighbourEntry{mac: strings.Join(parts, ":")}
				if i := slices.Index(fields, cmp.Or(c.dev, m[1])); i >= 0 && i+1 < len(fields) {
					e.name = fields[i+1]
				}
				entries = append(entries, e)
			}
		}
		if len(entries) > 0 {
			return macInUse(addr, entries)
		}
	}
	return ""
}

// neighbourEntry is what the neighbour table has for an address on one interface, by its index or its name.
type neighbourEntry struct {
	index     int
	name, mac string
}

// macInUse is which of these entries for addr is the one that answers there. On a computer that's on Wi-Fi and a
// cable, an address can be in the table on both, and one of them may be from long ago: then it's the one on the
// interface that a connection to addr uses.
func macInUse(addr netip.Addr, entries []neighbourEntry) string {
	if len(entries) == 0 {
		return ""
	}
	if slices.ContainsFunc(entries, func(e neighbourEntry) bool { return e.mac != entries[0].mac }) {
		if used, ok := interfaceTo(addr); ok {
			for _, e := range entries {
				if e.index == used.Index || strings.EqualFold(e.name, used.Name) {
					return e.mac
				}
			}
		}
	}
	return entries[0].mac
}

// SameMAC says whether two MAC addresses are the same, however each is written; never
// for an unknown ("") one.
func SameMAC(a, b string) bool {
	a, b = notDigit.ReplaceAllString(textfmt.Lower(a), ""), notDigit.ReplaceAllString(textfmt.Lower(b), "")
	return a != "" && a == b
}
