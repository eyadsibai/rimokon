package androidtv

import (
	"context"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// appLink is what the apps on the TV play, which only network debugging says (device.AppLink).
type appLink struct{ d *Driver }

// FollowApp links to the app that plays (device.AppFollower). There's none without network debugging.
func (d *Driver) FollowApp(context.Context) (device.AppLink, error) {
	if !d.adb() {
		return nil, nil
	}
	return appLink{d}, nil
}

func (l appLink) Now(ctx context.Context) (*device.Playing, error) { return l.d.Playing(ctx) }

// Tell presses play or pause for the app that plays, and not for the one that's on the screen.
func (l appLink) Tell(ctx context.Context, play bool) error {
	t, err := l.d.adbDevice(ctx, "play on, or pause", adbTimeout)
	if err != nil {
		return err
	}
	key := "pause"
	if play {
		key = "play"
	}
	return t.mediaKeys(ctx, key, 1)
}

func (l appLink) Close() error { return nil }
