package androidshell

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// watched is a Watch on its own. lines are what it says in the pipe, said what it says to the person, and asked
// how often it asked what plays (all with its lock held, but asked, a channel).
type watched struct {
	*Watch
	lines, said []string
	asked       chan struct{}
}

// watching has a Watch whose TV answers with these in turn, the last again and again.
func watching(answers ...func() (*device.Playing, error)) *watched {
	w := &watched{asked: make(chan struct{}, 1000)}
	var mu sync.Mutex
	w.Watch = &Watch{Mu: &sync.Mutex{}, Tick: time.Millisecond,
		Ask: func(context.Context) (*device.Playing, error) {
			mu.Lock()
			next := answers[0]
			if len(answers) > 1 {
				answers = answers[1:]
			}
			mu.Unlock()
			w.asked <- struct{}{}
			return next()
		},
		SeekTo: func(_ context.Context, secs int) (int, error) { return secs, nil },
		Emit:   func(o *jsonv.Object) { w.lines = append(w.lines, jsonv.Dumps(o, true)) },
		Say:    func(format string, a ...any) { w.said = append(w.said, fmt.Sprintf(format, a...)) }}
	return w
}

func paused(secs int) func() (*device.Playing, error) {
	return func() (*device.Playing, error) {
		return &device.Playing{State: "paused", Position: time.Duration(secs) * time.Second}, nil
	}
}

func position(secs int) string { return fmt.Sprintf(`"position": %d,`, secs) }

// run runs the watch until enough says so, asked with its lock held.
func (w *watched) run(t *testing.T, enough func() bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	defer func() { cancel(); <-done }()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(time.Millisecond) {
		w.Mu.Lock()
		ok := enough()
		w.Mu.Unlock()
		if ok {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("it never got there; it said %q and %q", w.lines, w.said)
		}
	}
}

// A film that plays counts on each second between looks; a paused one stays where it is.
func TestWatchCountsOn(t *testing.T) {
	w := watching(paused(0))
	w.now, w.at = &device.Playing{State: "playing", Position: 10 * time.Second}, time.Now().Add(-2500*time.Millisecond)
	w.tell()
	w.tell()
	if len(w.lines) != 1 || !strings.Contains(w.lines[0], position(12)) {
		t.Errorf("said %q", w.lines)
	}
	w.now = nil
	w.tell()
	if w.lines[len(w.lines)-1] != `{"playing": null}` {
		t.Errorf("stopped: %q", w.lines)
	}
	w.now = &device.Playing{State: "paused", Position: 10 * time.Second}
	w.tell()
	if got := w.lines[len(w.lines)-1]; !strings.Contains(got, position(10)) {
		t.Errorf("paused: %s", got)
	}
}

// Failures are said once, at the third in a row, and then it asks less often. Answers are no failures, however many.
func TestWatchFailures(t *testing.T) {
	for failures, want := range map[int]int{0: 3, 2: 3, 3: 15, 9: 15} {
		if got := pollTicks(failures); got != want {
			t.Errorf("%d failures: %d ticks", failures, got)
		}
	}
	no := func() (*device.Playing, error) { return nil, errors.New("no answer") }
	w := watching(no, no, paused(1), no, no, no, no)
	w.run(t, func() bool { return len(w.asked) > 8 })
	if len(w.said) != 1 || w.said[0] != "what's playing: no answer" {
		t.Errorf("said %q", w.said)
	}
	w = watching(paused(1))
	w.run(t, func() bool { return len(w.asked) > 5 })
	if len(w.said) != 0 || len(w.lines) != 1 {
		t.Errorf("said %q and %q", w.said, w.lines)
	}
}

// An answer asked for before a seek is out of date.
func TestWatchDropsOldAnswers(t *testing.T) {
	answer := make(chan struct{})
	w := watching(func() (*device.Playing, error) { <-answer; return paused(100)() }, paused(130))
	w.Tick = time.Minute
	w.run(t, func() bool {
		if len(w.asked) == 1 && w.gen == 0 { // it's being asked
			w.gen++
			w.now, w.at = &device.Playing{State: "paused", Position: 130 * time.Second}, time.Now()
			close(answer)
		}
		return len(w.lines) > 0
	})
	if !strings.Contains(w.lines[0], position(130)) {
		t.Errorf("said %q", w.lines)
	}
}

func TestWatchSeeks(t *testing.T) {
	var tasks sync.WaitGroup
	w := watching(paused(130))
	w.seeking = true
	w.Seek(t.Context(), &tasks, 130)
	tasks.Wait()
	if len(w.asked) != 0 || w.gen != 0 {
		t.Error("two seeks at once")
	}
	w.seeking = false
	w.Seek(t.Context(), &tasks, 130)
	tasks.Wait()
	if len(w.lines) != 1 || !strings.Contains(w.lines[0], position(130)) || w.gen != 2 || w.seeking || len(w.said) != 0 {
		t.Errorf("said %q and %q, gen %d", w.lines, w.said, w.gen)
	}
	// one that fails says why, and leaves what's known
	w = watching(paused(130))
	w.SeekTo = func(context.Context, int) (int, error) { return 0, errors.New("it doesn't jump") }
	w.Seek(t.Context(), &tasks, 130)
	tasks.Wait()
	if len(w.lines) != 0 || len(w.said) != 1 || w.said[0] != "seek: it doesn't jump" || w.gen != 1 || w.seeking {
		t.Errorf("said %q and %q, gen %d", w.lines, w.said, w.gen)
	}
	// nothing when the pipe is closing
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	w.said = nil
	w.Seek(ctx, &tasks, 130)
	tasks.Wait()
	if len(w.said) != 0 {
		t.Errorf("said %q", w.said)
	}
}

// Whoever knows that something changed has it ask at once.
func TestWatchLooksAtOnce(t *testing.T) {
	w := watching(paused(1), paused(2))
	look := make(chan struct{}, 1)
	w.Tick, w.Look = time.Hour, look
	w.run(t, func() bool {
		if len(w.asked) == 1 && len(w.lines) == 1 {
			select {
			case look <- struct{}{}:
			default:
			}
		}
		return len(w.lines) == 2 && strings.Contains(w.lines[1], position(2))
	})
}

// What doesn't say where it is has no clock that runs: it's said once.
func TestWatchWithoutAPlace(t *testing.T) {
	w := watching(paused(0))
	w.now, w.at = &device.Playing{State: "playing", Position: device.NoPlace}, time.Now().Add(-2500*time.Millisecond)
	w.tell()
	w.at = w.at.Add(-time.Minute)
	w.tell()
	if len(w.lines) != 1 || !strings.Contains(w.lines[0], `"position": null,`) {
		t.Errorf("said %q", w.lines)
	}
}
