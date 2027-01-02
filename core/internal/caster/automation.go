package caster

import (
	"context"
	"crypto/rand"
	"errors"
	"net"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/runtime"
)

const (
	watchCast   = "watch-cast"
	controlCast = "control-observed-cast"
)

// Playback is the reduced view of one active movie. Its opaque handle
// belongs to this player and item and never goes to the broker.
type Playback struct {
	State              string
	Position, Duration int
	handle             string
}

var (
	noPlayback = errors.New("cast changed or unavailable")
	noService  = errors.New(noPlayback.Error()) // nobody is there to ask: nothing is cast
)

func WatchCast(ctx context.Context, tv, host string) (Playback, bool) {
	if tv == "" || host == "" {
		return Playback{}, false
	}
	reply, err := localControl(ctx, watchCast, jsonv.NewObject().Set("tv", tv).Set("host", host))
	if err != nil || text(reply.Get("handle")) == "" {
		return Playback{}, false
	}
	return Playback{State: text(reply.Get("playing")), Position: int(number(reply.Get("position"))), Duration: int(number(reply.Get("duration"))), handle: text(reply.Get("handle"))}, true
}

func (p Playback) Control(ctx context.Context, action string) error {
	if p.handle == "" || !permittedPlayerAction(action, p.State) {
		return noPlayback
	}
	_, err := localControl(ctx, controlCast, jsonv.NewObject().Set("handle", p.handle).Set("verb", action))
	return err
}

func localControl(ctx context.Context, cmd string, opts *jsonv.Object) (*jsonv.Object, error) {
	return controlWithin(ctx, cmd, opts, time.Second, time.Second)
}

// controlWithin has the service begin with it in the first of these times or not at all, and waits the second
// for its answer.
func controlWithin(ctx context.Context, cmd string, opts *jsonv.Object, begin, wait time.Duration) (*jsonv.Object, error) {
	dir, err := runtime.Find("cast")
	if err != nil || dir == "" || ctx.Err() != nil { // "" is no folder yet, and not this one
		return nil, noService
	}
	now := time.Now()
	deadline := now.Add(wait)
	if end, ok := ctx.Deadline(); ok && end.Before(deadline) {
		deadline = end
	}
	c, err := (&net.Dialer{Deadline: deadline}).DialContext(ctx, "unix", socketIn(dir))
	if err != nil {
		return nil, noService
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if err := c.SetDeadline(deadline); err != nil {
		return nil, noPlayback
	}
	latest := now.Add(begin)
	if deadline.Before(latest) {
		latest = deadline
	}
	opts.Set("expires", int(latest.UnixMilli()))
	reply, err := ask(c.(*net.UnixConn), request(cmd, nil, opts))
	if err != nil || reply == nil || reply.Get("ok") != true {
		return nil, noPlayback
	}
	return reply, nil
}

// underway says whether something plays or is paused now, which a handle stands for: on one TV, or on a group.
func underway(st *status) bool {
	return st != nil && (st.doing() == "playing" || st.doing() == "paused") && !jsonv.Truthy(st.State.Get("waiting"))
}

// controllable is what's underway on one TV that is known: automation controls nothing else.
func controllable(st *status) bool {
	return underway(st) && st.Host != "" && st.TV != "" && !jsonv.Truthy(st.State.Get("group"))
}

// Mark a replacement inside the service loop. This includes a new
// playback attempt of the same file at the same queue index.
func (s *Service) markPlayback(st *status) {
	if !underway(st) {
		return
	}
	if old := s.last.Load(); underway(old) && samePlayback(old, st) {
		st.handle = old.handle
	} else {
		st.handle = rand.Text()
	}
}

// samePlayback says whether two looks saw the same one: one try of one video, on one TV or on one group.
func samePlayback(a, b *status) bool {
	if a.group != nil || b.group != nil {
		return a.group == b.group
	}
	return a.TV == b.TV && a.Host == b.Host && a.attempt == b.attempt && number(a.State.Get("index")) == number(b.State.Get("index")) &&
		text(a.State.Get("src")) == text(b.State.Get("src"))
}

func playbackSummary(st *status, opts *jsonv.Object) *jsonv.Object {
	if opts != nil && opts.Get(whatever) == true {
		return castSummary(st)
	}
	out := jsonv.NewObject()
	if opts == nil || !controllable(st) || opts.Get("tv") != st.TV || opts.Get("host") != st.Host {
		return out.Set("ok", false)
	}
	state := st.as(time.Now())
	return out.Set("ok", true).Set("handle", st.handle).Set("playing", st.doing()).Set("position", state.Get("position")).Set("duration", state.Get("duration"))
}

func permittedPlayerAction(verb, state string) bool {
	return verb == "pause" && state == "playing" || verb == "resume" && state == "paused" || verb == "stop" && (state == "playing" || state == "paused")
}

// Revalidate inside the player's action loop, after any earlier commands.
// No expired request can drain from the queue into a later film.
func (s *Service) controlObserved(opts *jsonv.Object) error {
	st := s.last.Load()
	verb := text(opts.Get("verb"))
	until := number(opts.Get("expires"))
	may, handle := controllable(st), st.handle
	if opts.Get(whatever) == true {
		may, handle = underway(st) && !st.leftAloneOnCall(), callsHandle(st)
	} else {
		s.told++
	}
	if !may || s.film != nil || st.handle == "" || text(opts.Get("handle")) != handle || !permittedPlayerAction(verb, st.doing()) || until <= float64(time.Now().UnixMilli()) {
		return refusal(noPlayback.Error())
	}
	return s.do(verb, nil, jsonv.NewObject())
}
