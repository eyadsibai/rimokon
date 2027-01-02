package samsung

import (
	"context"
	"io"
	"net"
	"net/http"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

// youTube is the YouTube app on Tizen.
const youTube = "111299001912"

// dialPorts are where a Samsung says over DIAL whether YouTube runs, and which screen of YouTube's lounge that
// has. Samsung doesn't document it: the first is in people's notes on a TV of 2019
// (https://community.smartthings.com/t/166506/12), the second was recorded on one in 2021
// (https://gist.github.com/xdavidhu/cb87f926924bc174e6073b9f0b9d764e). (The tests change them.)
var dialPorts = []string{infoPort, "8080"}

// appLink is a link to what plays in the TV's YouTube app (device.AppLink). No other app on a Samsung says it.
type appLink struct {
	d       *Driver
	youtube *youtube.Followed // once YouTube has been on the screen
}

// FollowApp links to the YouTube app, for when it's on the TV's screen (device.AppFollower).
func (d *Driver) FollowApp(context.Context) (device.AppLink, error) { return &appLink{d: d}, nil }

func (l *appLink) Now(ctx context.Context) (*device.Playing, error) {
	h, err := l.d.where(ctx)
	if err != nil {
		return nil, err
	}
	v, err := l.d.appRequest(ctx, http.MethodGet, h, youTube)
	if err != nil {
		return nil, device.Wrap(device.ErrNoAnswer, "", err)
	}
	if app, ok := v.(*jsonv.Object); !ok || app.Get("visible") != true { // another app is in front, or none
		return nil, nil
	}
	if l.youtube == nil {
		l.youtube = youtube.Follow(ctx, "Rimokon", func(ctx context.Context) string { return loungeScreen(ctx, h) })
	}
	return l.youtube.Now(ctx)
}

func (l *appLink) Tell(_ context.Context, play bool) error {
	if l.youtube == nil {
		return device.Errorf(device.ErrRefused, "YouTube isn't on the TV's screen")
	}
	return l.youtube.Tell(play)
}

func (l *appLink) Close() error {
	if l.youtube == nil {
		return nil
	}
	return l.youtube.Close()
}

// loungeScreen is the ID of the TV's screen in YouTube's lounge, "" when YouTube doesn't run or doesn't name it.
func loungeScreen(ctx context.Context, host string) string {
	for _, port := range dialPorts {
		said, err := askDIAL(ctx, "http://"+net.JoinHostPort(host, port)+"/ws/apps/YouTube")
		if state, screen, _ := youtube.ReadDIAL(said); err == nil && state == "running" && screen != "" {
			return screen
		}
	}
	return ""
}

func askDIAL(ctx context.Context, link string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Origin", "https://www.youtube.com") // some TVs answer no other
	resp, err := client(req.URL.Hostname(), identityWait).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	return string(body), err
}
