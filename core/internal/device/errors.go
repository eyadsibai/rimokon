package device

import (
	"errors"
	"fmt"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// The kinds of failure every driver reports. errors.Is(err, ErrOff) and so on work on an
// *Error of that kind.
var (
	ErrOff         = errors.New("the TV is off")
	ErrUnreachable = errors.New("the TV can't be reached")
	ErrNoAnswer    = errors.New("the TV didn't answer")
	ErrRefused     = errors.New("the TV refused")
	// ErrBadReply is a device that answered, but not with what was asked (a reply without
	// the value, one cut off at the size read): said in the kind's words, exit 1.
	ErrBadReply  = errors.New("the reply didn't say what was asked")
	ErrNotPaired = errors.New("not paired with the TV")
	// ErrBusy is a TV another command is using, through what only one at a time can use
	// (HDMI-CEC's adapter): said in the kind's words, exit 1; rimokon pipe asks again later.
	ErrBusy = errors.New("the TV is busy")
	// ErrCantDo is a TV that can't do it now, for a reason the user can fix (no MAC
	// address saved yet, no such media control): said in the kind's words, exit 1.
	ErrCantDo = errors.New("the TV can't do that")
	// ErrUnsupported is a kind of TV that can't do it at all (Samsung can't list its
	// inputs): rimokon says "rimokon: the <tv> (<kind>) can't <thing>", exit 2, for every kind.
	// Make one with Unsupported.
	ErrUnsupported = errors.New("the TV can't do that at all")
	// ErrSaid is a command that failed and has said all there is to say (a status that
	// prints "no"): rimokon exits 1 and adds nothing.
	ErrSaid = errors.New("failed, as already said")
	// ErrNoTV is no TV set up, and none found without that. It's under an Error of another
	// kind; rimokon says it in its own words, whatever the command (#784).
	ErrNoTV = errors.New("no TV is set up")
	// ErrUnconfirmed is Session.Mute's answer when it sent the change but the TV didn't report
	// it in time (or couldn't be asked): the request was taken, so rimokon says so and exits 0.
	ErrUnconfirmed = errors.New("sent; the TV hasn't confirmed it yet")
	// ErrSuperseded is Session.Mute's answer when the TV refused the change and a later mute
	// or unmute replaced it before a retry: the TV didn't take this one, and the later one is
	// what it ends with. rimokon says so and exits 1.
	ErrSuperseded = errors.New("superseded by a later mute/unmute")
	// ErrAdapterTimeout is an HDMI-CEC adapter that stalled, rather than a TV that answered
	// with an unknown power state. It's under an Error of kind ErrNoAnswer.
	ErrAdapterTimeout = errors.New("cec-client timed out")
	// ErrPairPromptTimeout is a TV that showed its pairing prompt and got no answer: not
	// paired, too.
	ErrPairPromptTimeout = fmt.Errorf("pairing prompt timed out: %w", ErrNotPaired)
)

// Error is a driver's failure: its kind (one of the Err values above), what to tell the
// user, and the error underneath, if any.
type Error struct {
	Kind error
	Msg  string
	Err  error
	// Named says that Msg has the name of the TV or speaker it's about, so that nobody puts it in front as well.
	Named bool
}

func (e *Error) Error() string {
	switch {
	case e.Msg != "":
		return e.Msg
	case e.Err != nil:
		return e.Err.Error()
	}
	return e.Kind.Error()
}

// Is makes errors.Is(err, ErrOff) true for an Error of kind ErrOff.
func (e *Error) Is(target error) bool { return target == e.Kind }

func (e *Error) Unwrap() error { return e.Err }

// Named reports whether the words of err have the name of the TV or speaker they're about.
func Named(err error) bool {
	var e *Error
	for errors.As(err, &e) && e.Msg == "" { // its words are those of the error underneath
		err = e.Err
	}
	return e != nil && e.Named
}

// Errorf is an Error of this kind saying msg.
func Errorf(kind error, msg string) *Error { return &Error{Kind: kind, Msg: msg} }

// Wrap is err as an Error of this kind, saying msg ("" says err's own message).
func Wrap(kind error, msg string, err error) *Error { return &Error{Kind: kind, Msg: msg, Err: err} }

// Unsupported is an Error of kind ErrUnsupported: the TV can't <what> ("list its apps"),
// said "can't <what>".
func Unsupported(what string) *Error { return &Error{Kind: ErrUnsupported, Msg: "can't " + what} }

// KindOf is the kind of err (ErrOff, ...), or nil when it isn't one of them.
func KindOf(err error) error {
	for _, k := range []error{ErrOff, ErrUnreachable, ErrNoAnswer, ErrRefused, ErrBadReply, ErrNotPaired, ErrBusy,
		ErrCantDo, ErrUnsupported} {
		if errors.Is(err, k) {
			return k
		}
	}
	return nil
}

// NoAddress is the failure of a TV that's set up without its address, of a kind that isn't looked for.
func NoAddress() error {
	return Errorf(ErrCantDo, "set the TV's host in "+config.ConfigFile()+" (or run: rimokon setup)")
}
