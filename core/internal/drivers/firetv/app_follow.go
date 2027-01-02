package firetv

import (
	"context"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// appLink is what the apps on the TV play (device.AppLink), by a connection that stays for as long as a call does.
type appLink struct{ *session }

// FollowApp links to the app that plays (device.AppFollower). Nobody asked for it, so a TV that doesn't know this
// computer isn't made to ask.
func (d *Driver) FollowApp(ctx context.Context) (device.AppLink, error) {
	s, err := d.Connect(ctx, device.PairNever)
	if err != nil {
		return nil, err
	}
	return appLink{s.(*session)}, nil
}

func (l appLink) Now(ctx context.Context) (*device.Playing, error) {
	st, err := l.now(ctx, l.tv())
	return st.playing, err
}

// Tell has the app that plays go on, or pause.
func (l appLink) Tell(ctx context.Context, play bool) error {
	if play {
		return l.media(ctx, "play", 1)
	}
	return l.media(ctx, "pause", 1)
}
