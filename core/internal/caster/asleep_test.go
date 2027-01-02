package caster

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// asleepLG has the table's TVs be LGs in standby, whose player answers all the same. `rimokon tv on` turns them on,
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
	rimokon := k.finder.rimokon
	k.finder.rimokon = func(ctx context.Context, name, in string, wait time.Duration, args ...string) bool {
		if strings.Join(args, " ") == "tv on" {
			*wakes++
		}
		return rimokon(ctx, name, in, wait, args...)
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
		t.Errorf("rimokon was run: %q", k.runs)
	}
}

// What it said is heard however long the search beside the question takes. Eight times, as an answer that
// comes beside the end of the wait for it may be lost only now and then; and at once, as each takes that wait.
func TestAnLGsAnswerIsntLostInTheSearch(t *testing.T) {
	k := newTable(t)
	var all sync.WaitGroup
	for range 8 {
		searches := 0
		f := &finder{facing: k.finder.facing, stands: k.finder.stands, rimokon: k.finder.rimokon,
			kind: func(string) string { return "lg" },
			on:   func(context.Context, string, string) device.Power { return device.On },
			dlna: func(ctx context.Context, host string, _ int) (screen, error) {
				if searches++; searches == 1 {
					pause(ctx, onWait+200*time.Millisecond)
					return nil, dlna.ErrDiscoveryTimeout
				}
				return k.tvs[host], nil
			}}
		all.Add(1)
		go func() {
			defer all.Done()
			got, err := f.find(t.Context(), tv{name: "tv2", host: "192.0.2.2", via: "dlna"}, false, func(string) {})
			if err != nil || !got.late {
				t.Errorf("%+v, %v", got, err)
			}
		}()
	}
	all.Wait()
	if k.drain(); len(k.runs) != 0 {
		t.Errorf("rimokon was run: %q", k.runs)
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
				t.Fatalf("rimokon was run: %q", k.runs)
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
				t.Errorf("rimokon was run: %q", k.runs)
			}
		})
	}
}

// sleeper is a Cast device that says whether its TV is in standby. saidOn is whether it has said that it isn't.
type sleeper struct {
	*stage
	asleep, saidOn bool
}

func (s *sleeper) standby() bool { return s.asleep }
func (s *sleeper) saysOn() bool  { return s.saidOn }

// A Cast device's "standby" is believed only if it has said otherwise earlier in the same queue: some may say
// it of a TV that's on, and would end each queue after its first video.
func TestTheQueueBelievesACastDevicesStandby(t *testing.T) {
	const host = "192.0.2.1"
	for _, tc := range []struct {
		name         string
		saidOn, anew bool // it said that the TV is on; but another queue was started since, in which it didn't
		asleep       bool // it says standby at the first video's end
		stops        bool
	}{
		{"it was on", true, false, true, true},
		{"it's still on", true, false, false, false},
		{"it never said so", false, false, true, false},
		{"it was on in the queue before", true, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newTable(t)
			tv := k.tvs[host]
			s := &sleeper{stage: tv}
			k.finder.cast = func(context.Context, string) (screen, string, error) { return s, "", nil }
			starts := func() {
				k.do("play", cast(on(host)), k.film("a.mp4"), k.film("b.mp4"))
				k.settle()
				k.begins(tv)
				k.is("playing", "")
			}
			s.saidOn = tc.saidOn
			starts()
			if tc.anew {
				s.saidOn = false
				starts()
			}
			k.after(9 * time.Second)
			tv.length, tv.at, tv.told = 600, 590, nil
			k.after(time.Second)
			s.asleep = tc.asleep
			s.saidOn = false // what it says now; what it said before is for the queue to remember
			k.stopsBy(tv, "FINISHED")
			k.settle()
			if !tc.stops {
				k.is("starting", "Starting on the TV…")
				return
			}
			k.is("stopped", "The TV was turned off")
			if k.index != 1 || slices.Contains(tv.told, "load") {
				t.Errorf("at %d of the queue, told %q", k.index, tv.told)
			}
			k.do("resume", nil)
			k.settle()
			k.is("starting", "Starting on the TV…")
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
	o := jsonv.NewObject().Set("name", "tv2").Set("host", host).Set("cast", false).Set("over", true).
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
		t.Errorf("rimokon was run: %q", k.runs)
	}
}
