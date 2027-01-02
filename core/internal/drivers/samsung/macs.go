package samsung

import (
	"context"
	"errors"
	"net"
	"slices"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
	"github.com/eyadsibai/rimokon/core/internal/shared/follow"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

// Who may see the TV's token (#901).
//
// What a device says of itself proves nothing: a TV tells its Wi-Fi's MAC address to anyone who asks, and anything
// on the network can repeat it. This computer's own word is its neighbour table, which has the MAC address that a
// connection really goes to. So the token is shown only at the MAC address saved for the TV, or at one where the TV
// took this same token before (pair.MACs): a TV has another on a cable than on Wi-Fi, and behind a repeater it has
// the repeater's. At any other one the token stays here, and rimokon setup asks whether it's the TV.
//
// That doesn't stop what takes the TV's MAC address too, or is behind the same repeater. And what the table doesn't
// have, such as a TV behind a router, is taken at its word: there's nothing to tell it by.

// None of these is follow.ErrAnother, as it may well be the TV: on a cable since today, or one on a cable that was
// saved with its Wi-Fi's address and hasn't started yet.
var (
	errNewMAC = device.Errorf(device.ErrRefused, newMAC+"If the TV changed between Wi-Fi and a cable, run rimokon setup to confirm it")
	// at an address from RIMOKON_SAMSUNG_HOST, which setup is never about
	errNewMACGiven = device.Errorf(device.ErrRefused, newMAC+"If it's the TV, run rimokon pair to pair with it again")
	errDoesntSay   = device.Errorf(device.ErrNoAnswer, "something answers at the TV's address, but doesn't say which TV it is, "+
		"so the pairing token wasn't sent. If the TV is starting, try again in a minute")
)

const newMAC = "something answers at the TV's address with a MAC address that isn't known for the TV, so the pairing token wasn't sent. "

// stayedHere says whether err is that the token wasn't sent to what's at the TV's address, and may be the TV.
func stayedHere(err error) bool {
	return errors.Is(err, errNewMAC) || errors.Is(err, errNewMACGiven) || errors.Is(err, errDoesntSay)
}

// lookFirst is an error that has the TV looked for elsewhere before it's said.
type lookFirst struct{ error }

func (lookFirst) Is(target error) bool { return target == follow.ErrAnother }

// peerWait is how long the neighbour table may take on a connection that's to carry the token. Linux reads it at
// once. A Mac runs a program for it, and while that's slow nothing is known, which lets the token go.
const peerWait = time.Second

// peerMAC is the MAC address of who is at the other end of a connection to h, "" when the table doesn't have it.
// It goes by the address connected to: h may be a name, and anything on the network can answer to one.
func peerMAC(h string, peer net.Addr) string {
	at, ok := peer.(*net.TCPAddr)
	if !ok || route.Marked(h) {
		return ""
	}
	return macWithin(at.AddrPort().Addr().Unmap().String(), peerWait)
}

// known says whether a MAC address is one a TV can have.
func known(mac string) bool {
	m := config.NormMAC(mac)
	return m != "" && m != "000000000000"
}

// kept is the token there is for the TV, and the file it's in now: tokenFile moves that of a TV which was paired by
// its address, before it was set up.
func (d *Driver) kept() (file, token string) {
	file = d.savedToken(override())
	token, ok := pair.Load(file)
	if !ok && !d.elsewhere() {
		file = overrideToken(d.host)
		token, _ = pair.Load(file)
	}
	return file, token
}

// mayShow is why token, which is in file, isn't shown to what has this MAC address in the neighbour table, and nil
// when it may be. saysNothing: it doesn't say which TV it is.
func (d *Driver) mayShow(file, token, mac string, saysNothing bool) error {
	saved := d.mac
	if d.elsewhere() {
		saved = "" // that's the other TV's
	}
	its := pair.MACs(file, token)
	switch {
	case token == "" || !known(mac) || discover.SameMAC(mac, saved) || slices.Contains(its, config.NormMAC(mac)):
		return nil
	case len(its) == 0 && !known(saved): // nothing is known of the TV: it's the first that takes the token
		return nil
	case saysNothing:
		return errDoesntSay
	case d.elsewhere():
		return errNewMACGiven
	}
	return errNewMAC
}

// tookAt says whether the TV took its token at this MAC address before.
func (d *Driver) tookAt(mac string) bool {
	return slices.Contains(pair.MACs(d.kept()), config.NormMAC(mac))
}

// noteMAC notes that the TV took token, which is in file, at this MAC address.
func (d *Driver) noteMAC(file, token, mac string) error {
	if token == "" || !known(mac) || slices.Contains(pair.MACs(file, token), config.NormMAC(mac)) {
		return nil // so that the settings aren't locked each time the TV is connected to
	}
	_, err := d.keep(file, func() error {
		if now, _ := pair.Load(file); now != token { // another command has paired meanwhile
			return nil
		}
		return pair.TookAt(file, token, config.NormMAC(mac))
	})
	return err
}

// NewMAC says whether the TV has a token that isn't shown at this MAC address (device.MACKeeper).
func (d *Driver) NewMAC(mac string) bool {
	file, token := d.kept()
	return d.mayShow(file, token, mac, false) != nil
}

// KeepMAC has the token shown at this MAC address from now on.
func (d *Driver) KeepMAC(mac string) error {
	file, token := d.kept()
	return d.noteMAC(file, token, mac)
}

// Is says whether the TV at host is this one, as far as it can be told without showing it anything, and whether
// it can (device.Recogniser).
func (d *Driver) Is(ctx context.Context, host string) (bool, bool) {
	in, ok := d.deviceInfo(ctx, host, identityWait)
	if !ok {
		return false, false
	}
	who := d.whose(in, macOf(host))
	return who == same, who == same || who == another
}

// SameCard says whether what's at host has a MAC address that's known for the TV, and whether that can be told.
func (d *Driver) SameCard(host string) (bool, bool) {
	mac := macOf(host)
	return discover.SameMAC(mac, d.mac) || d.tookAt(mac), known(mac)
}

// wakeAt are the MAC addresses at which the TV may hear a wake packet: the saved one, which is often its Wi-Fi's, and
// those at which it took its token. On a cable it wakes by the cable's.
func (d *Driver) wakeAt() []string {
	known := pair.MACs(d.kept())
	if d.mac == "" {
		return known
	}
	return append([]string{d.mac}, slices.DeleteFunc(known, func(mac string) bool { return discover.SameMAC(mac, d.mac) })...)
}
