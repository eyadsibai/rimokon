//go:build linux || darwin

package caster

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	dlnasim "github.com/eyadsibai/rimokon/core/internal/sim/dlna"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// noWord is for a field that cast status leaves out.
func noWord(v any) bool { return v == nil }

// waitsFor is a jump that the TV doesn't take as it's paused: the command says when it's made, and cast
// status shows the place, as one that waits.
func (f *fixture) waitsFor(to int, clock string, words ...string) {
	f.t.Helper()
	f.cast(words...).Want(0, "", "rimokon: the TV takes no jump while it's paused: the video goes on from "+clock+" when it plays again\n")
	f.until(object{"state": "paused", "position": to, "jump_waits": true, "message": ""})
}

// A real LG takes no jump while it's paused (#782). It's kept, and made once the video goes on: paused and
// resumed from here, or at the TV itself.
func TestLGCastKeepsAJumpUntilTheVideoGoesOn(t *testing.T) {
	f := bareFixture(t)
	sim, err := lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...), DLNA: true, LoadTransition: quickLoad, PausedSeekRefused: true})
	must(t, err)
	t.Cleanup(func() { must(t, sim.Close()) })
	f.configure(tvConfig{"living", "lg", sim.Host()})
	t.Cleanup(f.end)
	f.ok("play", f.video("a.mp4", nil, nil))
	f.until(object{"state": "playing", "position": func(v any) bool { return num(v) >= 1 }})

	f.ok("pause")
	stood := sim.Played()
	f.waitsFor(200, "3:20", "seek", "200")
	f.waitsFor(230, "3:50", "seek", "+30")
	if out := f.cast("status").Out; !strings.HasPrefix(out, "paused  3:50 / ") || !strings.Contains(out, "  (goes on from 3:50 when it plays again)\n") {
		t.Errorf("cast status prints\n%s", out)
	}
	var said struct{ Cast object } // for a panel, which asks nothing else
	must(t, json.Unmarshal([]byte(f.Run("rimokon", "status", "--json").Out), &said))
	if got := subset(said.Cast, "state", "position", "jump_waits"); !jsonEqual(got, object{"state": "paused", "position": 230, "jump_waits": true}) {
		t.Errorf("status --json says %v", got)
	}
	if at := sim.Played(); at != stood {
		t.Errorf("the TV went from %d to %d", stood, at)
	}
	f.ok("resume")
	f.until(object{"state": "playing", "jump_waits": noWord, "position": func(v any) bool { return inRange(v, 230, 245) }})
	if at := sim.Played(); !inRange(at, 230, 245) {
		t.Error("the TV plays at", at)
	}

	player, err := dlna.FindPlayer(context.Background(), sim.Host(), 0)
	must(t, err)
	must(t, player.Pause(context.Background()))
	f.waitsFor(0, "0:00", "prev") // the caster hasn't looked at the TV since
	must(t, player.Play(context.Background(), 30*time.Second))
	f.until(object{"state": "playing", "jump_waits": noWord, "position": func(v any) bool { return inRange(v, 0, 15) }})
	if at := sim.Played(); at > 15 {
		t.Error("the TV plays at", at)
	}
}

// Moved to another TV before it's made, it's made there.
func TestMovePlaybackCarriesAJumpThatWaits(t *testing.T) {
	if contract.OneLoopback() {
		t.Skip(contract.TwoSimulators)
	}
	f := bareFixture(t)
	living, err := lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...), DLNA: true, LoadTransition: quickLoad, PausedSeekRefused: true})
	must(t, err)
	t.Cleanup(func() { must(t, living.Close()) })
	bed, err := dlnasim.Start(dlnasim.Options{Host: contract.Loopback(t, 1900), Name: "bed"})
	must(t, err)
	t.Cleanup(func() { must(t, bed.Close()) })
	f.configure(tvConfig{"living", "lg", living.Host()}, tvConfig{"bed", "dlna", bed.Host()})
	t.Cleanup(f.end)
	f.ok("play", f.video("a.mp4", nil, nil))
	f.until(object{"state": "playing", "position": func(v any) bool { return num(v) >= 1 }})
	f.ok("pause")
	f.waitsFor(200, "3:20", "seek", "200")
	player, err := dlna.FindPlayer(context.Background(), living.Host(), 0)
	must(t, err)
	f.ok("resume")
	f.Until("the first TV to play on", func() bool { return player.State(context.Background()) == "PLAYING" })
	if r := f.Run("rimokon", "-t", "=living", "move", "=bed"); r.Code != 0 {
		t.Fatalf("exit %d, %q", r.Code, r.Err)
	}
	f.until(object{"state": "playing", "tv": "bed", "jump_waits": noWord, "position": func(v any) bool { return inRange(v, 200, 215) }})
	if at := bed.State().Position; !inRange(at, 200, 215) {
		t.Error("the second TV plays at", at)
	}
}

