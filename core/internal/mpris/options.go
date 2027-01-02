package mpris

import (
	"context"
	"io"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// Options are what rimokon mpris is run with: one type for every platform, so a field can't be
// added to one and not the other.
type Options struct {
	Stdout, Stderr io.Writer
	Rimokon        string // the rimokon it runs: rimokon tv <key>, rimokon tv status, rimokon vol
	Cast           string // the cast it runs, for the caster's keys
	Remote         bool   // the TV has one: with only something to cast to, only what's cast is shown
	Asked          bool   // the TV is asked now and then what it plays
	Config         string // the settings: what other remotes do to their TVs is listened to; "" when its TV is at an address that they don't know
	TV             string // the TV it's for, when that's not the default one: looks at that are nothing to it then
	Speaker        bool   // a speaker is linked: rimokon vol is the speaker's, so no volume is offered

	// For a call on this computer
	Casting func() device.AppLink                         // a link to what's cast
	Follow  func(context.Context) (device.AppLink, error) // and one to the app on the TV's screen; nil when that never says what it does
}
