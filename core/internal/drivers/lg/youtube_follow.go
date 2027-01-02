package lg

import (
	"context"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

// FollowYouTube links to the YouTube app on the TV (device.YouTubeFollower). The remote's standing link
// (youtubeLink) goes on beside it.
func (d *Driver) FollowYouTube(ctx context.Context) (device.YouTubeApp, error) {
	return d.followYouTube(ctx)
}

func (d *Driver) followYouTube(ctx context.Context) (*youtube.Followed, error) {
	host, err := d.conf.findHost()
	if err != nil {
		return nil, err
	}
	return youtube.Follow(ctx, "lgtv", func(ctx context.Context) string {
		if state, screen, err := dialYoutubeContext(ctx, host, 5*time.Second); err == nil && state == "running" {
			return screen
		}
		return ""
	}), nil
}
