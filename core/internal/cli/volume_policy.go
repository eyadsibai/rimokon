package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/follow"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// appWithStartupVolume opens an app with the volume that its owner gave it, set and confirmed before the
// app opens, under the lock for the output actually being adjusted. Where that can't be done safely, the
// app opens with the volume as it was, and a warning says so (#789). A level above the limit of right now
// still keeps the app closed.
func (c *command) appWithStartupVolume(ctx context.Context, session device.Session, app device.App, launch func(context.Context) error) error {
	if c.settings == nil || !c.settings.VolumeLimits().HasStartup(app.ID) {
		return launch(ctx)
	}
	err := c.atStartupVolume(ctx, session, app, launch)
	var unset *startupUnset
	if !errors.As(err, &unset) {
		return err
	}
	if err := launch(ctx); err != nil {
		return err
	}
	c.warnUnset(app, unset)
	return nil
}

// startupUnset is why an app's startup volume wasn't set. Nothing is open yet, and the volume is as it was.
type startupUnset struct {
	level int // unknownLevel when it can't be told which one this TV has
	why   error
}

func (u *startupUnset) Error() string { return u.why.Error() }

func (c *command) warnUnset(app device.App, unset *startupUnset) {
	to := c.stderr
	if c.warn != nil {
		to = c.warn
	}
	name, level := app.Name, ""
	if name == "" || name == app.ID { // a move opens an app by its ID alone
		name, _ = c.screenName(app.ID)
	}
	if unset.level != unknownLevel {
		level = fmt.Sprintf(" (%d)", unset.level)
	}
	why := textfmt.OneLine(unset.Error())
	say(to, fmt.Sprintf("warning: opened %s, but couldn't set its startup volume%s: %s", textfmt.Printable(cmp.Or(name, app.ID)), level, why))
	rimokonlog.LogSafe("rimokon", "WARN", "opened an app without its startup volume", why)
}

// atStartupVolume opens the app at its volume. An error is a *startupUnset when it may open without.
func (c *command) atStartupVolume(ctx context.Context, session device.Session, app device.App, launch func(context.Context) error) error {
	target, err := c.startupTVTarget(ctx, session)
	if err != nil {
		return err
	}
	level, speaker, found, err := target.AppStartup(ctx, c.settings, app.ID)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, device.ErrUnknownOutput):
		return &startupUnset{unknownLevel, err}
	case err != nil:
		return err
	case !found:
		return launch(ctx)
	}
	var out startupOutput
	if speaker != "" {
		if out, err = c.startupSpeaker(ctx, speaker); err != nil {
			return out.unset(ctx, level, err)
		}
	} else {
		if session == nil {
			if session, err = c.drv.Connect(ctx, device.PairIfNeeded); err != nil {
				return err
			}
			defer session.Close()
			if target, err = c.startupTVTarget(ctx, session); err != nil {
				return err
			}
		}
		out = startupOutput{who: "the TV", target: target, read: session.Volume, write: session.SetVolume}
	}
	locked := false
	var later func(context.Context) error
	err = out.target.WithVolumePolicy(ctx, func(ctx context.Context) (err error) {
		locked = true
		later, err = c.launchAt(ctx, level, out, launch)
		return err
	})
	if !locked && errors.Is(err, device.ErrVolumePolicy) { // it can't be told which output that is, or somebody else is at its volume
		return out.unset(ctx, level, err)
	}
	if later != nil {
		return later(ctx)
	}
	return err
}

// startupOutput is what an app's startup volume is for: the TV, or the speaker linked to it.
type startupOutput struct {
	who    string // in a message
	target device.AudioTarget
	read   func(context.Context) (device.Volume, error)
	write  func(context.Context, device.VolumeChange) error
}

// startupSpeaker is the linked speaker as an app's output. With an error, its target is as far as the settings tell.
func (c *command) startupSpeaker(ctx context.Context, name string) (startupOutput, error) {
	out := startupOutput{who: "speaker " + name, target: device.AudioTarget{Output: "speaker", Info: device.Info{Name: name}}}
	_, speakers := config.Speakers(c.settings)
	cfg, ok := speakerOf(speakers[name])
	if !ok {
		return out, errors.New(out.who + " isn't set up")
	}
	out.target.Info, out.target.Channel = device.Info{Kind: cfg.Kind, Name: cfg.Name, Host: cfg.Host}, cfg.Field("zone")
	cfg, err := follow.Speaker(ctx, cfg, true)
	if err != nil {
		return out, err
	}
	speaker, err := device.OpenSpeaker(cfg)
	if err != nil {
		return out, err
	}
	out.target.Info = speaker.Info()
	if locator, ok := speaker.(device.SpeakerAudioOutput); ok {
		target, there, err := locator.AudioOutput(ctx)
		if err != nil {
			return out, err
		}
		out.target, speaker = target, there
	}
	out.read, out.write = speaker.Volume, speaker.SetVolume
	return out, nil
}

// unset is the *startupUnset for an output that has no safe way to the level, or doesn't say its own. A level
// above the limit of right now is refused as ever.
func (out startupOutput) unset(ctx context.Context, level int, why error) error {
	if err := out.target.CheckVolumeRetry(ctx, device.VolumeChange{To: level}); err != nil {
		return err
	}
	return &startupUnset{level, why}
}

const unknownLevel = -1

