package lg

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/demomode"
	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
	"github.com/eyadsibai/rimokon/core/internal/shared/follow"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
	"github.com/eyadsibai/rimokon/core/internal/shared/previous"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

const mdnsName = "LGwebOSTV.local"

// debug is a timing line on stderr with RIMOKON_LG_DEBUG=1.
func debug(msg string) {
	if v := os.Getenv("RIMOKON_LG_DEBUG"); v != "" && v != "0" {
		fmt.Fprintln(os.Stderr, naming.Front("debug")+msg)
	}
}

// tvConf is the LG TV as set up: its name, address and MAC. It's empty when the TV rimokon
// picked isn't an LG, or there's none: then RIMOKON_LG_HOST, or mDNS, finds one.
type tvConf struct {
	name, host, mac string
	pinned          bool   // device.Config.Pinned
	account         string // youtube_account: a number or "guest", "" for none
	called          string // device.Config.Called
}

func confOf(c device.Config) tvConf {
	if c.Kind != "lg" {
		return tvConf{}
	}
	return tvConf{name: c.Name, host: c.Host, mac: c.Field("mac"), pinned: c.Pinned, account: c.Field("youtube_account"), called: c.Called}
}

// override is RIMOKON_LG_HOST: an LG TV given by address, for this command.
func override() string {
	if demomode.Active() != nil {
		return ""
	}
	return config.OtherAddress("lg")
}

// elsewhere says whether RIMOKON_LG_HOST points at another TV than the one set up.
func (c tvConf) elsewhere() bool { return override() != "" && override() != c.host }

var notAddrChars = lazy.Pattern(`[^A-Za-z0-9.-]`)

// clientKey is what the file of a TV's key is called.
const clientKey = "client-key"

// keyFile is the client key to pair with. An RIMOKON_LG_HOST at another address than the
// configured TV's is another TV, with a key file of its own named from the address.
func (c tvConf) keyFile() (string, error) {
	return c.keyFileWithMove(true)
}

// keyFileWithMove can reuse a same-address override pairing without moving
// any files. For alert, retain the saved key and refuse another address.
func (c tvConf) keyFileWithMove(move bool) (string, error) {
	keyfile := pair.Path("lg", c.name, clientKey)
	own := func(addr string) string {
		addr = strings.Trim(notAddrChars.ReplaceAllString(addr, "_"), ".")
		if addr == "" {
			addr = "_"
		}
		return filepath.Join(filepath.Dir(keyfile), "override-"+addr+".lg-client-key")
	}
	if c.elsewhere() {
		if !move {
			return "", errors.New("the override is another TV")
		}
		return own(override()), nil
	}
	// A TV paired through RIMOKON_LG_HOST and set up since keeps that pairing (moved, not copied)
	if c.host != "" {
		if _, err := os.Stat(keyfile); errors.Is(err, os.ErrNotExist) {
			if _, err := os.Stat(own(c.host)); err == nil {
				if !move {
					return own(c.host), nil
				}
				kept, err := c.keep(keyfile, "", func() error { return config.CopyPrivate(own(c.host), keyfile) })
				if err != nil {
					return "", fmt.Errorf("can't move the pairing key: %v", err)
				}
				if kept {
					os.Remove(own(c.host))
				}
			}
		}
	}
	return keyfile, nil
}

// knock connects to the TV's port 3001 and lets go: whether it answered. It, lookUp, search
// and macOf are variables so the tests can stand in for the network.
var knock = func(host string) bool { return discover.Knock(host, "3001", 700*time.Millisecond) }

// lookUp is mDNS's address for a name, search the LG TV on this network that is says it is,
// and macOf the MAC of an address there.
var lookUp = discover.MDNS
var search = func(ctx context.Context, is func(ctx context.Context, host string) bool) string {
	return discover.LGAgain(ctx, mdnsName, is)
}
var macOf = func(host string) string { return discover.MACWithin(host, 200*time.Millisecond) }

// sameTV says whether the TV at host has this MAC. Knocking first puts it in the ARP table.
func sameTV(host, mac string) bool {
	knock(host)
	return discover.SameMAC(macOf(host), mac)
}

// errNoTV is no LG TV set up, none given by RIMOKON_LG_HOST, and none found.
var errNoTV = device.Wrap(device.ErrUnreachable, "can't find the TV ("+mdnsName+"); set RIMOKON_LG_HOST", device.ErrNoTV)

// Only a mismatch before registration permits trying another address.
// A failure after sending a key or command must never replay it.
var errOtherLG = follow.ErrAnother

func (c tvConf) mismatch(mac string) bool {
	saved, seen := config.NormMAC(c.mac), config.NormMAC(mac)
	return saved != "" && seen != "" && saved != seen
}

