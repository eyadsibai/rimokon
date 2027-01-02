package lg

import (
	"context"
	"errors"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/py"
)

// mediaInfo says what the app on screen plays, from webOS 7 on: older ones answer 404. LG doesn't document it,
// while Home Assistant and Homebridge go by it.
const mediaInfo = "ssap://com.webos.media/getForegroundAppInfo"

// appWait is how long the TV may take for an answer on the link to its app.
const appWait = 5 * time.Second

// appLink is a connection to the TV, for what the app on its screen plays (device.AppLink). Of an older webOS,
// the YouTube app alone says it, over a link of its own.
type appLink struct {
	d       *Driver
	s       *session
	older   bool
	youtube *followed
	last    *device.Playing // what Now said last
}

// FollowApp links to the app on the TV's screen (device.AppFollower).
func (d *Driver) FollowApp(ctx context.Context) (device.AppLink, error) {
	s, err := d.Connect(ctx, device.PairNever)
	if err != nil {
		return nil, err
	}
	return &appLink{d: d, s: s.(*session)}, nil
}

func (l *appLink) Now(ctx context.Context) (*device.Playing, error) {
	now, err := l.now(ctx)
	if err != nil {
		return nil, err
	}
	// Behind the screen saver, which comes by itself over what's paused, that's as it was
	if now == nil && l.last != nil && l.last.State == "paused" {
		saver, err := l.screenSaver(ctx)
		if err != nil {
			return nil, err
		}
		if saver {
			return l.last, nil
		}
	}
	l.last = now
	return now, nil
}

func (l *appLink) now(ctx context.Context) (*device.Playing, error) {
	if !l.older {
		said, err := l.s.tv.callWithin(ctx, mediaInfo, nil, appWait)
		var refused tvError
		if err == nil {
			return foregroundMedia(said), nil
		}
		if !errors.As(err, &refused) {
			return nil, typed(err)
		}
		l.older = true
	}
	app, err := foregroundWithin(ctx, l.s.tv)
	if err != nil {
		return nil, typed(err)
	}
	if app != youtubeApp {
		return nil, nil
	}
	if l.youtube == nil {
		app, err := l.d.FollowYouTube(ctx)
		if err != nil {
			return nil, err
		}
		l.youtube = app.(*followed)
	}
	return l.youtube.Now(ctx)
}

// foregroundMedia is the app that plays, or that has it paused: the first of both.
func foregroundMedia(said *py.Object) *device.Playing {
	var now *device.Playing
	apps, _ := said.Get("foregroundAppInfo").([]any)
	for _, v := range apps {
		app := py.AsObject(v)
		p := &device.Playing{App: strOr(app, "appId", ""), ID: strOr(app, "mediaId", ""), State: strOr(app, "playState", ""), Position: -1}
		if p.State == "loaded" { // it says so between starting and playing
			p.State = "starting"
		}
		if p.State == "playing" {
			return p
		}
		if now == nil {
			now = p
		}
	}
	return now
}

func foregroundWithin(ctx context.Context, tv *TV) (string, error) {
	said, err := tv.callWithin(ctx, "ssap://com.webos.applicationManager/getForegroundAppInfo", nil, appWait)
	if err != nil {
		return "", err
	}
	return strOr(said, "appId", ""), nil
}

func (l *appLink) screenSaver(ctx context.Context) (bool, error) {
	said, err := l.s.tv.callWithin(ctx, "ssap://com.webos.service.tvpower/power/getPowerState", nil, appWait)
	var refused tvError
	if errors.As(err, &refused) { // it doesn't say
		return false, nil
	}
	if err != nil {
		return false, typed(err)
	}
	return strOr(said, "state", "") == "Screen Saver", nil
}

func (l *appLink) Tell(ctx context.Context, play bool) error {
	command := "pause"
	if play {
		command = "play"
	}
	if l.youtube != nil {
		if !l.youtube.link.send(command, nil) {
			return device.Errorf(device.ErrRefused, "the TV's YouTube app didn't take it")
		}
		return nil
	}
	_, err := l.s.tv.callWithin(ctx, "ssap://media.controls/"+media[command], nil, appWait)
	return typed(err)
}

func (l *appLink) Close() error {
	if l.youtube != nil {
		l.youtube.Close()
	}
	return l.s.Close()
}
