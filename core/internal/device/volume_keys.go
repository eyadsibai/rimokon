package device

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
)

// VolumeKeys is an output that has only volume keys, for turning it up within a limit.
type VolumeKeys interface {
	// Volume is the level now, as the output says it itself.
	Volume(ctx context.Context) (Volume, error)
	// VolumeKey presses one key and waits for the new level to settle.
	// No report is unknown. An unchanged known level can mean the TV's maximum.
	VolumeKey(ctx context.Context, from int, up bool) (Volume, error)
}

// RoundedVolume is a VolumeKeys whose levels are rounded, as HDMI-CEC's are: an audio system's own steps come out on a scale
// of 0 to 100, so steps of one size are reported up to one apart.
type RoundedVolume interface{ RoundsVolume() }

// volumeKeys gives use the output's keys, for as long as it runs.
type volumeKeys func(ctx context.Context, use func(context.Context, VolumeKeys) error) error

type exactVolumeKey struct{}

// ExactVolume is ctx for a change that must reach its level or not start (an app's startup
// volume): an output with only volume keys isn't turned up while a limit is in force.
func ExactVolume(ctx context.Context) context.Context {
	return context.WithValue(ctx, exactVolumeKey{}, true)
}

// MustBeExact says whether a change is one of those. A driver that knows that its output has no such level refuses it
// before it sends anything.
func MustBeExact(ctx context.Context) bool { return ctx.Value(exactVolumeKey{}) != nil }

// ChangeVolumeByKeys is ChangeVolume for an output with only volume keys. While a limit is in
// force, it goes up one press at a time with keys, and never through send: reached is then the
// level it got to, and 0 when send was called.
func (target AudioTarget) ChangeVolumeByKeys(ctx context.Context, change VolumeChange, read volumeReader, keys volumeKeys, send func(VolumeChange, int, bool) error) (reached int, err error) {
	raise := func(ctx context.Context) error {
		return keys(ctx, func(ctx context.Context, k VolumeKeys) (err error) {
			reached, err = target.raise(ctx, change, k)
			return err
		})
	}
	if MustBeExact(ctx) {
		raise = func(context.Context) error {
			return volumePolicyError("a volume limit is on, and the volume keys may not stop exactly there")
		}
	}
	err = target.changeVolume(ctx, change, 0, read, raise, send, true)
	return reached, err
}

const fixedSteps = "the volume limit works only with equal, constant steps"

// finishWithin is how long a measurement may still take once its remote is closed: two presses, with the time that an
// audio system over HDMI-CEC has to say its level after each.
var finishWithin = 5 * time.Second

// measure is how far one press goes. Once it has begun, closing the remote doesn't stop it halfway, which would leave
// the volume a step lower than it was.
func (target AudioTarget) measure(ctx context.Context, keys VolumeKeys, start, limit int) (int, error) {
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	whole, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	defer context.AfterFunc(ctx, func() { time.AfterFunc(finishWithin, stop) })()
	step, err := target.downAndBack(whole, keys, start, limit)
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	return step, err
}

