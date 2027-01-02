package dlnatv

import (
	"context"
	"errors"
	"net/url"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
)

// appLink is the TV's player, where any program can send a video, on a phone for example (device.AppLink). What
// the TV's own apps do isn't said there.
type appLink struct {
	player *dlna.Player
	host   string
}

// FollowApp links to the TV's player (device.AppFollower).
func (d *Driver) FollowApp(ctx context.Context) (device.AppLink, error) {
	host, err := d.Host(ctx)
	if err != nil {
		return nil, err
	}
	port, err := dlna.Port()
	if err != nil {
		return nil, err
	}
	player, err := dlna.FindPlayer(ctx, host, port)
	if errors.Is(err, dlna.ErrDiscoveryTimeout) {
		return nil, device.Wrap(device.ErrUnreachable, "", err)
	}
	if err != nil {
		return nil, err
	}
	return appLink{player, host}, nil
}

// playerStates are those of the player in which something plays, or is about to.
var playerStates = map[string]string{"PLAYING": "playing", "PAUSED_PLAYBACK": "paused", "TRANSITIONING": "starting", "LG_TRANSITIONING": "starting"}

// Now has the address of what was sent there as its ID. It's for telling one video from another, and not for
// a log: it may be private.
func (l appLink) Now(ctx context.Context) (*device.Playing, error) {
	said := l.player.State(ctx)
	if said == "?" {
		return nil, device.Errorf(device.ErrNoAnswer, "the TV's player didn't say whether it plays")
	}
	state := playerStates[said]
	if state == "" {
		return nil, nil
	}
	now := &device.Playing{State: state, Position: -1}
	now.ID, _ = l.player.MediaURI(ctx) // ("" from a player that doesn't say it)
	at, known, length := l.player.Position(ctx)
	if length == 0 && state != "starting" && l.fromHere(ctx, now.ID) { // (what it still loads may have none yet)
		if !known {
			return nil, device.Errorf(device.ErrNoAnswer, "the TV's player didn't say where its video is")
		}
		return nil, nil // this computer's own sound or screen, which another program sends: it may be the call
	}
	if known {
		now.Position = time.Duration(at) * time.Second
	}
	return now, nil
}

// fromHere says whether the player has this from this computer.
func (l appLink) fromHere(ctx context.Context, link string) bool {
	u, err := url.Parse(link)
	if err != nil {
		return false
	}
	here, err := dlna.Facing(ctx, l.host)
	return err == nil && u.Hostname() == here
}

func (l appLink) Tell(ctx context.Context, play bool) error {
	if play {
		return l.player.Play(ctx, 10*time.Second)
	}
	return l.player.Pause(ctx)
}

func (l appLink) Close() error { return nil }
