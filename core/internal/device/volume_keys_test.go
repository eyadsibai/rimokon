package device

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
)

// keyed is an output with only volume keys: each press goes the next of steps further (the last one
// again after that), and says so unless it's press number silent.
type keyed struct {
	level   int
	unknown bool
	steps   []int
	silent  int
	pressed func(n int)
	levels  []int // after each press
}

func (k *keyed) Volume(context.Context) (Volume, error) {
	return Volume{Level: k.level, Known: !k.unknown}, nil
}

func (k *keyed) VolumeKey(ctx context.Context, _ int, up bool) (Volume, error) {
	if ctx.Err() != nil {
		return Volume{}, ctx.Err()
	}
	n := len(k.levels)
	step := k.steps[min(n, len(k.steps)-1)]
	if !up {
		step = -step
	}
	k.level = max(0, k.level+step)
	k.levels = append(k.levels, k.level)
	if k.pressed != nil {
		k.pressed(n + 1)
	}
	if ctx.Err() != nil { // the key went, and its level isn't waited for
		return Volume{}, ctx.Err()
	}
	return Volume{Level: k.level, Known: n+1 != k.silent}, nil
}

const keyCaps = `
[tv.den]
kind = "androidtv"
host = "127.0.0.2"
[volume_limits]
timezone = "UTC"
[volume_limits.tv.den]
quiet_hours = [{from="00:00", to="12:00", max=MAX}, {from="12:00", to="00:00", max=MAX}]
`

