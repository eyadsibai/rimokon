//go:build linux || darwin

package real

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
)

// refusedJump is what rimokon cast says, with exit 1, when the TV refuses a jump (#782); keptJump what it says
// when it makes that once the video goes on, as the TV is paused.
const (
	refusedJump = "didn't take the jump"
	keptJump    = "takes no jump while it's paused"
)

// pausedJump is a jump made while the TV is paused: who paused it, how long before, and where to.
type pausedJump struct {
	by    string
	pause func(context.Context, *timing) error
	after time.Duration
	to    int
}

// Who pauses: rimokon cast, or the TV's own remote, by the key it sends.
func pausesByRimokon(ctx context.Context, m *timing) error { _, err := m.do(ctx, "pause"); return err }
func pausesByKey(ctx context.Context, m *timing) error {
	m.asked = append(m.asked, timingCommand{m.now(), "pause"})
	_, err := m.r.ok(ctx, "tv", "key", "PAUSE")
	return err
}

// jumpsWhilePaused are the jumps to record on a real LG: forward and back, once the caster believes the
// TV again after the pause and while it still doubts it, for each way to pause. None is near where the
// video is by then, whether or not the TV took those before it.
var jumpsWhilePaused = []pausedJump{
	{"Rimokon", pausesByRimokon, 6 * time.Second, 120},
	{"Rimokon", pausesByRimokon, time.Second, 90},
	{"the remote", pausesByKey, 6 * time.Second, 150},
	{"the remote", pausesByKey, time.Second, 30},
}

// timePausedJumps records whether a paused TV takes a jump, and where it then goes on from (#782). When
// it refuses one, it's asked once more, not by the caster: for the TV's own answer.
func timePausedJumps(jumps ...pausedJump) func(context.Context, *timing) error {
	return func(ctx context.Context, m *timing) error {
		for _, j := range jumps {
			if err := j.pause(ctx, m); err != nil {
				return err
			}
			if err := m.r.pause(ctx, j.after); err != nil {
				return err
			}
			name := fmt.Sprintf("jump to %d, %s after %s paused", j.to, j.after, j.by)
			if paused, err := m.seesPaused(ctx); err != nil {
				return err
			} else if !paused {
				m.checks = append(m.checks, timingCheck{name, func(_, _ []timingSample) (string, bool) { return "the TV didn't pause, so none was made", false }})
				continue
			}
			p := pausedJumpRun{to: j.to, from: m.now()}
			m.asked = append(m.asked, timingCommand{p.from, "seek"})
			result, err := m.r.rimokonResult(ctx, 60*time.Second, nil, "cast", "seek", strconv.Itoa(j.to))
			if err != nil {
				return err
			}
			p.kept = result.Code == 0 && strings.Contains(result.Err, keptJump)
			p.refused = result.Code != 0 || p.kept
			if result.Code != 0 && !strings.Contains(result.Err, refusedJump) {
				return errors.New("rimokon cast seek: " + m.r.diagnostic(result))
			}
			p.done = m.now()
			if err = m.r.pause(ctx, 7*time.Second); err != nil { // past the caster's doubt of the TV
				return err
			}
			p.watched = m.now()
			if p.refused {
				p.answer = "took it when asked once more"
				if err := m.player.Seek(ctx, int64(j.to)); err != nil {
					p.answer = "answered " + dlna.Why(err)
				}
				if err = m.r.pause(ctx, time.Second); err != nil {
					return err
				}
			}
			p.resumed = m.now()
			if err = m.then(ctx, 7*time.Second, "resume"); err != nil {
				return err
			}
			p.end = m.now()
			m.checks = append(m.checks, timingCheck{name, func(rimokon, tv []timingSample) (string, bool) {
				return judgePausedJump(rimokon, tv, p)
			}})
		}
		return nil
	}
}

// seesPaused waits up to 5 s for the TV to say it's paused: an LG can take over a second.
func (m *timing) seesPaused(ctx context.Context) (bool, error) {
	paused := func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return len(m.tv) > 0 && m.tv[len(m.tv)-1].state == "PAUSED_PLAYBACK"
	}
	for range 20 {
		if paused() {
			return true, nil
		}
		if err := m.r.pause(ctx, timingGap); err != nil {
			return false, err
		}
	}
	return paused(), nil
}

// pausedJumpRun is when each part of a jump while paused was, and what came of it.
type pausedJumpRun struct {
	to           int
	from, done   float64 // rimokon cast seek
	refused      bool
	answer       string  // the TV's, when it refused
	kept         bool    // and the jump is to be made once the video goes on
	watched      float64 // nothing was asked of the TV from done to here
	resumed, end float64
}

// judgePausedJump says what the TV did with a jump while it was paused. It's wrong when Rimokon said
// otherwise: that the TV took one it never made, or refused one it did; or when Rimokon ends more than a
// second from where the TV is. A TV that makes the jump only as it plays on has taken it. One that was kept
// shows as its place meanwhile, and the TV is there in the end.
func judgePausedJump(rimokon, tv []timingSample, p pausedJumpRun) (string, bool) {
	known := func(samples []timingSample, from, to float64) []timingSample {
		return slices.DeleteFunc(between(samples, from, to), func(s timingSample) bool { return s.second < 0 })
	}
	before, after := known(tv, 0, p.from), known(tv, p.done, p.watched)
	on, shown := saying(between(tv, p.resumed, p.end), "PLAYING"), known(rimokon, p.done, p.watched)
	if len(before) == 0 || len(after) == 0 || len(on) == 0 || len(shown) == 0 {
		return fmt.Sprintf("not seen: %d samples of the TV before it, %d after, %d of it playing on, %d of Rimokon's", len(before), len(after), len(on), len(shown)), false
	}
	was, stood, its := before[len(before)-1].second, after[len(after)-1], shown[len(shown)-1]
	// A TV may land on the keyframe before; and one that played on meanwhile is further.
	there := func(second int) bool { return second >= p.to-timingKeyframes && second < p.to+20 }
	word, moved := "took it", there(stood.second)
	if p.refused {
		word = "refused it (" + p.answer + ")"
	}
	if p.kept {
		word += ", so it was kept"
	}
	text := fmt.Sprintf("paused at %d, the TV %s, and %.1f s later was at %d, %s; Rimokon said %d, %s; resumed, the TV played from %d",
		was, word, stood.at-p.done, stood.second, strings.Join(states(after), " then "), its.second, its.state, on[0].second)
	if p.kept {
		last := on[len(on)-1].second
		return text + fmt.Sprintf(", and was at %d at the end", last), !moved && its.second == p.to && there(last)
	}
	made := moved || !p.refused && there(on[0].second) // (asked once more, one that refused may have taken that)
	if made && !moved {
		text += ": the jump, only then"
	}
	off := its.second - stood.second
	return text, made != p.refused && (made && !moved || off >= -1 && off <= 1)
}

// states are the states in turn.
func states(samples []timingSample) []string {
	var out []string
	for _, s := range samples {
		out = append(out, s.state)
	}
	return slices.Compact(out)
}
