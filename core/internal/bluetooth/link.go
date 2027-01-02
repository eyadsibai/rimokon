package bluetooth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dbus"
)

// The agent answers what BlueZ asks while it pairs the one device that a person named, and says no for any
// other. It's never BlueZ's default one: the desktop's own goes on answering for everything else.
const agentPath = dbus.ObjectPath("/rimokon/agent")

// oldPIN is what speakers from before 2007 ask for; they have no buttons to set another.
const oldPIN = "0000"

// soundServices are a speaker's sound (A2DP, by either of its ids) and its buttons for it (AVRCP, likewise).
var soundServices = []string{
	audioSink,
	"0000110d-0000-1000-8000-00805f9b34fb",
	"0000110c-0000-1000-8000-00805f9b34fb",
	"0000110e-0000-1000-8000-00805f9b34fb",
}

func (r *radio) answer(pairing dbus.ObjectPath, m *dbus.Message) {
	var of dbus.ObjectPath
	if len(m.Body) > 0 {
		of, _ = m.Body[0].(dbus.ObjectPath)
	}
	switch {
	case m.Sender != r.owner || m.Interface != agentType || m.Path != agentPath:
		r.bus.ReplyError(m, "org.freedesktop.DBus.Error.UnknownObject", "nothing is here")
	case m.Member == "Release" || m.Member == "Cancel":
		r.bus.Reply(m, "")
	case pairing == "" || of != pairing:
		r.bus.ReplyError(m, service+".Error.Rejected", "nobody here asked for this device")
	case m.Member == "RequestAuthorization", m.Member == "RequestConfirmation": // may it pair, is this the number: the person named it
		r.bus.Reply(m, "")
	case m.Member == "RequestPinCode":
		r.bus.Reply(m, "s", oldPIN)
	case m.Member == "AuthorizeService" && forSound(m):
		r.bus.Reply(m, "")
	default: // a keyboard's questions among them
		r.bus.ReplyError(m, service+".Error.Rejected", "only sound goes to this device")
	}
}

// forSound is whether a device asks to use what its sound needs. Anything else it may not: what calls itself a
// speaker could be a keyboard too, and type on this computer.
func forSound(m *dbus.Message) bool {
	if len(m.Body) != 2 {
		return false
	}
	uuid, _ := m.Body[1].(string)
	return slices.Contains(soundServices, uuid)
}

func (r *radio) answersFor(d dbus.ObjectPath) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pairing = d
}

// pair pairs with a device, and says what went wrong in words for a person. Ended early, it leaves the
// device as it was.
func (r *radio) pair(ctx context.Context, d device, p pace) error {
	after := context.WithoutCancel(ctx)
	r.answersFor(d.path)
	defer r.answersFor("")
	// A speaker has neither a display nor buttons, so there's nothing to compare
	if err := r.shortly(ctx, rootPath, managerType, "RegisterAgent", "os", agentPath, "NoInputNoOutput"); err != nil {
		return r.why(ctx, err, "can't pair")
	}
	defer r.shortly(after, rootPath, managerType, "UnregisterAgent", "o", agentPath)
	within, cancel := context.WithTimeout(ctx, p.pair)
	defer cancel()
	err := r.tell(within, d.path, deviceType, "Pair", "")
	if within.Err() != nil {
		r.shortly(after, d.path, deviceType, "CancelPairing", "")
	}
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err == nil, is(err, "AlreadyExists"):
		return nil
	case within.Err() != nil, is(err, "AuthenticationTimeout"):
		return fmt.Errorf("nobody allowed this computer on %s in time. Try again, and allow it there when it asks", d.called())
	case is(err, "AuthenticationRejected", "AuthenticationCanceled"):
		return fmt.Errorf("%s refused this computer. Try again, and allow it there when it asks", d.called())
	case is(err, "AuthenticationFailed"):
		return fmt.Errorf("%s and this computer couldn't pair. Put %s into pairing mode again; if it still has this computer in its list, take it out there first", d.called(), d.called())
	case is(err, "ConnectionAttemptFailed"):
		return errNoAnswer(d)
	}
	return r.why(ctx, err, "can't pair with "+d.called())
}

