//go:build linux || darwin

package real

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
)

// silence makes a sound file without a sound in it.
func (r *runner) silence(ctx context.Context, name string, seconds int) (string, error) {
	path := filepath.Join(r.root, "Videos", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	deadline, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	p, err := r.procs.start(deadline, []string{filepath.Join(r.root, "tools", "ffmpeg"), "-v", "error", "-y", "-f", "lavfi",
		"-i", "anullsrc=r=44100:cl=stereo", "-t", strconv.Itoa(seconds), path}, environment(r.env), childIO{})
	if err != nil {
		return "", err
	}
	result, err := p.wait(deadline)
	if err != nil {
		return "", err
	}
	if result.Code != 0 {
		return "", errors.New("ffmpeg could not make the silent " + name)
	}
	return path, nil
}

// castSoundOnly casts a queue of three silent sound files, without a picture: an AIFF, which is converted for
// every TV, an MP3, and a FLAC, which goes as it is to a TV that lists it. The clock counts up in each, the
// queue goes on by itself after the first, next goes to the last, and stop brings back what was on.
func castSoundOnly(ctx context.Context, r *runner, diagnostic io.Writer) (err error) {
	queue := []string{"cast", "--audio"}
	for _, sound := range soundQueue {
		path, err := r.silence(ctx, sound.name, sound.seconds)
		if err != nil {
			return err
		}
		queue = append(queue, path)
	}
	before, err := r.status(ctx)
	if err != nil {
		return err
	}
	player, err := r.findPlayer(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, r.castCleanup(ctx)) }()
	from := time.Now()
	if _, err = r.okWithin(ctx, 120*time.Second, queue...); err != nil {
		return err
	}
	for i, what := range []string{"the AIFF, converted", "the MP3, by itself after that", "the FLAC, after cast next"} {
		if i == 2 {
			from = time.Now()
			if _, err = r.okWithin(ctx, 60*time.Second, "cast", "next"); err != nil {
				return err
			}
		}
		if _, err = waitVideo(ctx, r, i); err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		fmt.Fprintf(diagnostic, "e2e: %s played after %.1f s\n", what, time.Since(from).Seconds())
		if err = r.countsUp(ctx, player, i); err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
	}
	if err = stopCast(ctx, r); err != nil {
		return err
	}
	if err = r.waitApp(ctx, 30*time.Second, before.App); err != nil {
		return fmt.Errorf("cast stop didn't bring back what was on before: %w", err)
	}
	return nil
}

// countsUp waits until the TV's own clock has gone on for 3 s, and cast status's too.
func (r *runner) countsUp(ctx context.Context, player *dlna.Player, index int) error {
	const goesOn = 3
	tvFrom, rimokonFrom, tvAt, rimokonAt := -1, -1, -1, -1
	err := waitFor(ctx, 25*time.Second, "both clocks to count up", func(ctx context.Context) (bool, error) {
		if state, second := tvClock(ctx, player); state == "PLAYING" && second >= 0 {
			if tvAt = second; tvFrom < 0 || second < tvFrom {
				tvFrom = second
			}
		}
		s, err := r.castStatus(ctx)
		if err != nil {
			return false, err
		}
		if s.State == "playing" && s.Index == index {
			if rimokonAt = s.Position; rimokonFrom < 0 || rimokonAt < rimokonFrom {
				rimokonFrom = rimokonAt
			}
		}
		if tvFrom >= 0 && tvAt >= tvFrom+goesOn && rimokonFrom >= 0 && rimokonAt >= rimokonFrom+goesOn {
			return true, nil
		}
		r.pause(ctx, timingGap)
		return false, nil
	})
	if err != nil && ctx.Err() == nil {
		return fmt.Errorf("%w: the TV's own went from %d to %d s, and cast status's from %d to %d s", err, tvFrom, tvAt, rimokonFrom, rimokonAt)
	}
	return err
}

// resumeHolds is how long the film stays paused; the tests shorten it.
var resumeHolds = 10 * time.Second

const (
	saysPlayingWithin = 2 * time.Second // of cast resume's end
	placeWithin       = 2               // seconds, of the TV's own clock
)

// statusAfterResume pauses a silent film, resumes it, and asks cast status at once: it has to say that
// it plays, and where, as the TV's own clock does (#782).
func statusAfterResume(ctx context.Context, r *runner, diagnostic io.Writer) (err error) {
	film, err := r.clip(ctx, filmClipName, filmSeconds)
	if err != nil {
		return err
	}
	player, err := r.findPlayer(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, r.castCleanup(ctx)) }()
	if _, err = r.okWithin(ctx, 120*time.Second, "cast", film); err != nil {
		return err
	}
	if _, err = waitPlaying(ctx, r, timingStarts); err != nil {
		return err
	}
	if err = r.playsOn(ctx, player, 30*time.Second, 4); err != nil {
		return err
	}
	if err = r.Run(ctx, "cast", "pause"); err != nil {
		return err
	}
	if err = waitFor(ctx, 10*time.Second, "the TV to say it's paused", func(ctx context.Context) (bool, error) {
		return player.State(ctx) == "PAUSED_PLAYBACK", nil
	}); err != nil {
		return err
	}
	if err = r.pause(ctx, resumeHolds); err != nil {
		return err
	}
	if err = r.Run(ctx, "cast", "resume"); err != nil {
		return err
	}
	return r.saysPlaying(ctx, diagnostic, player, time.Now())
}

