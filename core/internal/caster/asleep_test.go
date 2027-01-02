package caster

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/py"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
)

// asleepLG has the table's TVs be LGs in standby, whose player answers all the same. `beam tv on` turns them on,
// which they say a look later; wakes is how often it was run.
func asleepLG(k *table, wakes *int) {
	looks := 0
	k.finder.kind = func(string) string { return "lg" }
	k.finder.settle = 10 * time.Millisecond
	k.finder.on = func(context.Context, string, string) device.Power {
		if *wakes == 0 {
			return device.Asleep
		}
		if looks++; looks == 1 {
			return device.Asleep
		}
		return device.On
	}
	beam := k.finder.beam
	k.finder.beam = func(ctx context.Context, name, in string, wait time.Duration, args ...string) bool {
		if strings.Join(args, " ") == "tv on" {
			*wakes++
		}
		return beam(ctx, name, in, wait, args...)
	}
}

// An LG in standby still answers for its player, and that plays a video with the screen off, to its end.
// So the TV is turned on first, whether its player was just found or is the one from before.
func TestAnLGInStandbyIsTurnedOnFirst(t *testing.T) {
	const host = "192.0.2.2"
	for _, known := range []bool{false, true} {
		k := newTable(t)
		wakes := 0
		asleepLG(k, &wakes)
		was := tv{name: "tv2", host: host, via: "dlna"}
		if known {
			was.screen = k.tvs[host]
		}
		var notes []string
		got, err := k.finder.find(t.Context(), was, false, func(s string) { notes = append(notes, s) })
		if err != nil || got.screen == nil || got.late {
			t.Fatalf("known %v: %+v, %v", known, got, err)
		}
		if wakes != 1 || notes[len(notes)-1] != "Waking the TV…" {
			t.Errorf("known %v: turned on %d times, said %q", known, wakes, notes)
		}
		if on := k.finder.on(t.Context(), "", ""); on != device.On {
			t.Errorf("known %v: found while the TV says %q", known, on)
		}
	}
}

// One that doesn't come on gets no video: it would play unseen.
func TestAnLGThatStaysInStandbyGetsNoVideo(t *testing.T) {
	k := newTable(t)
	k.finder.kind = func(string) string { return "lg" }
	k.finder.on = func(context.Context, string, string) device.Power { return device.Asleep }
	k.finder.wakeWait = 1200 * time.Millisecond
	k.do("play", on("192.0.2.2"), k.film("a.mp4"))
	k.settle()
	k.is("error", errStaysOff.Error())
	k.told(k.tvs["192.0.2.2"])
}

// A TV that doesn't say whether it's on gets its video as ever, and not much later.
func TestAnLGThatSaysNothingOfItsPower(t *testing.T) {
	k := newTable(t)
	k.finder.kind = func(string) string { return "lg" }
	k.finder.on = func(ctx context.Context, _, _ string) device.Power { <-ctx.Done(); return "" }
	start := time.Now()
	got, err := k.finder.find(t.Context(), tv{name: "tv2", host: "192.0.2.2", via: "dlna"}, false, func(string) {})
	if took := time.Since(start); err != nil || got.screen == nil || took > onWait+time.Second {
		t.Errorf("%+v, %v after %v", got, err, took)
	}
	if k.drain(); len(k.runs) != 0 {
		t.Errorf("beam was run: %q", k.runs)
	}
}

// What it said is heard however long the search beside the question takes.
func TestAnLGsAnswerIsntLostInTheSearch(t *testing.T) {
	k := newTable(t)
	k.finder.kind = func(string) string { return "lg" }
	k.finder.on = func(context.Context, string, string) device.Power { return device.On }
	searches := 0
	k.finder.dlna = func(ctx context.Context, host string, _ int) (screen, error) {
		if searches++; searches == 1 {
			pause(ctx, onWait+200*time.Millisecond)
			return nil, dlna.ErrDiscoveryTimeout
		}
		return k.tvs[host], nil
	}
	for range 8 {
		searches = 0
		got, err := k.finder.find(t.Context(), tv{name: "tv2", host: "192.0.2.2", via: "dlna"}, false, func(string) {})
		if err != nil || !got.late {
			t.Fatalf("%+v, %v", got, err)
		}
	}
	if k.drain(); len(k.runs) != 0 {
		t.Errorf("beam was run: %q", k.runs)
	}
}

// drain does what's posted by now.
func (k *table) drain() {
	for {
		select {
		case do := <-k.posted:
			do()
		default:
			return
		}
	}
}