// volume is the level that the output says it has, or why it's not known.
func (out startupOutput) volume(ctx context.Context) (int, error) {
	now, err := out.read(ctx)
	switch {
	case ctx.Err() != nil:
		return unknownLevel, ctx.Err()
	case errors.Is(err, device.ErrUnsupported):
		return unknownLevel, errors.New(out.who + " doesn't take a volume as a number")
	case err != nil:
		return unknownLevel, fmt.Errorf("%s doesn't say its volume: %w", out.who, err)
	case !now.Known || now.Level < 0:
		return unknownLevel, errors.New(out.who + " doesn't say its volume")
	}
	return now.Level, nil
}

// set takes the output from one level to another, and is the one that it says it has then. It's an error when that's
// not the one asked for.
func (out startupOutput) set(ctx context.Context, from, to int) (int, error) {
	refused := out.write(device.ExactVolume(ctx), device.VolumeChange{To: to})
	reached, err := out.volume(ctx)
	switch {
	case ctx.Err() != nil:
		return reached, ctx.Err()
	case err == nil && reached == to: // also when its answer got lost
		return to, nil
	case refused != nil:
		return reached, refused
	case err != nil:
		return reached, err
	case reached == from:
		return reached, device.Errorf(device.ErrCantDo, fmt.Sprintf("%s stays at %d", out.who, reached))
	}
	return reached, device.Errorf(device.ErrCantDo, fmt.Sprintf("%s went to %d instead", out.who, reached))
}

// startupHold is how long the volume stays locked while an app opens at its startup volume, so that two apps opened at the
// same moment take turns. One that takes longer, such as YouTube while it asks who's watching, leaves it to others then. They
// wait two seconds at most for the volume, so it's shorter than that.
var startupHold = time.Second

// launchAt sets the volume an app starts with, and opens the app once the output has confirmed it. When the
// app doesn't open, the volume before is put back, unless somebody has changed it meanwhile. After no answer
// the app may be open, and its volume stays. An output that doesn't say its volume is left alone, as that
// couldn't be put back. It runs with the volume locked. For an app that isn't open after startupHold there's more to do
// later, without the lock.
func (c *command) launchAt(ctx context.Context, level int, out startupOutput, launch func(context.Context) error) (later func(context.Context) error, err error) {
	before, err := out.volume(ctx)
	if err != nil {
		return nil, out.unset(ctx, level, err)
	}
	reached, err := out.set(ctx, before, level)
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case err != nil && c.putBack(ctx, out, before, reached):
		return nil, out.unset(ctx, level, err)
	case err != nil:
		return nil, fmt.Errorf("the app stays closed, as its startup volume (%d) couldn't be set: %w", level, err)
	}
	ends := func(ctx context.Context, err error) error {
		if err == nil || errors.Is(err, device.ErrNoAnswer) || ctx.Err() != nil {
			return err
		}
		if now, e := out.volume(ctx); e == nil && now == reached {
			c.putBack(ctx, out, before, reached)
		}
		return err
	}
	opened := make(chan error, 1)
	go func() { opened <- launch(ctx) }()
	select {
	case err := <-opened:
		return nil, ends(ctx, err)
	case <-time.After(startupHold):
	}
	return func(ctx context.Context) error {
		err := <-opened
		if err != nil { // without the lock somebody else is at the volume just now, and it stays as they have it
			_ = out.target.WithVolumePolicy(ctx, func(ctx context.Context) error { return ends(ctx, err) })
		}
		return err
	}, nil
}

// putBack says whether the output is at the volume it had before, once it's put back there from the one it was
// taken to. That's a change like any other, so a limit that has begun by now refuses to turn it up.
func (c *command) putBack(ctx context.Context, out startupOutput, before, reached int) bool {
	if reached == before || reached == unknownLevel {
		return reached == before
	}
	now, err := out.set(ctx, reached, before)
	if err == nil {
		return true
	}
	if now == unknownLevel {
		now = reached
	}
	fmt.Fprintf(c.stderr, "%s: the volume is still %d; it was %d before\n", naming.Command(), now, before)
	return false
}

func (c *command) startupTVTarget(ctx context.Context, session device.Session) (device.AudioTarget, error) {
	target := device.AudioTarget{Output: "tv", Info: c.drv.Info()}
	if locator, ok := session.(interface{ AudioDestination() device.AudioTarget }); ok {
		return locator.AudioDestination(), nil
	}
	if locator, ok := c.drv.(device.Locator); ok {
		host, err := locator.Host(ctx)
		if err != nil {
			return target, err
		}
		target.Host = host
	}
	return target, nil
}

// A delegated soco-cli command can address a whole group, and a long-running
// command can cross a quiet-hour boundary. Keep delegation only for a proven
// read-only shape while any Sonos policy is configured.
func (b *beam) sonosDelegationAllowed(args []string) bool {
	if b.settings == nil {
		return true
	}
	_, speakers := config.Speakers(b.settings)
	restricted := false
	for name, speaker := range speakers {
		kind := speaker.Value("kind")
		if or(kind, config.DefaultSpeakerKind) == "sonos" && b.settings.VolumeLimits().HasQuietHours("speaker", name) {
			restricted = true
			break
		}
	}
	if !restricted {
		return true
	}
	// soco-cli 0.4.82's action_processor.py lists these as getters.
	// Reject command chaining and options that can change a read into a write.
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "list_queue", "lq", "queue", "q":
		if len(args) == 1 {
			return true
		}
		if len(args) == 2 {
			_, ok := signedNumber(args[1])
			return ok
		}
	case "list_playlists", "playlists", "lp", "list_favourites", "list_favorites", "list_favs", "lf",
		"vol", "v", "group_volume", "group_vol", "gv", "group_mute", "queue_length", "ql":
		return len(args) == 1
	}
	return false
}
