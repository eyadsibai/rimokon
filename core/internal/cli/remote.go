package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

func remoteTV(tv *config.Dict) bool {
	return tv != nil && route.To(tv.Value("host"), tv.Value("remote")).Remote()
}

// The owner supplies the kind. A successful directed TCP connect is
// enough to start that driver's normal pairing flow, never to guess another host.
func (b *rimokon) remoteSetup(ctx context.Context, args []string) error {
	if (len(args) != 4 && len(args) != 6) || args[0] != "--remote" || args[2] != "--kind" || (len(args) == 6 && args[4] != "--name") {
		return errors.New("usage: rimokon setup --remote HOST --kind KIND [--name NAME]")
	}
	host, kind := args[1], args[3]
	if kinds := byHand(); !slices.Contains(kinds, kind) {
		return errors.New("choose a network TV kind from: " + strings.Join(kinds, ", ") + ". Any other TV is found without --kind")
	}
	if !validEndpoint(host) {
		return errors.New("give one TV address or DNS name")
	}
	if config.OtherAddress(kind) != "" || os.Getenv(config.CastAddressVariable) != "" {
		return errors.New("unset the TV host override before directed setup")
	}
	s, err := config.Settings()
	if err != nil {
		return err
	}
	names, all := config.TVs(s)
	name := freshName(kind, "tv", names)
	if len(args) == 4 {
		for _, saved := range names {
			old := all[saved]
			if old.Value("host") == host && old.Value("kind") == kind && old.Value("remote") == "1" {
				name = saved
				break
			}
		}
	}
	if len(args) == 6 {
		name = args[5]
		if name == "" || config.Slug(name, "") != name {
			return errors.New("give a name in lowercase letters, digits and _")
		}
	}
	if old := all[name]; old != nil && (old.Value("kind") != kind || old.Value("host") != host || old.Value("remote") != "1") {
		return errors.New("that name belongs to another device; use --name with a new name")
	}
	previous := os.Getenv(route.Selected)
	local := os.Getenv(route.Local)
	os.Unsetenv(route.Local)
	defer os.Setenv(route.Local, local)
	os.Setenv(route.Selected, host) // before the probe: it has longer on a remote route
	defer os.Setenv(route.Selected, previous)
	probe, stop := route.WithTimeout(ctx, host, 3*time.Second)
	defer stop()
	if err := directProbe(probe, host, device.About(kind).Ports); err != nil {
		return b.notPaired(ctx, kind, host, err)
	}
	if tooOld(ctx, kind, host) {
		return fmt.Errorf("the TV at %s is too old for --kind %s. %s", host, kind, castInstead(kind, host))
	}
	fmt.Fprintln(b.stderr, "Contacting only the named TV. Someone there may need to approve pairing.")
	// Driver pairing may call discovery helpers after the directed probe.
	// Keep that scoped to the handshake, just like the route marker.
	guard := os.Getenv("RIMOKON_NO_DISCOVERY")
	os.Setenv("RIMOKON_NO_DISCOVERY", "1")
	defer os.Setenv("RIMOKON_NO_DISCOVERY", guard)
	return b.orPutBack(ctx, name, host, all[name] == nil, func() error { return device.TVSetup().AddRemoteTV(name, kind, host) }, func() error {
		b.current(name)
		d := discover.Device{Kind: kind, Name: name, IP: host}
		if device.About(kind).Remote {
			return b.pairNew(ctx, d, name)
		}
		return b.asksTV(ctx, name, io.Discard)
	})
}

// byHand are the kinds that somebody can name for a TV: those with a port to try.
func byHand() []string {
	return slices.DeleteFunc(device.Kinds(), func(kind string) bool { return len(device.About(kind).Ports) == 0 })
}

// notPaired is what to say when the TV at host didn't take a connection at the ports of its kind. One that refused them
// is there, so neither the route nor the policy is in the way.
func (b *rimokon) notPaired(ctx context.Context, kind, host string, err error) error {
	if _, ok := device.PairAdviceFor(kind, device.PairCauseOf(err)); !ok {
		return fmt.Errorf("%s didn't answer; check the remote route, TV power and access policy", host)
	}
	b.advise(ctx, kind, host, err)
	if device.About(kind).Older != "" {
		return fmt.Errorf("couldn't connect to %s. %s", host, castInstead(kind, host))
	}
	return fmt.Errorf("couldn't connect to %s; run rimokon setup again", host)
}

// tooOld is whether the TV at host says that it's from before this kind.
func tooOld(ctx context.Context, kind, host string) bool {
	drv, err := device.Open(device.Config{Kind: kind, Host: host})
	if err != nil {
		return false
	}
	tv, tells := drv.(device.AgeTeller)
	return tells && tv.TooOld(ctx)
}

// castInstead is what's true of a TV from before this kind, and what to do with it.
func castInstead(kind, host string) string {
	return device.About(kind).Older + " For that, leave out --kind: rimokon setup " + host
}

func validEndpoint(host string) bool {
	if ip := net.ParseIP(host); ip != nil {
		return !ip.IsUnspecified() && !ip.IsMulticast() && !ip.Equal(net.IPv4bcast)
	}
	if strings.HasSuffix(strings.ToLower(strings.TrimSuffix(host, ".")), ".local") {
		return false
	}
	// Single-label MagicDNS names work too. Never reinterpret flags, URLs or ports.
	if len(host) > 253 {
		return false
	}
	for _, word := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		if word == "" || len(word) > 63 || strings.HasPrefix(word, "-") || strings.HasSuffix(word, "-") {
			return false
		}
		for _, r := range word {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

// directProbe is nil once host takes a connection at one of ports, or else why none of them did.
func directProbe(ctx context.Context, host string, ports []int) error {
	// This is a single directed connection, like pairing an already saved TV.
	// The owner's discovery guard remains in force throughout.
	if discover.Off() && !discover.Allowed(host) {
		return errNotAsked
	}
	var failed error
	for _, port := range ports {
		c, err := (netdial.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err == nil {
			c.Close()
			return nil
		}
		failed = errors.Join(failed, err)
	}
	return failed
}
