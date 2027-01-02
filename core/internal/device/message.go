package device

import (
	"context"
	"fmt"
)

// MessageChecker checks a selected receiver without waking it, showing
// anything or pairing. The caller has already resolved the address.
type MessageChecker interface {
	CheckMessage(ctx context.Context, host string) error
}

const messageLost, nothingShown = "the message wasn't shown", "nothing was shown"

// PoweredOff is whether a TV's own word for its power says that it's off.
func PoweredOff(power string) bool {
	switch power {
	case "Active Standby", "Suspend", "Standby", "standby", "off":
		return true
	}
	return false
}

// MessagePower reports a known off state. A receiver that doesn't report
// power can still show a message.
func MessagePower(name, power string) error { return offPower(name, power, messageLost) }

// PagePower is MessagePower for a presentation's pages and the screen check's patterns.
func PagePower(name, power string) error { return offPower(name, power, nothingShown) }

func offPower(name, power, lost string) error {
	switch {
	case PoweredOff(power):
		return notShown(name, ErrOff, "is off", lost, "on", nil)
	case power == "Screen Off":
		return notShown(name, ErrOff, "has its picture off", lost, "tv screen on", nil)
	}
	return nil
}

// MessageUnreachable is only for a connection failure before delivery.
// d is nil for another TV than the one set up.
func MessageUnreachable(d Driver, name string, cause error) error {
	return notShown(name, ErrUnreachable, "is off or can't be reached", messageLost, turnsOn(d), cause)
}

// MessageOff is a TV that's off as what plays its videos says, where MessagePower goes by the TV itself.
func MessageOff(d Driver, name string, cause error) error {
	return notShown(name, ErrOff, "is off", messageLost, turnsOn(d), cause)
}

// PatternUnreachable and PatternOff are those two for the screen check's patterns.
func PatternUnreachable(d Driver, name string, cause error) error {
	return notShown(name, ErrUnreachable, "is off or can't be reached", nothingShown, turnsOn(d), cause)
}

func PatternOff(d Driver, name string, cause error) error {
	return notShown(name, ErrOff, "is off", nothingShown, turnsOn(d), cause)
}

// turnsOn is the command that turns the TV on, "" when none does.
func turnsOn(d Driver) string {
	if _, ok := d.(Waker); ok {
		return "on"
	}
	return ""
}

func notShown(name string, kind error, how, lost, on string, cause error) error {
	tv, cmd := "the TV", "rimokon "
	if name != "" {
		tv, cmd = "the "+name+" TV", "rimokon -t "+name+" "
	}
	advice := "Turn it on with its own remote."
	if on != "" {
		advice = "To turn it on: " + cmd + on
	}
	return &Error{Kind: kind, Msg: fmt.Sprintf("%s %s, so %s. %s", tv, how, lost, advice), Err: cause, Named: name != ""}
}
