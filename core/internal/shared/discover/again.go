package discover

import (
	"context"
	"net/netip"
	"sync"
	"time"
)

// againFor is how long a device whose address changed is looked for, asking what answers included.
const againFor = 2 * time.Second

// maxAgain is how many devices are asked whether they're the one: more than a home has of a kind.
const maxAgain = 32

// SamsungAgain looks for the Samsung TV that is says it is, among those on this computer's networks: its
// address, or "". The question goes out by multicast alone, not to each address as when setup looks,
// for a command waits for the answer. Nothing is asked when Off.
func SamsungAgain(ctx context.Context, is func(ctx context.Context, host string) bool) string {
	return ssdpAgain(ctx, "urn:samsung.com:device:RemoteControlReceiver:1", is)
}

// LGAgain is SamsungAgain for an LG TV. The address of name, which every LG TV answers to, is looked up as well: of
// several only one has it, but a firewall may let that answer in and keep those to the search out.
func LGAgain(ctx context.Context, name string, is func(ctx context.Context, host string) bool) string {
	if Off() {
		return ""
	}
	nets, _ := Networks() // the name is looked up without one too
	return namedAgain(ctx, name, nets, ssdpFor("urn:lge-com:service:webos-second-screen:1"), is)
}

// namedAgain is lookAgain, with the address of name among those that answered.
func namedAgain(ctx context.Context, name string, nets []Network, s sweep, is func(ctx context.Context, host string) bool) string {
	return askThem(ctx, func(ctx context.Context, answered func(netip.Addr, []byte)) {
		var mu sync.Mutex
		one := func(from netip.Addr, answer []byte) { mu.Lock(); defer mu.Unlock(); answered(from, answer) }
		named := make(chan struct{})
		go func() {
			defer close(named)
			if at, err := netip.ParseAddr(MDNS(ctx, name)); err == nil {
				one(at, nil)
			}
		}()
		s.ofAll(ctx, nets, one)
		<-named
	}, nil, is)
}

// RokuAgain is SamsungAgain for a Roku.
func RokuAgain(ctx context.Context, is func(ctx context.Context, host string) bool) string {
	return ssdpAgain(ctx, "roku:ecp", is)
}

// AndroidTVAgain is SamsungAgain for an Android TV, by mDNS.
func AndroidTVAgain(ctx context.Context, is func(ctx context.Context, host string) bool) string {
	return mdnsAgain(ctx, AndroidTVService, is)
}

// lookAgain asks nets by s's multicast, and gives the first address that answered and that is says it is.
// An answer that may (nil: any may) says no to doesn't count.
func lookAgain(ctx context.Context, nets []Network, s sweep, may func(answer []byte) bool, is func(ctx context.Context, host string) bool) string {
	return askThem(ctx, func(ctx context.Context, answered func(netip.Addr, []byte)) { s.ofAll(ctx, nets, answered) }, may, is)
}

// ofAll is run by multicast alone, for a command that waits for the answer.
func (s sweep) ofAll(ctx context.Context, nets []Network, answered func(from netip.Addr, answer []byte)) {
	s.rounds, s.wait = 2, againFor
	group := make([]Network, len(nets))
	for i, n := range nets {
		n.groupOnly = true
		group[i] = n
	}
	s.run(ctx, group, answered)
}

// askThem is lookAgain for the answers that search gives, one after another.
func askThem(ctx context.Context, search func(context.Context, func(from netip.Addr, answer []byte)), may func(answer []byte) bool, is func(ctx context.Context, host string) bool) string {
	ctx, cancel := context.WithTimeout(ctx, againFor)
	defer cancel()
	var asking sync.WaitGroup
	found := make(chan string, maxAgain)
	asked := map[netip.Addr]bool{}
	search(ctx, func(from netip.Addr, answer []byte) {
		if asked[from] || len(asked) == maxAgain || may != nil && !may(answer) {
			return
		}
		asked[from] = true
		asking.Add(1)
		go func() {
			defer asking.Done()
			if is(ctx, from.String()) {
				found <- from.String()
				cancel()
			}
		}()
	})
	cancel()
	asking.Wait()
	select {
	case host := <-found:
		return host
	default:
		return ""
	}
}

// CastAgain is SamsungAgain for a Google Cast device, by mDNS.
func CastAgain(ctx context.Context, is func(ctx context.Context, host string) bool) string {
	return mdnsAgain(ctx, CastService, is)
}

// SpeakerAgain is SamsungAgain for a speaker that answers a search for this device type.
func SpeakerAgain(ctx context.Context, target string, is func(ctx context.Context, host string) bool) string {
	return ssdpAgain(ctx, target, is)
}

func ssdpAgain(ctx context.Context, target string, is func(ctx context.Context, host string) bool) string {
	nets, err := Networks()
	if err != nil {
		return ""
	}
	return lookAgain(ctx, nets, ssdpFor(target), nil, is)
}

func ssdpFor(target string) sweep {
	s := ssdpSweep
	s.port = CastingPort() // the one a firewall may have open for a TV
	s.packets = [][]byte{searchRequest(target)}
	return s
}

func mdnsAgain(ctx context.Context, service string, is func(ctx context.Context, host string) bool) string {
	nets, err := Networks()
	if err != nil {
		return ""
	}
	s := mdnsSweep
	s.port = CastingPort()
	s.packets = [][]byte{question(service)}
	return lookAgain(ctx, nets, s, func(answer []byte) bool {
		return len(parseServices(answer, []string{service})) > 0
	}, is)
}