// Learn with DOWN. A report of zero may be a clipped step, so even the
// return would be a guess. Never remember a step across connections.
func (target AudioTarget) downAndBack(ctx context.Context, keys VolumeKeys, start, limit int) (int, error) {
	const floor = "at zero the size of a volume step is unknown; set a level once by hand or remove the limit for this device"
	if start == 0 {
		return 0, underLimit(limit, floor+"; "+fixedSteps)
	}
	lower, err := keys.VolumeKey(ctx, start, false)
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if err != nil {
		return 0, err
	}
	if !lower.Known || lower.Level < 0 || lower.Level >= start {
		return 0, underLimit(limit, "volume down was pressed, but no lower level was reported in time, so no up key was sent; "+fixedSteps)
	}
	if lower.Level == 0 {
		return 0, underLimit(limit, floor+"; "+fixedSteps)
	}

	// The return is one measured step to the old level. It needs its
	// own cap check and confirmation, and never counts as a requested up.
	keypress.Underway(ctx) // the step down may have taken long
	cap, active, err := target.currentCap(ctx)
	if err != nil {
		return 0, err
	}
	if active {
		limit = cap
	}
	if active && start > cap {
		return 0, underLimit(cap, fmt.Sprintf("leaving the volume at %d instead of returning to %d", lower.Level, start))
	}
	back, err := keys.VolumeKey(ctx, lower.Level, true)
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if err != nil || !back.Known || back.Level == lower.Level {
		return 0, Wrap(ErrCantDo, withLimit(limit, fmt.Sprintf("couldn't confirm the return to %d after turning down to %d; no more keys sent; %s", start, lower.Level, fixedSteps)), errors.Join(ErrVolumePolicy, err))
	}
	step := start - lower.Level
	if back.Level > start {
		// The two directions differ. Undo only this confirmed overshoot;
		// never use an extra UP to correct the result in either direction.
		quieter, err := keys.VolumeKey(ctx, back.Level, false)
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		if err != nil || !quieter.Known || quieter.Level > start {
			return 0, underLimit(limit, fmt.Sprintf("the return went above %d and a down key could not be confirmed; check the volume by hand; %s", start, fixedSteps))
		}
		return 0, underLimit(limit, fmt.Sprintf("the return went above %d; turned back down to %d and stopped because %s", start, quieter.Level, fixedSteps))
	}
	if back.Level != start {
		return 0, underLimit(limit, stepChanged(lower.Level, back.Level, step))
	}
	return step, nil
}

func stepChanged(from, to, step int) string {
	return fmt.Sprintf("one volume press went from %d to %d instead of up by %d; stopped because %s", from, to, step, fixedSteps)
}

// underLimit is a refusal that says the limit that it's for.
func underLimit(limit int, why string) error { return volumePolicyError(withLimit(limit, why)) }

func withLimit(limit int, why string) string {
	return fmt.Sprintf("volume limit is %d right now; %s", limit, why)
}

// raise checks the receiver again inside the settings lock. Only an output
// with the same step in both directions can be bounded by measuring down.
func (target AudioTarget) raise(ctx context.Context, change VolumeChange, keys VolumeKeys) (int, error) {
	cap, _, err := target.currentCap(ctx)
	if err != nil {
		return 0, err
	}
	level, err := knownLevel(ctx, keys.Volume, cap)
	if err != nil {
		return 0, err
	}
	to := min(change.To, 100)
	if change.Step == 0 && level >= to {
		return level, nil
	}
	if level >= cap || change.Step == 0 && to > cap {
		return level, capRefusal(cap)
	}
	step, err := target.measure(ctx, keys, level, cap)
	if err != nil {
		return level, err
	}
	slack := 0
	if _, rounded := keys.(RoundedVolume); rounded {
		slack = 1
	}
	for pressed := 0; ; pressed++ {
		if change.Step > 0 && pressed == change.Step || change.Step == 0 && level >= to {
			return level, nil
		}
		cap, active, err := target.currentCap(ctx)
		if err != nil {
			return level, err
		}
		if active {
			if level > cap || change.Step == 0 && to > cap {
				return level, capRefusal(cap)
			}
			// The first requested press must fit, the largest that it can be. Keep the existing second
			// step in reserve once we have started turning the TV up.
			if pressed == 0 && level+step+slack > cap {
				return level, volumePolicyError(fmt.Sprintf("volume limit is %d right now, and the volume is %d; one press can turn it up by %d, which won't fit; %s", cap, level, step+slack, fixedSteps))
			}
			if pressed > 0 && level+2*step+slack > cap {
				return level, nil
			}
		}
		if change.Step == 0 && level+step > to {
			return level, nil
		}
		vol, err := keys.VolumeKey(ctx, level, true)
		if ctx.Err() != nil {
			return level, ctx.Err()
		}
		if err != nil {
			return level, err
		}
		if !vol.Known {
			const why = "volume up was pressed, but no louder level was reported in time, so it isn't pressed again"
			if active {
				return level, underLimit(cap, why+"; "+fixedSteps)
			}
			return level, volumePolicyError(why)
		}
		if vol.Level == level {
			return level, nil
		}
		if moved := vol.Level - level; moved < step-slack || moved > step+slack {
			why := stepChanged(level, vol.Level, step)
			if active {
				return vol.Level, underLimit(cap, why)
			}
			return vol.Level, volumePolicyError(why)
		}
		level = vol.Level
	}
}
