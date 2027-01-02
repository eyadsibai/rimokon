package caster

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
	"github.com/eyadsibai/rimokon/core/internal/shared/runtime"
)

// Casting is what Rimokon casts now, on one TV or on a group of them, for a call on this computer
// (device.AppLink). It never starts the service.
type Casting struct{ handle string }

// whatever asks for what's cast on any TV, where a watch or a command is for one TV otherwise.
const whatever = "whatever"

// forTheCall is the State of what a call leaves alone: it may be the call's own sound, or what's shown to
// the others; or it's on a TV away from home, where somebody else watches.
const forTheCall = "left alone"

// How long the service may take to say what it casts, to begin with a pause, and to be done with it: a TV
// that answers late has it meanwhile.
const castSays, castBegins, castDoes = 3 * time.Second, 5 * time.Second, 25 * time.Second

// takesOver are the commands after which a pause isn't the call's any more: whoever gives them has the say.
var takesOver = []string{"pause", "resume", "toggle", "seek"}

// callsHandle is what a call knows a playback by.
func callsHandle(st *status) string { return st.handle + "." + strconv.Itoa(st.told) }

// Now is what it casts. The ID is that of this playback alone, which another video has not, nor the same one
// started again, and only until somebody has it pause, go on or seek. The State is starting until it plays.
func (c *Casting) Now(ctx context.Context) (*device.Playing, error) {
	c.handle = ""
	if dir, err := runtime.Find("cast"); err == nil && dir != "" && presents(ctx, dir) {
		return &device.Playing{App: "cast", State: forTheCall, Position: -1}, nil
	}
	said, err := controlWithin(ctx, watchCast, jsonv.NewObject().Set(whatever, true), castSays, castSays)
	if errors.Is(err, noService) {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, device.Errorf(device.ErrNoAnswer, "the background service didn't say what it casts")
	}
	state := text(said.Get("playing"))
	if state == "" {
		return nil, nil
	}
	c.handle = text(said.Get("handle"))
	return &device.Playing{App: "cast", ID: c.handle, State: state, Position: -1}, nil
}

// presents says whether a presentation is on. One that was killed leaves its socket, and nobody answers there.
func presents(ctx context.Context, dir string) bool {
	c, err := (netdial.Dialer{Timeout: castSays}).DialContext(ctx, "unix", presentationSocket(dir))
	if err == nil {
		c.Close()
	}
	return err == nil
}

// Tell pauses what Now said last, or has it go on, if it's still that.
func (c *Casting) Tell(ctx context.Context, play bool) error {
	if c.handle == "" {
		return noPlayback
	}
	verb := "pause"
	if play {
		verb = "resume"
	}
	_, err := controlWithin(ctx, controlCast, jsonv.NewObject().Set(whatever, true).Set("handle", c.handle).Set("verb", verb), castBegins, castDoes)
	return err
}

func (c *Casting) Close() error { return nil }

// leftAloneOnCall is asked again when the call's command comes: somebody can mark the TV as away from home
// after the first look, while the same film is still on.
func (st *status) leftAloneOnCall() bool {
	return text(st.State.Get("kind")) == computerSound || remoteReceiver(st.TV, st.Host)
}

// castSummary is the service's word on it: with no playing when it casts nothing.
func castSummary(st *status) *jsonv.Object {
	out := jsonv.NewObject().Set("ok", true)
	starting := st != nil && (st.doing() == "preparing" || st.doing() == "starting")
	switch {
	case !starting && !underway(st):
		return out
	case st.leftAloneOnCall():
		return out.Set("playing", forTheCall)
	case starting:
		return out.Set("playing", "starting")
	}
	return out.Set("handle", callsHandle(st)).Set("playing", st.doing())
}
