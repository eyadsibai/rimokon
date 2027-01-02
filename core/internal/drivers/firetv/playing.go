package firetv

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/androidkeys"
	"github.com/eyadsibai/rimokon/core/internal/shared/androidshell"
)

// seekSettle is how long it takes until the TV says where a step in what plays got to. It's a variable for the tests.
var seekSettle = androidshell.SeekSettle

// player is what plays on the TV.
func (s *session) player(tv shellTV) androidshell.Player {
	return androidshell.Player{TV: tv, Known: known(), Step: s.media, Settle: seekSettle}
}

// media presses play, pause, fast-forward or rewind as often as it's told. Android 11 and later have a quick command for
// that, which goes to the app that plays. Before, each such command would take as long to start as all the keys together.
func (s *session) media(ctx context.Context, key string, times int) error {
	api, err := s.level(ctx)
	if err != nil {
		return err
	}
	if api >= android11 {
		_, err := s.ask(ctx, strings.Join(slices.Repeat([]string{"cmd media_session dispatch " + key}, times), "; "), commandWait)
		return err
	}
	code, _ := androidkeys.Media(cmp.Or(map[string]string{"fast-forward": "ff", "rewind": "rew"}[key], key))
	return s.also(ctx, slices.Repeat([]int{code}, times)...)
}

// Playing is what plays (device.Seeker). It leaves out what the app takes, as it doesn't ask which one is in front.
func (d *Driver) Playing(ctx context.Context) (now *device.Playing, err error) {
	err = d.with(ctx, func(s *session) (err error) {
		now, err = s.player(s.tv()).Playing(ctx)
		return err
	})
	return now.InFront(""), err
}

// Seek goes to a place in what plays, in the steps that the app's own fast-forward and rewind have (device.Seeker).
func (d *Driver) Seek(ctx context.Context, to time.Duration, relative bool) (landed time.Duration, err error) {
	landed = -1
	err = d.with(ctx, func(s *session) (err error) {
		landed, err = s.player(s.tv()).Seek(ctx, to, relative)
		return err
	})
	return landed, err
}