// saysPlaying asks cast status and the TV, for 6 s from resumed on.
func (r *runner) saysPlaying(ctx context.Context, diagnostic io.Writer, player *dlna.Player, resumed time.Time) error {
	var plays float64 = -1
	compared, first, last := 0, -1, -1
	for time.Since(resumed) < 6*time.Second {
		s, err := r.castStatus(ctx)
		if err != nil {
			return err
		}
		asked := time.Since(resumed)
		state, second := tvClock(ctx, player)
		switch {
		case s.State == "playing" && plays < 0:
			plays = asked.Seconds()
		case s.State != "playing" && asked > saysPlayingWithin:
			return fmt.Errorf("%.1f s after cast resume, cast status said %q at %d s, and the TV %.20q at %d s", asked.Seconds(), s.State, s.Position, state, second)
		}
		if state == "PLAYING" && second >= 0 && s.State == "playing" && asked > saysPlayingWithin {
			if compared++; first < 0 {
				first = second
			}
			last = second
			if off := s.Position - second; off < -placeWithin || off > placeWithin {
				return fmt.Errorf("%.1f s after cast resume, cast status said %d s, and the TV's own clock %d s", asked.Seconds(), s.Position, second)
			}
		}
		if err = r.pause(ctx, timingGap); err != nil {
			return err
		}
	}
	if compared == 0 {
		state, second := tvClock(ctx, player)
		return fmt.Errorf("the TV didn't say it plays within 6 s after cast resume (%.20q at %d s)", state, second)
	}
	if last <= first {
		return fmt.Errorf("the TV's own clock didn't go on after cast resume (from %d to %d s)", first, last)
	}
	fmt.Fprintf(diagnostic, "e2e: cast status said playing %.1f s after cast resume, and was within %d s of the TV's own clock %d times\n", plays, placeWithin, compared)
	return nil
}

// activityPlanAndStart saves a scene that mutes the TV and opens its Web Browser, asks for its plan,
// starts it and stops it. The TV's power and volume aren't in it.
func activityPlanAndStart(ctx context.Context, r *runner, _ io.Writer) (err error) {
	before, err := r.status(ctx)
	if err != nil {
		return err
	}
	if before.App == browserApp {
		return skipped{"the Web Browser, which this activity opens, is on already"}
	}
	restore, err := r.knownMAC()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, restore()) }()
	scene := filepath.Join(r.root, "config", naming.New, "scenes", roomScene)
	if err = os.MkdirAll(filepath.Dir(scene), 0o700); err != nil {
		return err
	}
	if err = os.WriteFile(scene, []byte("tv mute\ntv app "+browserApp+"\n"), 0o600); err != nil {
		return err
	}
	plan, err := r.ok(ctx, "activity", roomScene, "--plan")
	if err != nil {
		return err
	}
	if !strings.Contains(plan.Out, "tv.mute true") || !strings.Contains(plan.Out, "app "+browserApp) {
		return errors.New("the plan doesn't have both steps: " + r.diagnostic(plan))
	}
	if now, err := r.status(ctx); err != nil || now.App != before.App || *now.Muted != *before.Muted {
		return errors.Join(err, errors.New("activity --plan changed the TV"))
	}
	if err = r.Run(ctx, "activity", roomScene); err != nil {
		return err
	}
	if err = r.waitTV(ctx, 20*time.Second, "the Web Browser, and no sound", func(tv statusSnapshot) bool { return tv.App == browserApp && *tv.Muted }); err != nil {
		return err
	}
	said, err := r.ok(ctx, "activity", "status")
	if err != nil {
		return err
	}
	if !strings.Contains(said.Out, roomScene+" on "+r.selection.TV.Name) {
		return errors.New("activity status doesn't name the activity: " + r.diagnostic(said))
	}
	if err = r.Run(ctx, "activity", "stop"); err != nil {
		return err
	}
	if err = r.waitTV(ctx, 20*time.Second, "what was on before, with its sound", func(tv statusSnapshot) bool { return tv.App == before.App && *tv.Muted == *before.Muted }); err != nil {
		return fmt.Errorf("activity stop: %w", err)
	}
	return nil
}

// knownMAC gives the scratch profile the TV's saved MAC back, until restore. Without it Rimokon would save
// the MAC as it connects, which an activity takes for a change of the TV. The TV is on, on and off stay
// refused (allowedArgs), and no other journey's command has it.
func (r *runner) knownMAC() (restore func() error, err error) {
	nothing := func() error { return nil }
	if !r.withholdMAC {
		return nothing, nil
	}
	if r.savedMAC == "" {
		return nothing, skipped{"the saved profile has no MAC: Rimokon saves it as it connects, and an activity takes that for a change of the TV"}
	}
	r.selection.TV.MAC, r.withholdMAC = r.savedMAC, false
	restore = func() error {
		r.selection.TV.MAC, r.withholdMAC = "", true
		return r.setSpeakerLink("")
	}
	if err = r.setSpeakerLink(""); err != nil {
		return nothing, errors.Join(err, restore())
	}
	return restore, nil
}