func errNoAnswer(d device) error {
	if d.paired {
		return fmt.Errorf("%s doesn't answer. Switch it on near this computer, and try again", d.called())
	}
	return fmt.Errorf("%s doesn't answer. Switch it on near this computer, put it into pairing mode, and try again", d.called())
}

func errNoSpeaker(d device) error {
	return fmt.Errorf("%s doesn't play sound over Bluetooth", d.called())
}

// tries is how often a connection is tried: many a speaker refuses the first one right after it was
// switched on, or paired.
const tries = 3

// connect connects a paired device's sound, and nothing else of it.
func (r *radio) connect(ctx context.Context, d device, p pace) error {
	within, cancel := context.WithTimeout(ctx, p.connect)
	defer cancel()
	var err error
	for try := 1; ; {
		err = r.tell(within, d.path, deviceType, "ConnectProfile", "s", audioSink)
		if err == nil || is(err, "AlreadyConnected") {
			return nil
		}
		if within.Err() != nil {
			break
		}
		// It connects by itself meanwhile, as some do right after they've paired
		busy := is(err, "InProgress") || says(err, "br-connection-busy")
		if !busy {
			try++
		}
		if try > tries || !busy && !says(err, "page-timeout", "refused", "aborted", "timeout", "unknown", "sdp-search", "canceled") || !pause(within, 2*p.look) {
			break
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	now, _, _ := r.now(ctx, d)
	now.alias = d.shown()
	switch {
	case within.Err() != nil, says(err, "page-timeout", "timeout"):
		return errNoAnswer(now)
	case says(err, "refused", "aborted", "busy"):
		return fmt.Errorf("%s refused the connection. It may be connected to a phone or another computer: disconnect it there, and try again", d.called())
	case says(err, "key-missing"):
		return fmt.Errorf("%s doesn't know this computer any more. Remove %s from this computer's Bluetooth devices, put it into pairing mode, and try again", d.called(), d.called())
	case is(err, "NotAvailable") || says(err, "profile-unavailable"):
		if r.pickAdapter(ctx, "") == nil && !r.adapter.plays {
			return ErrNoSound
		}
		return errNoSpeaker(d)
	}
	return r.why(ctx, err, "can't connect to "+d.called())
}

// why is an error of BlueZ's, or that Bluetooth has been switched off meanwhile.
func (r *radio) why(ctx context.Context, err error, doing string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if off := r.pickAdapter(ctx, ""); off != nil {
		return off
	}
	var e *dbus.Error
	if errors.As(err, &e) && e.Message != "" {
		return fmt.Errorf("%s: this computer's Bluetooth service says %q", doing, e.Message)
	}
	return fmt.Errorf("%s: %w", doing, err)
}

// disconnect ends what n says was connected. What's gone already, or switched off, needs nothing.
func disconnect(ctx context.Context, n note) {
	if n.Link == "" {
		return
	}
	bus, err := dbus.System()
	if err != nil {
		return
	}
	defer bus.Close()
	r := &radio{bus: bus}
	all, err := r.objects(ctx)
	if err != nil {
		return
	}
	for path, types := range all {
		if types[deviceType].text("Address") != n.Address {
			continue
		}
		if n.Link == onlySound {
			r.tell(ctx, path, deviceType, "DisconnectProfile", "s", audioSink)
			continue
		}
		r.tell(ctx, path, deviceType, "Disconnect", "")
	}
}

// plays is whether a device has said that it plays sound. mayNot is for one that, by its class, is a phone
// or a keyboard, say, and hasn't said so.
func (d device) plays() bool { return slices.Contains(d.offers, audioSink) }

func (d device) mayNot() bool {
	const ( // of a device's class: what kind it is, and what it's for
		kind, audioVideo = 0x1f00, 0x0400
		plays, sound     = 1 << 18, 1 << 21
	)
	return !d.plays() && d.class != 0 && d.class&kind != audioVideo && d.class&(plays|sound) == 0
}

// pause waits, and says whether ctx still goes on.
func pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-time.After(d):
		return true
	case <-ctx.Done():
		return false
	}
}