// Check every intermediate level and both halves of the measurement (#789).
func TestVolumeKeysWithinALimit(t *testing.T) {
	limit := func(t *testing.T, max string) { volumePolicyHome(t, strings.ReplaceAll(keyCaps, "MAX", max)) }
	up, to := VolumeChange{Step: 1}, func(n int) VolumeChange { return VolumeChange{To: n} }
	for _, tc := range []struct {
		name   string
		change VolumeChange
		tv     keyed
		levels []int
		err    string // "" for none
	}{
		{"up", up, keyed{level: 5, steps: []int{1}}, []int{4, 5, 6}, ""},
		{"three up", VolumeChange{Step: 3}, keyed{level: 5, steps: []int{2}}, []int{3, 5, 7, 9, 11}, ""},
		{"one full step fits", up, keyed{level: 40, steps: []int{10}}, []int{30, 40, 50}, ""},
		{"too near", up, keyed{level: 41, steps: []int{10}}, []int{31, 41}, "volume limit is 50 right now, and the volume is 41"},
		{"at the limit", up, keyed{level: 50, steps: []int{1}}, nil, "volume limit is 50 right now"},
		{"above the limit", up, keyed{level: 55, steps: []int{1}}, nil, "volume limit is 50 right now"},
		{"no level", up, keyed{unknown: true, steps: []int{1}}, nil, "without a known level"},
		{"from zero", up, keyed{steps: []int{1}}, nil, "set a level once by hand"},
		{"zero after an exact step", up, keyed{level: 5, steps: []int{5}}, []int{0}, "set a level once by hand"},
		{"zero hides the step", up, keyed{level: 5, steps: []int{11}}, []int{0}, "remove the limit for this device"},
		{"to a level", to(10), keyed{level: 5, steps: []int{1}}, []int{4, 5, 6, 7, 8, 9, 10}, ""},
		{"a level missed by steps of 2", to(10), keyed{level: 5, steps: []int{2}}, []int{3, 5, 7, 9}, ""},
		{"a step misses the target", to(41), keyed{level: 40, steps: []int{4}}, []int{36, 40}, ""},
		{"to the limit, steps of 1", to(50), keyed{level: 40, steps: []int{1}}, []int{39, 40, 41, 42, 43, 44, 45, 46, 47, 48, 49}, ""},
		{"to the limit, steps of 2", to(50), keyed{level: 40, steps: []int{2}}, []int{38, 40, 42, 44, 46, 48}, ""},
		{"to the limit, steps of 7", to(50), keyed{level: 12, steps: []int{7}}, []int{5, 12, 19, 26, 33, 40}, ""},
		{"past the limit", to(51), keyed{level: 5, steps: []int{1}}, nil, "volume limit is 50 right now"},
		{"no down answer", up, keyed{level: 5, steps: []int{2}, silent: 1}, []int{3}, "no lower level"},
		{"no change down", up, keyed{level: 5, steps: []int{0}}, []int{5}, "no lower level"},
		{"no return answer", up, keyed{level: 5, steps: []int{1}, silent: 2}, []int{4, 5}, "couldn't confirm the return"},
		{"no change on the return", up, keyed{level: 5, steps: []int{2, 0}}, []int{3, 3}, "couldn't confirm the return"},
		{"return too loud, go down only", up, keyed{level: 40, steps: []int{2, 3, 2}}, []int{38, 41, 39}, "equal, constant steps"},
		{"return exceeds the start and the correction isn't confirmed", up, keyed{level: 40, steps: []int{2, 3, 2}, silent: 3}, []int{38, 41, 39}, "check the volume by hand"},
		{"partial return", up, keyed{level: 5, steps: []int{2, 1}}, []int{3, 4}, "equal, constant steps"},
		{"a changed first up", up, keyed{level: 30, steps: []int{1, 1, 2}}, []int{29, 30, 32}, "equal, constant steps"},
		{"a smaller step", to(50), keyed{level: 30, steps: []int{2, 2, 2, 1}}, []int{28, 30, 32, 33}, "equal, constant steps"},
		{"a larger step", to(50), keyed{level: 30, steps: []int{1, 1, 1, 3}}, []int{29, 30, 31, 34}, "equal, constant steps"},
		{"no report after the first up", to(50), keyed{level: 5, steps: []int{1}, silent: 3}, []int{4, 5, 6}, "no louder level was reported in time"},
		{"no report after three ups", to(50), keyed{level: 5, steps: []int{1}, silent: 5}, []int{4, 5, 6, 7, 8}, "no louder level was reported in time"},
		{"as loud as it goes", to(20), keyed{level: 5, steps: []int{2, 2, 2, 0}}, []int{3, 5, 7, 7}, ""},
		{"it got quieter", to(20), keyed{level: 5, steps: []int{2, 2, 2, -4}}, []int{3, 5, 7, 3}, "equal, constant steps"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			limit(t, "50")
			reached, err := raiseWith(t, t.Context(), tc.change, &tc.tv)
			wantKeyed(t, &tc.tv, tc.levels, err, tc.err)
			if err != nil && !strings.Contains(err.Error(), "volume limit is 50 right now") {
				t.Errorf("%v: a refusal says the limit it's for", err)
			}
			if err == nil && reached != tc.tv.level {
				t.Errorf("it says %d, and the TV is at %d", reached, tc.tv.level)
			}
		})
	}
	t.Run("the limit changes before the return", func(t *testing.T) {
		limit(t, "50")
		tv := keyed{level: 40, steps: []int{12}, pressed: func(n int) {
			if n == 1 {
				limit(t, "35")
			}
		}}
		_, err := raiseWith(t, t.Context(), up, &tv)
		wantKeyed(t, &tv, []int{28}, err, "volume limit is 35 right now")
	})
	t.Run("the limit goes down meanwhile", func(t *testing.T) {
		limit(t, "50")
		tv := keyed{level: 5, steps: []int{1}, pressed: func(n int) {
			if n == 5 {
				limit(t, "12")
			}
		}}
		_, err := raiseWith(t, t.Context(), to(40), &tv)
		wantKeyed(t, &tv, []int{4, 5, 6, 7, 8}, err, "volume limit is 12 right now")
	})
	t.Run("the limit ends meanwhile", func(t *testing.T) {
		limit(t, "50")
		tv := keyed{level: 38, steps: []int{4}, silent: 4, pressed: func(n int) {
			if n == 1 {
				volumePolicyHome(t, "[tv.den]\nkind = 'androidtv'\nhost = '127.0.0.2'\n[volume_limits]\ntimezone = 'UTC'\n")
			}
		}}
		_, err := raiseWith(t, t.Context(), to(50), &tv)
		wantKeyed(t, &tv, []int{34, 38, 42, 46}, err, "no louder level was reported in time")
		if err != nil && strings.Contains(err.Error(), "limit") {
			t.Errorf("%v: there's no limit any more", err)
		}
	})
	t.Run("louder than it looked", func(t *testing.T) {
		limit(t, "50")
		tv := keyed{level: 20, steps: []int{1}}
		reached, err := raiseFrom(t, t.Context(), 5, to(10), &tv)
		wantKeyed(t, &tv, nil, err, "")
		if reached != 20 {
			t.Errorf("it says %d, want the TV's 20", reached)
		}
	})
	// Closing a remote doesn't leave the volume at what it was turned down to for the measuring.
	for after, levels := range map[int][]int{1: {4, 5}, 2: {4, 5}, 3: {4, 5, 6}} {
		t.Run(fmt.Sprintf("stopped after %d", after), func(t *testing.T) {
			limit(t, "50")
			ctx, stop := context.WithCancel(t.Context())
			tv := keyed{level: 5, steps: []int{1}, pressed: func(n int) {
				if n == after {
					stop()
				}
			}}
			if _, err := raiseWith(t, ctx, to(40), &tv); !errors.Is(err, context.Canceled) || !slices.Equal(tv.levels, levels) {
				t.Errorf("%v after %v, want it stopped after %v", err, tv.levels, levels)
			}
		})
	}
	t.Run("stopped before the way back was too loud", func(t *testing.T) {
		limit(t, "50")
		ctx, stop := context.WithCancel(t.Context())
		tv := keyed{level: 40, steps: []int{2, 3, 2}, pressed: func(int) { stop() }}
		if _, err := raiseWith(t, ctx, to(50), &tv); !errors.Is(err, context.Canceled) || !slices.Equal(tv.levels, []int{38, 41, 39}) {
			t.Errorf("%v after %v, want it turned down again first", err, tv.levels)
		}
	})
	t.Run("stopped before it began", func(t *testing.T) {
		limit(t, "50")
		ctx, stop := context.WithCancel(t.Context())
		tv := keyed{level: 5, steps: []int{1}}
		_, err := raiseKeys(t, ctx, 5, to(40), &tv, looks{&tv, stop})
		if !errors.Is(err, context.Canceled) || tv.levels != nil {
			t.Errorf("%v after %v, want no key", err, tv.levels)
		}
	})
	t.Run("the TV never says it's back", func(t *testing.T) {
		limit(t, "50")
		ctx, stop := context.WithCancel(t.Context())
		was := finishWithin
		finishWithin = 50 * time.Millisecond
		defer func() { finishWithin = was }()
		tv := keyed{level: 5, steps: []int{1}, pressed: func(int) { stop() }}
		began := time.Now()
		_, err := raiseKeys(t, ctx, 5, to(40), &tv, hangs{&tv})
		if took := time.Since(began); !errors.Is(err, context.Canceled) || took > 5*time.Second {
			t.Errorf("%v after %v, want it to end by itself", err, took)
		}
	})
	t.Run("an exact volume", func(t *testing.T) {
		limit(t, "50")
		tv := keyed{level: 5, steps: []int{1}}
		_, err := raiseWith(t, ExactVolume(t.Context()), to(20), &tv)
		wantKeyed(t, &tv, nil, err, "a volume limit is on, and the volume keys may not stop exactly there")
	})
}

