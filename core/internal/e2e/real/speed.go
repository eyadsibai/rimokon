//go:build linux || darwin

package real

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	speedWarmUp = 2                      // runs of each that don't count: one down, one up
	speedGap    = 200 * time.Millisecond // before each, so that none waits for what the last one began
	speedLimit  = 10 * time.Second       // for each
)

// speed times commands on a real TV, runs times each (an even number, for as many steps up as down): vol down and vol up
// in turn, until the TV says its new volume, then status and status --json, until they end. The clock starts just before the
// process does, as in contract/speed, which times them on simulated TVs. The volume goes down first, so it's never
// louder than it was, and it ends where it began. It runs only when RIMOKON_E2E_RUN names it.
func speed(runs int) func(context.Context, *runner, io.Writer) error {
	return func(ctx context.Context, r *runner, diagnostic io.Writer) (err error) {
		if r.intent.run == nil {
			return skipped{"set RIMOKON_E2E_RUN=speed to authorize the check of how fast commands are (less than a minute on a simulator, with the volume one step down and up again)"}
		}
		tv, err := r.status(ctx)
		if err != nil {
			return err
		}
		if !tv.On || *tv.Muted || *tv.Volume == 0 {
			return skipped{"the TV has to be on, not muted, and at a volume of 1 or more: the check takes it one step down and up again"}
		}
		volume := *tv.Volume
		p, lines, err := r.listen(ctx)
		if err != nil {
			return err
		}
		defer func() {
			err = errors.Join(err, p.stop())
			go func() {
				for range lines { // its reader may be waiting to hand one over
				}
			}()
		}()
		if err = pipeReady(ctx, lines); err != nil {
			return err
		}
		for _, one := range []struct {
			what string
			took func(run int) (time.Duration, error)
		}{
			{"vol down or up, until the TV says its new volume", func(run int) (time.Duration, error) {
				if run%2 == 0 {
					return r.timeVolume(ctx, lines, "down", volume-1)
				}
				return r.timeVolume(ctx, lines, "up", volume)
			}},
			{"status", func(int) (time.Duration, error) { return r.timeStatus(ctx, volume, "status") }},
			{"status --json", func(int) (time.Duration, error) { return r.timeStatus(ctx, volume, "status", "--json") }},
		} {
			var all []time.Duration
			for run := range speedWarmUp + runs {
				if err = r.pause(ctx, speedGap); err != nil {
					return err
				}
				took, err := one.took(run)
				if err != nil {
					return err
				}
				if run >= speedWarmUp {
					all = append(all, took)
				}
			}
			slices.Sort(all)
			fmt.Fprintf(diagnostic, "e2e: rimokon %s: median %.1f ms, 90th percentile %.1f ms, of %d runs\n", one.what, nearestRank(all, .5), nearestRank(all, .9), runs)
		}
		return r.waitVolume(ctx, volume)
	}
}

// nearestRank is the time, in milliseconds, within which this part of them were. They're sorted.
func nearestRank(took []time.Duration, part float64) float64 {
	return float64(took[max(0, int(math.Ceil(float64(len(took))*part))-1)]) / float64(time.Millisecond)
}

// pipeLine is a line of rimokon tv pipe, and when it came.
type pipeLine struct {
	text string
	at   time.Time
}

// listen opens rimokon tv pipe, which says what changes on the TV. Its lines end when it does.
func (r *runner) listen(ctx context.Context) (*child, <-chan pipeLine, error) {
	from, to, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	p, err := r.start(ctx, []string{"tv", "pipe"}, nil, childIO{keepInput: true, out: to})
	to.Close() // the child has its own
	if err != nil {
		from.Close()
		return nil, nil, err
	}
	lines := make(chan pipeLine, 16)
	go func() {
		defer from.Close()
		defer close(lines)
		for s := bufio.NewScanner(from); s.Scan(); {
			lines <- pipeLine{s.Text(), time.Now()}
		}
	}()
	return p, lines, nil
}

func pipeReady(ctx context.Context, lines <-chan pipeLine) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for {
		select {
		case l, more := <-lines:
			if !more {
				return errors.New("rimokon tv pipe ended before it was ready")
			}
			if strings.Contains(l.text, `"ready"`) {
				return nil
			}
		case <-ctx.Done():
			return fmt.Errorf("rimokon tv pipe wasn't ready: %w", ctx.Err())
		}
	}
}

// timeVolume is how long it takes from the start of rimokon vol down or up until the TV says that its volume is want.
func (r *runner) timeVolume(ctx context.Context, lines <-chan pipeLine, way string, want int) (took time.Duration, err error) {
	ctx, cancel := context.WithTimeout(ctx, speedLimit)
	defer cancel()
	p, err := r.start(ctx, []string{"vol", way}, nil, childIO{})
	if err != nil {
		return 0, err
	}
	for ended := p.ended; ended != nil || took == 0; { // the TV may say it before the command has ended, or after
		select {
		case <-ended:
			if ended = nil; p.waitErr != nil {
				result, _ := p.wait(ctx)
				return 0, fmt.Errorf("rimokon vol %s exited %d: %s", way, result.Code, r.diagnostic(result))
			}
		case l, more := <-lines:
			if !more {
				return 0, errors.Join(errors.New("rimokon tv pipe ended during the check"), p.stop())
			}
			var says struct {
				Volume *int `json:"volume"`
			}
			if json.Unmarshal([]byte(l.text), &says) != nil || says.Volume == nil {
				continue // it's about something else
			}
			if *says.Volume != want {
				return 0, errors.Join(fmt.Errorf("after vol %s the TV's volume is %d, not %d; something else may have changed it", way, *says.Volume, want), p.stop())
			}
			took = l.at.Sub(p.began)
		case <-ctx.Done():
			return 0, errors.Join(fmt.Errorf("after vol %s the TV didn't say that its volume is %d: %w", way, want, ctx.Err()), p.stop())
		}
	}
	return took, nil
}

// timeStatus is how long rimokon status takes, from its start to its end. It has to say the TV's volume.
func (r *runner) timeStatus(ctx context.Context, volume int, args ...string) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, speedLimit)
	defer cancel()
	p, err := r.start(ctx, args, nil, childIO{})
	if err != nil {
		return 0, err
	}
	result, err := p.wait(ctx)
	if err != nil {
		return 0, err
	}
	if result.Code != 0 || !strings.Contains(result.Out, strconv.Itoa(volume)) {
		return 0, fmt.Errorf("rimokon %s exited %d, and didn't say the volume %d: %s", strings.Join(args, " "), result.Code, volume, r.diagnostic(result))
	}
	return p.took, nil
}
