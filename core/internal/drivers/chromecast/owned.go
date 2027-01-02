package chromecast

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/castv2"
)

// These match the ownership errors of the media protocol.
var (
	ErrOwnedMediaReplaced    = castv2.ErrOwnedMediaReplaced
	ErrOwnedMediaUnconfirmed = castv2.ErrOwnedMediaUnconfirmed
	ErrOwnedMediaFinished    = castv2.ErrOwnedMediaFinished
)

// OwnedVideo is a specific video load on a specific connection. Unlike the
// ordinary transport commands, this handle is tied to the confirmed app and
// media session on the original connection.
type OwnedVideo struct {
	session *Session
	conn    *castv2.Conn
	media   *castv2.OwnedMedia
}

// LoadOwnedVideo sends a local screen pattern and returns its verified ownership
// handle. It uses the same media receiver and LOAD payload as an ordinary cast.
// After LOAD starts, a caller cancellation still allows its bounded reply to
// establish ownership for cleanup. A handle may accompany the cancellation.
// Without a reply the error is ErrOwnedMediaUnconfirmed; with any other but
// ErrOwnedMediaReplaced, the video isn't on the device.
func (s *Session) LoadOwnedVideo(ctx context.Context, url, title string) (*OwnedVideo, error) {
	deadline := time.Now().Add(45 * time.Second)
	launch, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	c, up := s.caster.link.conn()
	if !up || s.Gone() {
		return nil, ErrOwnedMediaUnconfirmed
	}
	if !strings.HasPrefix(url, "http://") {
		return nil, ErrOwnedMediaUnconfirmed
	}
	app, err := c.Launch(launch, castv2.MediaReceiver)
	if err != nil {
		return nil, err
	}
	if err := launch.Err(); err != nil {
		return nil, err
	}
	s.caster.app, s.caster.expected = castv2.MediaReceiver, url
	// A sent LOAD may already be playing. Wait for that same request's reply,
	// even if Ctrl-C ended the command, within the original bounded deadline.
	loading, finish := context.WithDeadline(context.WithoutCancel(ctx), deadline)
	defer finish()
	media, err := c.LoadOwned(loading, app, castv2.Video{URL: url, Mime: "video/mp4", Title: title})
	if err != nil {
		if !errors.As(err, new(castv2.RefusedError)) && !errors.Is(err, ErrOwnedMediaReplaced) {
			err = ErrOwnedMediaUnconfirmed // no answer: it may play
		}
		if ctx.Err() != nil {
			err = errors.Join(ctx.Err(), err)
		}
		return nil, err
	}
	return &OwnedVideo{session: s, conn: c, media: media}, ctx.Err()
}

func (v *OwnedVideo) connected() bool {
	c, up := v.session.caster.link.conn()
	return up && c == v.conn && !v.session.Gone()
}

func (v *OwnedVideo) Check(ctx context.Context) error {
	if v == nil || !v.connected() {
		return ErrOwnedMediaUnconfirmed
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	return v.media.Check(ctx)
}

func (v *OwnedVideo) Control(ctx context.Context, action string) error {
	if v == nil || !v.connected() {
		return ErrOwnedMediaUnconfirmed
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	return v.media.Control(ctx, strings.ToUpper(action))
}

// InStandby asks the Cast device at host whether its TV is off, as the TV says over HDMI-CEC, or the device
// itself when it is the TV. It only asks: launching an app or loading a video would turn the TV on.
func InStandby(ctx context.Context, host string) (bool, error) {
	c, err := castv2.Dial(ctx, host)
	if err != nil {
		return false, err
	}
	defer c.Close()
	return c.Receiver().Standby, nil
}
