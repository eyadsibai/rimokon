package samsung

import (
	"context"
	"errors"
	"fmt"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

// The remote WebSocket opens links in the browser and videos in YouTube. Keep the launch's metaTag out
// of logs and errors because it holds the link or video ID.

// browser is the TV's web browser.
const browser = "org.tizen.browser"

// mediaKeys are the media commands' keys.
var mediaKeys = map[string]string{"play": "KEY_PLAY", "pause": "KEY_PAUSE", "stop": "KEY_STOP",
	"ff": "KEY_FF", "rew": "KEY_REWIND"}

// launch sends ed.apps.launch and returns without waiting for the app to open.
func (s *session) launch(ctx context.Context, app, kind, meta string) error {
	c, err := s.open(ctx)
	if err == nil {
		err = c.send(request("ms.channel.emit", "event", "ed.apps.launch", "to", "host",
			"data", obj("action_type", kind, "appId", app, "metaTag", meta)))
	}
	var re *remoteErr
	if errors.As(err, &re) {
		return device.Wrap(re.kind, fmt.Sprintf("TV didn't accept it (%s). %s", re.why, s.d.toDo(err)), err)
	}
	return err // nil, or no TV set up (said as it is)
}

// Open opens url in the TV's web browser (device.Opener).
func (s *session) Open(ctx context.Context, url string) error {
	return s.launch(ctx, browser, "NATIVE_LAUNCH", url)
}

// Media presses the media key for action (device.MediaKeys).
func (s *session) Media(ctx context.Context, action string) error {
	k, ok := mediaKeys[action]
	if !ok {
		return device.Unsupported(action)
	}
	return s.arrived(ctx, s.press(ctx, k))
}

// youtubeApp is the YouTube app's id on Samsung TVs.
var youtubeApp = apps.Find("YouTube").IDs("samsung")[0]

// PlayYouTube plays the video a link (or an id) names in the TV's YouTube app, by deep
// link (device.YouTubePlayer). The link is read before the TV is looked for. A TV that's off is
// woken by who calls this (PrepareAppLaunch), as for any other app.
func (d *Driver) PlayYouTube(ctx context.Context, link string, say func(string)) error {
	id, err := youtube.ParseID(link)
	if err != nil {
		return err
	}
	s, err := d.Connect(ctx, device.PairIfNeeded)
	if err != nil {
		return err
	}
	defer s.Close()
	return s.(*session).launch(ctx, youtubeApp, "DEEP_LINK", "v="+id)
}
