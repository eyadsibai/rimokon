package cli

import (
	"context"
	"slices"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/caster"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// castNow is what this computer casts, for a panel that shows what plays: which TV or speakers have it, where it is,
// and its place among the videos that wait. Never the files or links themselves. Nil with nothing cast; the caster that
// runs is asked, and none is started.
func castNow(ctx context.Context) *jsonv.Object {
	ctx, cancel := context.WithTimeout(ctx, time.Second) // it answers at once; a stuck one costs its part of the status
	defer cancel()
	text, ok := caster.StatusNow(ctx)
	if !ok {
		return nil
	}
	v, err := jsonv.LoadText([]byte(text))
	now := jsonv.AsObject(v)
	if state, _ := now.Get("state").(string); err != nil || !slices.Contains([]string{"preparing", "starting", "playing", "paused"}, state) {
		return nil
	}
	queue, _ := now.Get("queue").([]any)
	said := jsonv.NewObject().Set("state", now.Get("state")).Set("title", now.Get("title")).Set("tv", now.Get("tv")).
		Set("position", now.Get("position")).Set("duration", now.Get("duration")).
		Set("index", now.Get("index")).Set("count", len(queue)).Set("live", now.Get("live") == true)
	if on, _ := now.Get("speakers").([]any); len(on) > 0 { // then no TV has it
		said.Set("speakers", on)
	}
	if now.Get("jump_waits") == true { // position is where a paused TV goes on from, once it plays again
		said.Set("jump_waits", true)
	}
	if now.Get("kind") == "desktop" { // this computer's sound has no title of its own: who shows it says so in its language
		said.Set("kind", "desktop")
	}
	if by := now.Get("artist"); by != nil { // only a song has one
		said.Set("artist", by)
	}
	if now.Get("stop_only") == true { // this computer's sound over Bluetooth is paused where it comes from
		said.Set("stop_only", true)
	}
	return said
}
