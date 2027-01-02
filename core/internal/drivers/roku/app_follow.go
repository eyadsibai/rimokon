package roku

import (
	"context"
	"encoding/xml"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// appLink is what the channel on the screen plays (device.AppLink). A Roku says that of each channel whose
// player is its own.
type appLink struct{ *session }

// FollowApp links to the channel on the screen (device.AppFollower).
func (d *Driver) FollowApp(ctx context.Context) (device.AppLink, error) {
	s, err := d.Connect(ctx, device.PairNever)
	if err != nil {
		return nil, err
	}
	return appLink{s.(*session)}, nil
}

// playerStates are those of <player state="..."> in which something plays, or is about to.
var playerStates = map[string]string{"play": "playing", "pause": "paused", "buffer": "buffering", "startup": "starting", "open": "starting"}

func (l appLink) Now(ctx context.Context) (*device.Playing, error) {
	var p struct {
		XMLName xml.Name `xml:"player"`
		State   string   `xml:"state,attr"`
		Error   string   `xml:"error,attr"`
		Channel struct {
			ID   string `xml:"id,attr"`
			Name string `xml:"name,attr"`
		} `xml:"plugin"`
		Position string `xml:"position"`
	}
	if err := l.request(ctx, http.MethodGet, "/query/media-player", nil, &p); err != nil {
		return nil, err
	}
	state := playerStates[p.State]
	if state == "" || p.Error != "" && p.Error != "false" {
		return nil, nil
	}
	now := &device.Playing{App: p.Channel.Name, Package: p.Channel.ID, State: state, Position: -1}
	if at, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(p.Position), " ms"), 10, 64); err == nil && at >= 0 {
		now.Position = time.Duration(at) * time.Millisecond
	}
	return now, nil
}

// Tell presses the one key that there is for both, if it isn't so already.
func (l appLink) Tell(ctx context.Context, play bool) error {
	if play {
		return l.Media(ctx, "play")
	}
	return l.Media(ctx, "pause")
}