// Somebody who turns the TV off while the credits run doesn't want it on again for the next film. That one
// waits, and a play turns the TV on.
func TestTheQueueDoesntTurnTheTVOnAgain(t *testing.T) {
	const host = "192.0.2.2"
	for _, tc := range []struct{ name, kind, says string }{
		{"in standby", "lg", "The TV was turned off"},
		{"gone", "lg", "Lost the TV"},
		{"gone, another kind", "samsung", "Lost the TV"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newTable(t)
			power := device.On
			k.finder.kind = func(string) string { return tc.kind }
			k.finder.settle = 10 * time.Millisecond
			k.finder.on = func(context.Context, string, string) device.Power { return power }
			k.finder.dlna = func(_ context.Context, host string, _ int) (screen, error) {
				if s := k.tvs[host]; !s.off {
					return s, nil
				}
				return nil, dlna.ErrDiscoveryTimeout
			}
			k.do("play", on(host), k.film("a.mp4"), k.film("b.mp4"))
			k.settle()
			tv := k.tvs[host]
			for _, state := range []string{"TRANSITIONING", "PLAYING"} {
				tv.say = looked{state: state}
				k.after(time.Second)
			}
			k.is("playing", "")
			k.after(9 * time.Second) // past the time a TV still says what it did before
			tv.length, tv.at = 600, 590
			k.after(time.Second)
			tv.told = nil
			if power = device.Asleep; tc.says == "Lost the TV" {
				power, tv.off = "", true
			}
			k.stopsBy(tv, "")
			k.settle()
			k.is("stopped", tc.says)
			if k.index != 1 {
				t.Errorf("it's at %d of the queue", k.index)
			}
			if slices.Contains(tv.told, "load") {
				t.Errorf("the TV was told %q", tv.told)
			}
			if k.drain(); len(k.runs) != 0 {
				t.Fatalf("beam was run: %q", k.runs)
			}

			tv.off = false
			k.finder.on = func(context.Context, string, string) device.Power {
				if power == device.Asleep {
					power = device.On
					return device.Asleep
				}
				return power
			}
			k.do("resume", nil)
			k.settle()
			k.is("starting", "Starting on the TV…")
			if woken := slices.Contains(k.runs, "tv2|tv on"); woken != (tc.says == "The TV was turned off") {
				t.Errorf("beam was run: %q", k.runs)
			}
		})
	}
}

// A message over a film goes on with it by itself. On a TV that was put in standby meanwhile it stays paused,
// until somebody resumes it.
func TestAMessageDoesntTurnAnLGOnAgain(t *testing.T) {
	const host = "192.0.2.2"
	k := newTable(t)
	wakes := 0
	k.finder.on = func(context.Context, string, string) device.Power { return device.On }
	tv := k.plays(on(host), k.film("a.mp4"))
	tv.at, tv.length = 70, 600
	k.after(time.Second)
	s := Service{player: k.queuePlayer}
	o := py.NewObject().Set("name", "tv2").Set("host", host).Set("cast", false).Set("over", true).
		Set("by", int(time.Now().Add(time.Minute).UnixMilli())).Set("token", "test")
	for _, cmd := range []string{messageCheck, messageHold} {
		if err := s.do(cmd, nil, o); err != nil {
			t.Fatal(err)
		}
	}
	asleepLG(k, &wakes)
	tv.told = nil
	if err := s.do(messageReturn, nil, o.Set("resume", true)); err != nil {
		t.Fatal(err)
	}
	k.settle()
	s.checkFilm()
	k.is("paused", errMessageResume.Error())
	if wakes != 0 || slices.Contains(tv.told, "load") {
		t.Errorf("turned on %d times, and told %q", wakes, tv.told)
	}
	if err := s.do("resume", nil, nil); err != nil {
		t.Fatal(err)
	}
	k.settle()
	k.is("starting", "Starting on the TV…")
	if wakes != 1 || k.on.resumed < 60 {
		t.Errorf("turned on %d times, and it goes on from %d s", wakes, k.on.resumed)
	}
}

// A TV's answer that comes too late for a command that was replaced does nothing.
func TestAReplacedCommandDoesntWakeAnLG(t *testing.T) {
	k := newTable(t)
	k.finder.kind = func(string) string { return "lg" }
	ctx, cancel := context.WithCancel(t.Context())
	k.finder.on = func(context.Context, string, string) device.Power { cancel(); return device.Asleep }
	k.finder.find(ctx, tv{name: "tv2", host: "192.0.2.2", via: "dlna"}, false, func(string) {})
	if k.drain(); len(k.runs) != 0 {
		t.Errorf("beam was run: %q", k.runs)
	}
}
