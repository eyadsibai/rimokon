package chromecast

import (
	"context"
	"fmt"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// appLink is what the app on the device plays, whoever sent it there (device.AppLink).
type appLink struct{ youtubeApp }

// FollowApp links to the device, whatever is on it (device.AppFollower).
func (d *Driver) FollowApp(ctx context.Context) (device.AppLink, error) {
	c, _, err := d.dial(ctx, true)
	if err != nil {
		return nil, err
	}
	return appLink{youtubeApp{c}}, nil
}

// Now gives what was sent there an ID of its own: the same video sent again is another.
func (l appLink) Now(ctx context.Context) (*device.Playing, error) {
	if l.c.Err() != nil {
		return nil, device.Errorf(device.ErrNoAnswer, "the connection to the Cast device was lost")
	}
	st := l.c.Receiver()
	now, err := playing(ctx, l.c, st)
	if now != nil {
		ms, _ := l.c.Media(st.TransportID)
		now.ID = fmt.Sprintf("%s %d %s", st.SessionID, ms.SessionID, now.ID)
	}
	return now, err
}

func (l appLink) Tell(ctx context.Context, play bool) error {
	action := "pause"
	if play {
		action = "play"
	}
	return (&session{c: l.c}).Media(ctx, action)
}
