package androidshell

import (
	"context"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// How often a remote asks what plays (every playPoll ticks); after playFailures failures in a row it asks five
// times less often. A driver's own Tick is for its tests.
const (
	PlayTick     = time.Second
	playPoll     = 3
	playFailures = 3
)

// Watch says what plays in a remote's pipe: asked every playPoll ticks and counted on
// each second in between, said when it changes.
type Watch struct {
	Ask    func(ctx context.Context) (*device.Playing, error)
	SeekTo func(ctx context.Context, secs int) (int, error)
	Tick   time.Duration
	Mu     *sync.Mutex                   // the pipe's, held for Emit
	Emit   func(*jsonv.Object)           // a line of the pipe
	Say    func(format string, a ...any) // what went wrong, for the person
	Look   <-chan struct{}               // has it ask at once, when something must have changed (nil: never)
	Front  func() string                 // the app in front, as it was said last, with Mu held (nil: nobody knows)

	// with Mu held
	now     *device.Playing
	at      time.Time // when now was asked
	last    *device.Playing
	spoke   bool
	gen     int // goes up with each seek: an answer asked for before one is out of date
	seeking bool
}

// tell says what plays now, if it changed, with Mu held.
func (w *Watch) tell() {
	app := ""
	if w.Front != nil {
		app = w.Front()
	}
	cur := w.now.InFront(app)
	if cur != nil && cur.State == "playing" && cur.Position > device.NoPlace {
		c := *cur
		c.Position = (c.Position + time.Since(w.at)).Truncate(time.Second)
		cur = &c
	}
	if w.spoke && (cur == nil) == (w.last == nil) && (cur == nil || *cur == *w.last) {
		return
	}
	w.last, w.spoke = cur, true
	w.Emit(jsonv.NewObject().Set("playing", device.PlayingJSON(cur)))
}

// Run watches until ctx is done.
func (w *Watch) Run(ctx context.Context) {
	failures := 0
	for ctx.Err() == nil {
		w.Mu.Lock()
		gen := w.gen
		w.Mu.Unlock()
		now, err := w.Ask(ctx)
		if ctx.Err() != nil {
			return
		}
		w.Mu.Lock()
		if gen == w.gen { // else a seek moved it meanwhile, and said where it is now
			w.now, w.at = now, time.Now()
		}
		w.Mu.Unlock()
		if err == nil {
			failures = 0
		} else if failures++; failures == playFailures { // said once, then tried more slowly
			w.Say("what's playing: %v", err)
		}
		w.wait(ctx, pollTicks(failures))
	}
}

// wait counts on for some ticks, until ctx is done or Look says to ask again.
func (w *Watch) wait(ctx context.Context, ticks int) {
	tick := time.NewTicker(w.Tick)
	defer tick.Stop()
	for range ticks {
		w.Mu.Lock()
		w.tell()
		w.Mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-w.Look:
			return
		case <-tick.C:
		}
	}
}

// pollTicks is how many ticks until what plays is asked for again, after failures in a row.
func pollTicks(failures int) int {
	if failures >= playFailures {
		return playPoll * 5
	}
	return playPoll
}

// Seek steps what plays to secs, in the background, one at a time: the playbar sends the
// next once this one's reported.
func (w *Watch) Seek(ctx context.Context, tasks *sync.WaitGroup, secs int) {
	w.Mu.Lock()
	defer w.Mu.Unlock()
	if w.seeking {
		return
	}
	w.seeking = true
	w.gen++
	tasks.Add(1)
	go func() {
		defer tasks.Done()
		_, err := w.SeekTo(ctx, secs)
		var now *device.Playing
		if err == nil {
			now, err = w.Ask(ctx)
		}
		if err != nil && ctx.Err() == nil {
			w.Say("seek: %v", err)
		}
		w.Mu.Lock()
		defer w.Mu.Unlock()
		w.seeking = false
		if err == nil {
			w.gen++ // answers asked for during the seek are out of date too
			w.now, w.at = now, time.Now()
			w.tell()
		}
	}()
}
