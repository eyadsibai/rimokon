package mpris

import (
	"context"
	"io"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// Options are what beam mpris is run with: one type for every platform, so a field can't be
// added to one and not the other.
type Options struct {
	Stdout, Stderr io.Writer
	Beam           string // the beam it runs: beam tv <key>, beam tv status, beam vol
	Cast           string // the cast it runs, for the caster's keys
	Remote         bool   // the TV has one: with only something to cast to, only what's cast is shown
	Asked          bool   // the TV is asked now and then what it plays
	Config         string // the settings: looks at their TV by others are listened to; "" when it's for a TV of its own
	Speaker        bool   // a speaker is linked: beam vol is the speaker's, so no volume is offered

	// For a call on this computer
	Casting func() device.AppLink                         // a link to what's cast
	Follow  func(context.Context) (device.AppLink, error) // and one to the app on the TV's screen; nil when that never says what it does
}
