package chromecast

import (
	"context"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/castv2"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

// youtubeApp is a Cast device whose YouTube app is followed (device.YouTubeApp).
type youtubeApp struct{ c *castv2.Conn }

// FollowYouTube links to the device, whatever is on it (device.YouTubeFollower).
func (d *Driver) FollowYouTube(ctx context.Context) (device.YouTubeApp, error) {
	c, _, err := d.dial(ctx, true)
	if err != nil {
		return nil, err
	}
	return youtubeApp{c}, nil
}

func (y youtubeApp) Close() error { return y.c.Close() }

// Now asks the app, which names the video as its content.
func (y youtubeApp) Now(ctx context.Context) (*device.Playing, error) {
	st := y.c.Receiver()
	if st.AppID != castv2.YouTubeApp {
		return nil, nil
	}
	p, err := playing(ctx, y.c, st)
	if err != nil || p == nil || p.ID == "" {
		return nil, err
	}
	p.App = "YouTube"
	return p, nil
}

// playing is what the app on the device plays: st is what the device says of itself.
func playing(ctx context.Context, c *castv2.Conn, st castv2.ReceiverStatus) (*device.Playing, error) {
	if !plays(st) {
		return nil, nil
	}
	wait, cancel := route.WithTimeout(ctx, c.Host(), mediaWait)
	defer cancel()
	ms, err := c.MediaStatus(wait, st.TransportID)
	if err != nil {
		return nil, mediaFailed(c, st.TransportID, "say what it plays", "say what it plays", err)
	}
	state := map[string]string{"PLAYING": "playing", "PAUSED": "paused", "BUFFERING": "buffering"}[ms.PlayerState]
	if !ms.HasSession || state == "" {
		return nil, nil
	}
	at := ms.CurrentTime.Value
	if state == "playing" {
		at += ms.PlaybackRate * time.Since(ms.Updated).Seconds()
	}
	return &device.Playing{App: st.DisplayName, Package: st.AppID, ID: ms.ContentID, State: state,
		Position: time.Duration(max(0, at) * float64(time.Second)), Duration: time.Duration(ms.Duration.Value * float64(time.Second))}, nil
}

func (y youtubeApp) Pause(ctx context.Context) error {
	return (&session{c: y.c}).Media(ctx, "pause")
}
