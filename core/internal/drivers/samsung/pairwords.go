package samsung

import (
	"context"
	"errors"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

// A TV may say No with no prompt, since it was told No before; that looks just as when somebody
// says it now. The way back is the same for both, and for a prompt that never showed.
var pairWords = device.PairWords{
	device.PairDenied:     {Seen: "The TV refused this computer.", Try: forgetRimokon},
	device.PairUnanswered: {Seen: "Nobody answered the prompt on the TV.", Try: "accept the prompt on the TV. If none appears, " + forgetRimokon},
	device.PairNoWord:     {Seen: "The TV didn't say whether it lets this computer in.", Try: "accept the prompt on the TV. If none appears, " + forgetRimokon},
	device.PairStandby:    {Seen: "The TV is in standby.", Try: "turn it on and run it again."},
	device.PairPortShut: {Seen: "The TV's address answers, but refuses the remote's port.",
		Likely: "the TV is still starting.", Try: "wait a minute and run it again."},
	device.PairSlow: {Seen: "The TV took the connection, but its remote control didn't answer in time.",
		Likely: "the TV is still starting.", Try: "wait a minute and run it again."},
}

// toDo is what to do when the TV didn't take something, because of err.
func (d *Driver) toDo(err error) string {
	pair := "run: rimokon pair"
	if d.name != "" {
		pair = "run: rimokon -t " + d.name + " pair"
	}
	switch device.PairCauseOf(err) {
	case device.PairDenied:
		return "It refuses this computer: " + offTheList + ", then " + pair
	case device.PairUnanswered:
		return "Try again and accept the prompt on the TV. If it shows none, " + offTheList + ", then " + pair
	case device.PairNoWord: // it hangs, or has forgotten this computer and asks again, for which pair gives it longer
		return "Is it on and paired? If it asks whether to allow this computer, " + pair
	}
	if errors.Is(err, device.ErrUnreachable) || errors.Is(err, errSilent) {
		return route.Lost(d.now(), "Is it on and paired?")
	}
	return "Is it on and paired?"
}

// The kinds of a remoteErr that also say why (device.PairCauseOf).
var (
	errDenied   = errors.Join(device.ErrNotPaired, device.ErrPairDenied)
	errPortShut = errors.Join(device.ErrUnreachable, syscall.ECONNREFUSED)
	errSilent   = errors.Join(device.ErrNoAnswer, errors.New("nothing took the connection"))
	errNoWord   = errors.Join(device.ErrNoAnswer, device.ErrPairNoWord)
	errSlow     = errors.Join(device.ErrNoAnswer, device.ErrPairSlow)
)

// standby is ErrOff for a TV that says it's in standby, else nil: an answer without a power
// state, or with one that isn't known, says nothing about it.
func (in info) standby() error {
	if state, _ := in.dev.Get("PowerState").(string); in.described && state == "standby" {
		return device.ErrOff
	}
	return nil
}

// InStandby asks the TV at the address set up what it is (device.StandbyTeller).
func (d *Driver) InStandby(ctx context.Context) bool {
	in, ok := d.deviceInfo(ctx, d.host, restWait)
	return ok && in.standby() != nil
}

// TooOld asks the TV at the address set up what it is (device.AgeTeller): one of 2014 or 2015 answers there as well.
func (d *Driver) TooOld(ctx context.Context) bool {
	in, ok := d.deviceInfo(ctx, d.host, 3*time.Second)
	if !ok {
		return false
	}
	model, _ := in.dev.Get("model").(string)
	return discover.SamsungBefore2016(model)
}