// With several TVs the jump waits only on the one that takes none while it's paused. The command names it, and
// cast status says it of that one.
func TestBroadcastKeepsAJumpForAPausedLG(t *testing.T) {
	if contract.OneLoopback() {
		t.Skip(contract.TwoSimulators)
	}
	f := bareFixture(t)
	living, err := lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...), DLNA: true, LoadTransition: quickLoad, PausedSeekRefused: true})
	must(t, err)
	t.Cleanup(func() { must(t, living.Close()) })
	bed, err := dlnasim.Start(dlnasim.Options{Host: contract.Loopback(t, 1900), Name: "bed"})
	must(t, err)
	t.Cleanup(func() { must(t, bed.Close()) })
	f.configure(tvConfig{"living", "lg", living.Host()}, tvConfig{"bed", "dlna", bed.Host()})
	t.Cleanup(f.end)
	rows := func(want ...object) func(any) bool {
		return func(v any) bool {
			group, _ := v.([]any)
			for i, row := range group {
				if !jsonEqual(subset(obj(row), "state", "jump_waits"), want[i]) {
					return false
				}
			}
			return len(group) == len(want)
		}
	}
	plays := object{"state": "playing"}
	f.ok("play", f.video("a.mp4", nil, nil), "--to", "=living,=bed")
	f.until(object{"group": rows(plays, plays), "position": func(v any) bool { return num(v) >= 1 }})
	f.ok("pause")
	stood := living.Played()

	f.cast("seek", "200").Want(0, "", "rimokon: living can't jump while paused: the video goes on from 3:20 there when it plays again\n")
	f.until(object{"state": "paused", "position": 200, "jump_waits": true, "group": rows(object{"state": "paused", "jump_waits": true}, object{"state": "paused"})})
	if out := f.cast("status").Out; !strings.Contains(out, "\n  living  paused  3:20  (goes on from 3:20 when it plays again)  [leader]\n  bed     paused  3:20\n") {
		t.Errorf("cast status prints\n%s", out)
	}
	if at, others := living.Played(), bed.State().Position; at != stood || others != 200 {
		t.Errorf("the LG went from %d to %d, and the other TV to %d", stood, at, others)
	}
	f.ok("resume")
	f.until(object{"state": "playing", "jump_waits": noWord, "group": rows(plays, plays)})
	if at, others := living.Played(), bed.State().Position; !inRange(at, 200, 215) || !inRange(others, 200, 215) {
		t.Errorf("the LG plays at %d, the other TV at %d", at, others)
	}
}

// A paused TV that's gone hasn't refused a jump: the command fails, and nothing waits.
func TestCastKeepsNoJumpForATVThatsGone(t *testing.T) {
	f := bareFixture(t)
	sim, err := lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...), DLNA: true, LoadTransition: quickLoad, PausedSeekRefused: true})
	must(t, err)
	t.Cleanup(func() { must(t, sim.Close()) })
	f.configure(tvConfig{"living", "lg", sim.Host()})
	t.Cleanup(f.end)
	f.ok("play", f.video("a.mp4", nil, nil))
	f.until(object{"state": "playing", "position": func(v any) bool { return num(v) >= 1 }})
	f.ok("pause")
	must(t, sim.Close())
	f.fails("the TV didn't take the jump", "seek", "200")
	if st := f.status(); st["state"] != "paused" || num(st["position"]) >= 100 || st["jump_waits"] != nil {
		t.Errorf("status says %v", subset(st, "state", "position", "jump_waits"))
	}
}

// A song that an LG plays as it is may be converted for the TV that it's moved to. The jump is another conversion
// there, from its place.
func TestMovePlaybackCarriesAJumpThatWaitsIntoAConversion(t *testing.T) {
	if contract.OneLoopback() {
		t.Skip(contract.TwoSimulators)
	}
	f := bareFixture(t)
	living, err := lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...), DLNA: true, PausedSeekRefused: true, Sound: &lg.Sound{Takes: 300 * time.Millisecond}})
	must(t, err)
	t.Cleanup(func() { must(t, living.Close()) })
	bed, err := dlnasim.Start(dlnasim.Options{Host: contract.Loopback(t, 1900), Name: "bed"})
	must(t, err)
	t.Cleanup(func() { must(t, bed.Close()) })
	f.configure(tvConfig{"living", "lg", living.Host()}, tvConfig{"bed", "dlna", bed.Host()})
	t.Cleanup(f.end)
	f.ok("play", f.video("song.flac", nil, musicProbe("flac", "flac")))
	f.until(object{"state": "playing", "mode": "direct", "position": func(v any) bool { return num(v) >= 1 }})
	f.ok("pause")
	f.waitsFor(200, "3:20", "seek", "200")
	player, err := dlna.FindPlayer(context.Background(), living.Host(), 0)
	must(t, err)
	f.ok("resume")
	f.Until("the first TV to play on", func() bool { return player.State(context.Background()) == "PLAYING" })
	if r := f.Run("rimokon", "-t", "=living", "move", "=bed"); r.Code != 0 {
		t.Fatalf("exit %d, %q", r.Code, r.Err)
	}
	f.until(object{"state": "playing", "tv": "bed", "mode": "stream", "jump_waits": noWord, "position": func(v any) bool { return inRange(v, 200, 215) }})
	if uri := bed.State().URI; !strings.Contains(uri, "?t=200&") {
		t.Errorf("the second TV has %q", uri)
	}
}
