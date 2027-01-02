package device

import "context"

// AppFollower is a Driver of a TV that says whether the app on its screen plays. rimokon mpris pauses that
// for a call on this computer, and has it play on afterwards, if it's still as it was left.
type AppFollower interface {
	// FollowApp links to what's on the screen: for as long as the call lasts, unless the link breaks. There's
	// none (nil) for a TV that isn't set up to say it, such as an Android TV without network debugging.
	FollowApp(ctx context.Context) (AppLink, error)
}

// AppLink is a link to what plays on a TV.
type AppLink interface {
	// Now is what plays, and its State: playing and paused are what the TV itself says. Nil for nothing, and
	// for an app that doesn't say. What the TV doesn't say of its place is less than 0.
	Now(ctx context.Context) (*Playing, error)
	// Tell has it play on, or pause. That it was asked is all that this says: Now says whether it has.
	Tell(ctx context.Context, play bool) error
	Close() error
}
