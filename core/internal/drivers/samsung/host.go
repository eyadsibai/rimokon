package samsung

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
	"github.com/eyadsibai/rimokon/core/internal/shared/follow"
)

// Which TV answers at the address, and where this one is when it isn't there any more (#187).

// spot is where the TV is, once a command has looked. The driver pairAt makes for another address
// has one of its own.
type spot struct {
	mu     sync.Mutex
	moved  string    // where it was found instead of the address saved, "" while it wasn't
	asked  time.Time // when something that isn't another TV last answered at its address
	looked time.Time // when it was last looked for elsewhere
}

// They're variables so the tests can stand in for the network.
var (
	macWithin = discover.MACWithin
	again     = discover.SamsungAgain
)

const (
	knockWait    = 700 * time.Millisecond
	identityWait = 2 * time.Second // for the TV to say which it is
)

func macOf(host string) string { return macWithin(host, 200*time.Millisecond) }

// How long an answer to who's there holds, and how long after a search the next may come. A short
// command searches once at most. A program that stays open asks again, as the address may be another
// TV's by then. The tests change them.
var (
	trusted     = 5 * time.Second
	searchEvery = time.Minute
)

// where is the TV's address, asked before anything goes to the TV. Another TV there is
// follow.ErrAnother, unless this one is found elsewhere. One that can't be told, with no MAC address
// saved, say, is taken for the TV. An address RIMOKON_SAMSUNG_HOST gives is never left for another.
func (d *Driver) where(ctx context.Context) (string, error) {
	h, _, err := d.find(ctx, trusted, false)
	return h, err
}

// whereNow is where for what shows the TV's token: who's there is asked each time, and has to have a MAC
// address that's known for the TV (mayShow). That's asked again on the connection that would carry the token,
// as a look beforehand misses what answers only then.
func (d *Driver) whereNow(ctx context.Context) (h string, saysNothing bool, err error) {
	h, who, err := d.find(ctx, 0, true)
	return h, who == silent, err
}

func (d *Driver) find(ctx context.Context, trust time.Duration, shows bool) (string, whose, error) {
	who := unknown
	h, err := d.address()
	if err != nil || d.elsewhere() || !known(d.mac) {
		return h, who, err
	}
	at := d.at
	if at == nil {
		at = &spot{}
	}
	at.mu.Lock()
	defer at.mu.Unlock()
	if at.moved != "" && override() == "" {
		h = at.moved
	}
	if time.Since(at.asked) < trust {
		return h, who, nil
	}
	answers := false
	way := follow.Way{Saved: h, Answers: func() bool {
		answers = discover.Knock(h, d.infoPort, knockWait)
		return answers
	}}
	if override() == "" && !d.pinned && (at.looked.IsZero() || time.Since(at.looked) >= searchEvery) {
		way.Find = func(ctx context.Context) string {
			defer func() { at.looked = time.Now() }()
			return again(ctx, d.proven)
		}
	}
	host := h
	err = way.Use(ctx, func(there string) error {
		host = there
		if there != h {
			who = same // proven
			at.moved, at.asked = there, time.Now()
			follow.Remember("samsung", d.name, h, there)
			return nil
		}
		who = silent
		if !answers { // it's in standby, or gone: the request that follows says so
			return nil
		}
		mac := macOf(h)
		if who = d.whoseAt(ctx, h, mac); who == another {
			return follow.ErrAnother
		}
		if ctx.Err() != nil {
			return nil
		}
		at.asked = time.Now()
		if shows {
			file, token := d.kept()
			if err := d.mayShow(file, token, mac, who == silent); err != nil {
				return lookFirst{err}
			}
		}
		return nil
	})
	var first lookFirst
	if errors.As(err, &first) {
		err = first.error
	}
	return host, who, err
}

// proven says whether what answered a search at host is the TV, by the neighbour table. What it says of
// itself proves nothing: while the TV is off, anything on the network can give its MAC address, and would
// get its token. Knocking first puts it in the table. At a MAC address where the TV took its token before, it
// has to say that it's the TV too: a repeater's is every TV's behind it.
func (d *Driver) proven(ctx context.Context, host string) bool {
	discover.Knock(host, d.infoPort, knockWait)
	mac := macOf(host)
	if discover.SameMAC(mac, d.mac) {
		return true
	}
	if !d.tookAt(mac) {
		return false
	}
	in, ok := d.deviceInfo(ctx, host, identityWait)
	return ok && discover.SameMAC(in.wifi(), d.mac)
}

// now is the address last used, for a message or a note.
func (d *Driver) now() string {
	if at := d.at; at != nil && override() == "" {
		at.mu.Lock()
		defer at.mu.Unlock()
		if at.moved != "" {
			return at.moved
		}
	}
	h, _ := d.address()
	return h
}

// followed says whether host is where the TV was found, by its MAC address, instead of the one saved.
func (d *Driver) followed(host string) bool {
	return d.name != "" && override() == "" && host != d.host
}

// whose is which TV something is.
type whose int

const (
	unknown whose = iota
	silent        // it doesn't say anything
	same
	another
)

// whoseAt is which TV answers at host, which has this MAC address in the neighbour table. That often tells,
// without asking the TV.
func (d *Driver) whoseAt(ctx context.Context, host, mac string) whose {
	if discover.SameMAC(mac, d.mac) {
		return same
	}
	in, ok := d.deviceInfo(ctx, host, identityWait)
	if !ok {
		return silent
	}
	return d.whose(in, mac)
}

// whose is which TV gave this device info, at an address with this MAC address in the neighbour table.
// The info has the TV's Wi-Fi address, also when it's on a cable, and the one saved may be the cable's,
// typed in for Wake-on-LAN. So it's another TV only when both are known and neither is the one saved, nor is
// it one that gives the address in the table, where the TV took its token before.
//
// What gives the saved address is taken for the TV here, whatever the table has, and what gives none may be
// it. That's enough for what a TV does for anyone who asks, such as its volume, and not for its token (mayShow).
func (d *Driver) whose(in info, neighbour string) whose {
	wifi := in.wifi()
	switch {
	case !known(d.mac):
		return unknown
	case discover.SameMAC(wifi, d.mac) || discover.SameMAC(neighbour, d.mac):
		return same
	case discover.SameMAC(wifi, neighbour) && d.tookAt(neighbour):
		return same
	case known(wifi) && known(neighbour):
		return another
	}
	return unknown
}

// wifi is the MAC address that the device info has, the Wi-Fi's, "" for none.
func (in info) wifi() string {
	mac, _ := in.dev.Get("wifiMac").(string)
	return mac
}

// anotherAt says whether the TV that gave this device info at h isn't the one saved.
func (d *Driver) anotherAt(h string, in info) bool {
	return !d.elsewhere() && d.whose(in, macOf(h)) == another
}