// looks is a TV that has the remote closed as it's asked for its level.
type looks struct {
	*keyed
	stop func()
}

func (k looks) Volume(ctx context.Context) (Volume, error) {
	k.stop()
	return k.keyed.Volume(ctx)
}

// hangs is a TV that takes the keys and never says its level again.
type hangs struct{ *keyed }

func (k hangs) VolumeKey(ctx context.Context, from int, up bool) (Volume, error) {
	_, _ = k.keyed.VolumeKey(ctx, from, up)
	<-ctx.Done()
	return Volume{}, ctx.Err()
}

// asks is a TV whose keys ask whether they're too late, as every driver's do.
type asks struct{ *keyed }

func (k asks) VolumeKey(ctx context.Context, from int, up bool) (Volume, error) {
	if err := keypress.Go(ctx); err != nil {
		return Volume{}, err
	}
	return k.keyed.VolumeKey(ctx, from, up)
}

// Measuring takes its time, more than a press has on a slow HDMI-CEC bus: the press isn't late because of it. One that
// is late all the same leaves the volume where it was, not a step lower (#760).
func TestAPressThatMeasures(t *testing.T) {
	volumePolicyHome(t, strings.ReplaceAll(keyCaps, "MAX", "50"))
	t.Setenv("RIMOKON_TEST_KEY_WAIT", "1") // a press has a second, and another once its measuring is under way
	took := func(n int, d time.Duration) func(int) {
		return func(pressed int) {
			if pressed == n {
				time.Sleep(d)
			}
		}
	}
	for _, tc := range []struct {
		name    string
		pressed func(int)
		levels  []int
		err     error
	}{
		{"the step down takes long", took(1, 1100*time.Millisecond), []int{4, 5, 6}, nil},
		{"the way back takes too long", took(2, 1100*time.Millisecond), []int{4, 5}, keypress.ErrLate},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tv := keyed{level: 5, steps: []int{1}, pressed: tc.pressed}
			presses := keypress.New(func(string) {})
			defer presses.End()
			p := presses.At("key", time.Now())
			defer p.Done()
			_, err := raiseKeys(t, p.In(t.Context()), tv.level, VolumeChange{Step: 1}, &tv, asks{&tv})
			if !errors.Is(err, tc.err) || !slices.Equal(tv.levels, tc.levels) {
				t.Errorf("%v, and it was pressed to %v; want %v, and %v", err, tv.levels, tc.err, tc.levels)
			}
		})
	}
}

