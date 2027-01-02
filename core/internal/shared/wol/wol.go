// Package wol wakes a TV with Wake-on-LAN: a magic packet broadcast on the local network.
package wol

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"sort"
	"syscall"

	"github.com/eyadsibai/rimokon/core/internal/shared/demomode"
	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

var notHex = lazy.Pattern(`[^0-9a-fA-F]`)

// Packet is the magic packet for mac: six 0xff bytes, then the MAC 16 times.
func Packet(mac string) ([]byte, error) {
	raw := notHex.ReplaceAllString(mac, "")
	if len(raw) != 12 {
		return nil, fmt.Errorf("invalid MAC address: %s", textfmt.Repr(mac))
	}
	b, _ := hex.DecodeString(raw)
	p := make([]byte, 0, 102)
	for i := 0; i < 6; i++ {
		p = append(p, 0xff)
	}
	for i := 0; i < 16; i++ {
		p = append(p, b...)
	}
	return p, nil
}

// Targets are where the packet goes for a TV at host: 255.255.255.255, and host's /24
// broadcast address when host is an IPv4 address.
func Targets(host string) []string {
	targets := map[string]bool{"255.255.255.255": true}
	if ip, ok := netdial.Literal(host); ok && ip.Is4() { // a host name has no /24 to derive
		b := ip.As4()
		targets[netip.AddrFrom4([4]byte{b[0], b[1], b[2], 255}).String()] = true
	}
	var sorted []string
	for t := range targets {
		sorted = append(sorted, t)
	}
	sort.Strings(sorted)
	return sorted
}

// ErrSuppressed is Send sending nothing, as the person has discovery off (discover.Disabled)
// and every target was past loopback.
var ErrSuppressed = errors.New("not waking the TV: discovery is off ([discovery] disabled, or RIMOKON_NO_DISCOVERY), and that holds back wake packets too")

// ErrUnasked is Send sending nothing, as nobody is there and this isn't an `on`.
var ErrUnasked = errors.New("the TV is off, and a timer or Home Assistant turns it on only with `on`")

type asked struct{}

// Asked is ctx for turning a TV on because a timer or Home Assistant was told to (`on`). Whatever
// else they do wakes none.
func Asked(ctx context.Context) context.Context { return context.WithValue(ctx, asked{}, true) }

// Unasked says whether nobody is there, and ctx isn't Asked: a TV that's off stays off then.
func Unasked(ctx context.Context) bool { return discover.Unattended() && ctx.Value(asked{}) == nil }

// packetWriter is the socket Send writes to (a fake in the tests).
type packetWriter interface {
	WriteTo(p []byte, addr net.Addr) (int, error)
	Close() error
}

// openSocket opens Send's socket: UDP, allowed to broadcast.
var openSocket = func() (packetWriter, error) {
	lc := net.ListenConfig{Control: func(network, address string, c syscall.RawConn) error {
		var serr error
		err := c.Control(func(fd uintptr) {
			serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1)
		})
		if err != nil {
			return err
		}
		return serr
	}}
	return lc.ListenPacket(context.Background(), "udp4", ":0")
}

// Send broadcasts the magic packet for mac to Targets(host), on ports 9 and 7. With discovery
// off it goes only to those on loopback (discover.WakeAllowed), and it's ErrSuppressed when that
// leaves none. While nobody is there, ctx has to be Asked.
func Send(ctx context.Context, mac, host string) error {
	if route.Remote(host) {
		return route.ErrWake
	}
	if demomode.Active() != nil {
		return demomode.ErrOutside
	}
	if Unasked(ctx) {
		return ErrUnasked
	}
	packet, err := Packet(mac)
	if err != nil {
		return err
	}
	if os.Getenv("RIMOKON_TEST_NO_WOL") == "1" { // the tests' simulators: make it, send nothing
		return nil
	}
	var targets []string
	for _, t := range Targets(host) {
		if discover.WakeAllowed(t) {
			targets = append(targets, t)
		}
	}
	if len(targets) == 0 {
		return ErrSuppressed
	}
	pc, err := openSocket()
	if err != nil {
		return fmt.Errorf("can't send the wake packet: %v", err)
	}
	defer pc.Close()
	for _, t := range targets {
		for _, port := range []int{9, 7} {
			addr, err := net.ResolveUDPAddr("udp4", net.JoinHostPort(t, fmt.Sprint(port)))
			if err == nil {
				_, err = pc.WriteTo(packet, addr)
			}
			if err != nil {
				msg := err.Error()
				if s, ok := textfmt.OSError(err); ok {
					msg = s
				}
				return fmt.Errorf("can't send the wake packet: %s", msg)
			}
		}
	}
	return nil
}