// find is the TV's address now, "" when it isn't found: of the LG TVs that answer, the one with its MAC.
func (c tvConf) find(ctx context.Context) string {
	if config.NormMAC(c.mac) == "" {
		return ""
	}
	return search(ctx, func(_ context.Context, host string) bool { return sameTV(host, c.mac) })
}

// withHost tries the saved address first. When that's dead or has changed
// hands, the TV is looked for once. A new address needs a positive match,
// and registration will check the actual connected peer again.
func (c tvConf) withHost(ctx context.Context, use func(string) error) error {
	if policy := demomode.Active(); policy != nil {
		if c.host != policy.Endpoints().LGTLS.Addr().String() {
			return demomode.ErrOutside
		}
		return use(c.host)
	}
	if host := override(); host != "" {
		return use(host)
	}
	if c.host == "" {
		found := c.find(ctx)
		if found == "" {
			found = lookUp(ctx, mdnsName)
		}
		switch {
		case found == "":
			return errNoTV
		case c.anotherTV(found):
			return device.Wrap(device.ErrUnreachable, fmt.Sprintf("an LG TV answers at %s, but its MAC address isn't this TV's; if it's the same TV, set tv.%s.host in %s", found, c.name, config.ConfigFile()), device.ErrNoTV)
		}
		return use(found)
	}
	way := follow.Way{Saved: c.host, Answers: func() bool { return knock(c.host) }}
	if !c.pinned {
		way.Find = c.find
	}
	return way.Use(ctx, use)
}

// A caller that needs only the host doesn't open an SSAP socket. Check the
// saved address after the existing probe instead.
func (c tvConf) findHost() (string, error) {
	var host string
	err := c.withHost(context.Background(), func(candidate string) error {
		if candidate == c.host && config.NormMAC(c.mac) != "" {
			if override() != "" { // not probed yet, so the neighbour table may not have it
				knock(candidate)
			}
			if c.mismatch(macOf(candidate)) {
				return errOtherLG
			}
		}
		host = candidate
		return nil
	})
	return host, err
}

// anotherTV says whether the TV at host is known to have another MAC than the one saved: every
// LG TV answers to the same name (#834). Knocking first puts it in the ARP table.
func (c tvConf) anotherTV(host string) bool {
	if config.NormMAC(c.mac) == "" {
		return false
	}
	knock(host)
	mac := macOf(host)
	return mac != "" && !discover.SameMAC(mac, c.mac)
}

// opened is this TV for what's saved of it, which now answers at host.
func (c tvConf) opened(host string) config.OpenedTV {
	return config.OpenedTV{Kind: "lg", Name: c.name, Host: c.host, MAC: c.mac, At: host}
}

// keep writes a key of this TV's to keyfile. One for another TV that RIMOKON_LG_HOST names has a file of its own.
func (c tvConf) keep(keyfile, host string, save func() error) (kept bool, err error) {
	if keyfile != pair.Path("lg", c.name, clientKey) && keyfile != c.devmodeFile() {
		err = save()
		return err == nil, err
	}
	return config.KeepKey(c.opened(host), save)
}

// errGone is a pairing whose TV was removed or changed in the settings meanwhile.
var errGone = device.Errorf(device.ErrCantDo, "the TV was removed or changed in the settings meanwhile, so nothing was saved")

// remember stores the TV's address and MAC after a successful connection, unless
// RIMOKON_LG_HOST is in use.
func (c tvConf) remember(host, mac string) {
	if demomode.Active() != nil || override() != "" || route.Marked(c.host) {
		return
	}
	if config.NormMAC(c.mac) != "" {
		// Keep the saved identity, including its spelling. A routed peer
		// with no neighbour entry is usable, but cannot establish a move.
		if !discover.SameMAC(c.mac, mac) || host == c.host {
			return
		}
		if c.host != "" {
			follow.Remember("lg", c.name, c.host, host)
			return
		}
		mac = c.mac
	}
	if err := config.LearnTV(c.opened(host), host, mac); err != nil && !rimokonlog.NotSaved("lg", err) {
		debug(fmt.Sprintf("couldn't save the TV's address: %v", err))
	}
}

// previous is what was on before Rimokon opened each app, kept for close: the configured
// TV's by name, an RIMOKON_LG_HOST's by address.
func (c tvConf) previous() previous.Store {
	key := c.name
	if c.elsewhere() {
		key = "@" + override()
	} else if key == "" {
		key = "lg"
	}
	return previous.Store{Kind: "lg", Key: key, Debug: debug}
}

func noteLaunch(c tvConf, app, before string) { c.previous().Note(app, before) }

func takePrevious(c tvConf, app string) string { return c.previous().Take(app) }

// Identity is the MAC address of the TV at the address set up, from this computer's neighbour
// table, as remember saves it (device.Identifier): it asks the TV nothing.
func (d *Driver) Identity(context.Context) string {
	if d.conf.host == "" {
		return ""
	}
	return macOf(d.conf.host)
}