func raiseWith(t *testing.T, ctx context.Context, change VolumeChange, tv *keyed) (int, error) {
	return raiseFrom(t, ctx, tv.level, change, tv)
}

// raiseFrom is raiseWith where the level looked like seen before the TV was asked again.
func raiseFrom(t *testing.T, ctx context.Context, seen int, change VolumeChange, tv *keyed) (int, error) {
	return raiseKeys(t, ctx, seen, change, tv, tv)
}

func raiseKeys(t *testing.T, ctx context.Context, seen int, change VolumeChange, tv *keyed, keys VolumeKeys) (int, error) {
	target := AudioTarget{Output: "tv", Info: Info{Kind: "androidtv", Name: "den", Host: "127.0.0.2"}}
	return target.ChangeVolumeByKeys(ctx, change, func(context.Context) (Volume, error) {
		return Volume{Level: seen, Known: !tv.unknown}, nil
	}, func(ctx context.Context, use func(context.Context, VolumeKeys) error) error {
		return use(ctx, keys)
	}, func(VolumeChange, int, bool) error {
		t.Error("sent without looking at the level")
		return nil
	})
}

func wantKeyed(t *testing.T, tv *keyed, levels []int, err error, want string) {
	t.Helper()
	if !slices.Equal(tv.levels, levels) {
		t.Errorf("pressed to %v, want %v", tv.levels, levels)
	}
	if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want) || !errors.Is(err, ErrVolumePolicy)) {
		t.Errorf("error %v, want %q", err, want)
	}
}

func TestNeverRaiseAnUnmeasuredStep(t *testing.T) {
	volumePolicyHome(t, strings.ReplaceAll(keyCaps, "MAX", "50"))
	for _, step := range []int{12, 25} {
		for _, change := range []VolumeChange{{Step: 1}, {To: 50}} {
			tv := keyed{level: 40, steps: []int{step}}
			_, err := raiseWith(t, t.Context(), change, &tv)
			if !errors.Is(err, ErrVolumePolicy) || tv.level != 40 || !slices.Equal(tv.levels, []int{40 - step, 40}) {
				t.Errorf("step %d, request %+v: levels %v, want down and back to 40, then refuse, got %v", step, change, tv.levels, err)
			}
		}
	}
}

// rounded is an output whose own steps don't fit the scale that it says its level on: presses of one size come out one apart.
type rounded struct{ *keyed }

func (rounded) RoundsVolume() {}

// HDMI-CEC says a level as 0 to 100, so the equal steps of an audio system with 60 of them read 2, 1, 2 (#738). That's no
// reason to stop, and the limit still holds for the largest that the next one can be.
func TestStepsThatAreRounded(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change VolumeChange
		tv     keyed
		levels []int
		err    string
	}{
		{"2, 1, 2", VolumeChange{To: 30}, keyed{level: 20, steps: []int{2, 2, 2, 1, 2, 2}}, []int{18, 20, 22, 23, 25, 27, 29}, ""},
		{"up to the limit", VolumeChange{To: 50}, keyed{level: 42, steps: []int{1, 1, 2, 1, 2}}, []int{41, 42, 44, 45, 47, 49}, ""},
		{"the next may be one more than the measured", VolumeChange{Step: 1}, keyed{level: 49, steps: []int{1}}, []int{48, 49}, "one press can turn it up by 2"},
		{"two more isn't rounding", VolumeChange{To: 50}, keyed{level: 20, steps: []int{2, 2, 4}}, []int{18, 20, 24}, "equal, constant steps"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			volumePolicyHome(t, strings.ReplaceAll(keyCaps, "MAX", "50"))
			tv := tc.tv
			_, err := raiseKeys(t, t.Context(), tv.level, tc.change, &tv, rounded{&tv})
			wantKeyed(t, &tv, tc.levels, err, tc.err)
		})
	}
}
