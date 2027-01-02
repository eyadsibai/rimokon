package cli

import (
	"errors"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/follow"
)

// reason is why a TV can't be controlled now, which status --json has in tv.reason. The bar, the apps and the phone's
// page each say it in words of their own (#185).
type reason string

const (
	whyOff         reason = "off"             // it says so itself
	whyUnreachable reason = "unreachable"     // nothing answers at its address: it's off, or away
	whySearching   reason = "searching"       // no address is saved for it, and it was looked for in vain
	whyAnother     reason = "another_device"  // another device has its address
	whyUnpaired    reason = "not_paired"      // this computer was never paired with it
	whyRefused     reason = "pairing_refused" // it was, and the TV doesn't take that any more
	whyOther       reason = "other"           // rimokon status says it
)

// whyNot is why the TV can't be controlled, by what its status was and what failed: "" for one that can be, and when
// none is set up. What the driver met says it, and what a pairing left here: the TV is asked nothing for it.
func (c *command) whyNot(st device.Status, err error) reason {
	cabled := device.About(c.kind).NoNetwork
	switch {
	case errors.Is(err, follow.ErrAnother): // first, as it can count as not paired too: pairing would take that device
		return whyAnother
	case st.NotPaired, errors.Is(err, device.ErrNotPaired):
		if config.OtherAddress(c.kind) == "" && device.WasPaired(c.kind, c.tv) {
			return whyRefused
		}
		return whyUnpaired
	case err == nil, c.tv == "" && config.OtherAddress(c.kind) == "":
		return ""
	case errors.Is(err, device.ErrNoTV):
		return whySearching
	case errors.Is(err, device.ErrOff):
		return whyOff
	case errors.Is(err, device.ErrAdapterTimeout), cabled && errors.Is(err, device.ErrUnreachable): // the adapter's fault
		return whyOther
	case (errors.Is(err, device.ErrUnreachable) || errors.Is(err, device.ErrNoAnswer)) && st.Answered == (device.Answered{}):
		return whyUnreachable // one that said a part of it just now is neither off nor away
	}
	return whyOther
}

// unpaired is whether pairing is what it takes.
func (r reason) unpaired() bool { return r == whyUnpaired || r == whyRefused }
