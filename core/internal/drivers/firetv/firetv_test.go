//go:build linux || darwin

package firetv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
	"github.com/eyadsibai/rimokon/core/internal/shared/follow"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
	"github.com/eyadsibai/rimokon/core/internal/shared/wol"
	sim "github.com/eyadsibai/rimokon/core/internal/sim/firetv"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// What the whole program does with a Fire TV is in internal/contract/firetv. Here is what would take it too long: a TV
// that stops answering.

// testTV is a simulated Fire TV, and the driver for it.
type testTV struct {
	*sim.Sim
	t *testing.T
	d *Driver
}

// newTV is one that has allowed this computer, with waits that are short enough for a test.
func newTV(t *testing.T, as map[string]any, fields map[string]string) *testTV {
	t.Helper()
	tv := map[string]any{"prompt": sim.Allowed}
	maps.Copy(tv, as)
	s, err := sim.Start(sim.Options{Host: "127.0.0.1", Port: sim.FreePort, DIALPort: sim.FreePort, SSDPPort: sim.FreePort, Gate: simkit.NewGate(), TV: tv})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	all := map[string]string{"api_port": strconv.Itoa(s.Port())}
	maps.Copy(all, fields)
	name := strings.ToLower(strings.NewReplacer("/", "_", " ", "_").Replace(t.Name()))
	out := &testTV{s, t, New(device.Config{Kind: kind, Name: name, Host: s.Host(), Fields: all}).(*Driver)}
	saved := fmt.Sprintf("[tv.%s]\nkind = %q\nhost = %q\napi_port = %d\n", name, kind, s.Host(), s.Port())
	if mac := all["mac"]; mac != "" {
		saved += fmt.Sprintf("mac = %q\n", mac)
	}
	if err := os.MkdirAll(filepath.Dir(config.ConfigFile()), 0o700); err != nil { // a key is kept only for a TV that is set up
		t.Fatal(err)
	}
	if err := os.WriteFile(config.ConfigFile(), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	return out
}

// pair has it allow this computer.
func (tv *testTV) pair() *testTV {
	tv.t.Helper()
	if _, err := tv.d.Pair(tv.t.Context(), io.Discard); err != nil {
		tv.t.Fatal(err)
	}
	tv.set(map[string]any{"clear": true})
	return tv
}

func (tv *testTV) set(changes map[string]any) {
	tv.t.Helper()
	if err := tv.Set(changes); err != nil {
		tv.t.Fatal(err)
	}
}

func (tv *testTV) connect() *session {
	tv.t.Helper()
	s, err := tv.d.Connect(tv.t.Context(), device.PairNever)
	if err != nil {
		tv.t.Fatal(err)
	}
	tv.t.Cleanup(func() { s.Close() })
	return s.(*session)
}

// waits sets one of the driver's waits for a test.
func waits(t *testing.T, of *time.Duration, d time.Duration) {
	was := *of
	*of = d
	t.Cleanup(func() { *of = was })
}

// operations are all that a session can be asked.
var operations = map[string]func(ctx context.Context, s *session) error{
	"status":    func(ctx context.Context, s *session) error { _, err := s.Status(ctx); return err },
	"volume":    func(ctx context.Context, s *session) error { _, err := s.Volume(ctx); return err },
	"louder":    func(ctx context.Context, s *session) error { return s.SetVolume(ctx, device.VolumeChange{Step: 1}) },
	"a level":   func(ctx context.Context, s *session) error { return s.SetVolume(ctx, device.VolumeChange{To: 3}) },
	"mute":      func(ctx context.Context, s *session) error { return s.Mute(ctx, true) },
	"off":       func(ctx context.Context, s *session) error { return s.Power(ctx, false) },
	"on":        func(ctx context.Context, s *session) error { return s.Power(ctx, true) },
	"a key":     func(ctx context.Context, s *session) error { return s.Key(ctx, "UP") },
	"pause":     func(ctx context.Context, s *session) error { return s.Media(ctx, "pause") },
	"apps":      func(ctx context.Context, s *session) error { _, err := s.Apps(ctx); return err },
	"an app":    func(ctx context.Context, s *session) error { _, err := s.Resolve(ctx, []string{"netflix"}); return err },
	"open":      func(ctx context.Context, s *session) error { return s.Launch(ctx, s.app("com.netflix.ninja"), nil) },
	"close":     func(ctx context.Context, s *session) error { return s.Quit(ctx, s.app("com.netflix.ninja")) },
	"on screen": func(ctx context.Context, s *session) error { _, err := s.Foreground(ctx); return err },
	"text":      func(ctx context.Context, s *session) error { return s.typed(ctx, "abc") },
	"a picture": func(ctx context.Context, s *session) error { _, err := s.tv().Bytes(ctx, "screencap -p"); return err },
	"identity": func(ctx context.Context, s *session) error {
		_, err := s.ask(ctx, "ip addr show", commandWait)
		return err
	},
	"a fire tv?": func(ctx context.Context, s *session) error { return s.isFireTV(ctx) },
}

// A TV that stops answering is given up after a while, in words that say so, and the connection isn't used for what
// comes late.
func TestATVThatStopsAnswering(t *testing.T) {
	waits(t, &commandWait, 300*time.Millisecond)
	waits(t, &pictureWait, 300*time.Millisecond)
	tv := newTV(t, map[string]any{"kind": "set"}, nil).pair()
	for name, do := range operations {
		t.Run(name, func(t *testing.T) {
			s := tv.connect()
			defer s.Close() // the simulated TV takes only so many at once
			tv.set(map[string]any{"hold": "answers"})
			defer tv.set(map[string]any{"hold": ""})
			began := time.Now()
			err := do(t.Context(), s)
			if !errors.Is(err, device.ErrNoAnswer) || !strings.Contains(err.Error(), "the Fire TV took too long to answer") {
				t.Errorf("%v", err)
			}
			if took := time.Since(began); took > 10*time.Second {
				t.Errorf("it took %v", took)
			}
		})
	}
}

// A press is first asked for whether the TV answers. One that's never late (it went with a first key, say) gives up a
// silent TV after a while all the same.
func TestAPressOnATVThatStopsAnswering(t *testing.T) {
	waits(t, &commandWait, 300*time.Millisecond)
	tv := newTV(t, nil, nil).pair()
	s := tv.connect()
	presses := keypress.New(func(string) {})
	defer presses.End()
	press := presses.At("UP", time.Now()) // (these tests' presses have an hour)
	defer press.Done()
	tv.set(map[string]any{"hold": "answers"})
	defer tv.set(map[string]any{"hold": ""})
	time.Sleep(500 * time.Millisecond) // one that said something just now isn't asked
	ended := make(chan error, 1)
	go func() { ended <- s.Key(press.In(t.Context()), "UP") }()
	select {
	case err := <-ended:
		if !errors.Is(err, device.ErrNoAnswer) || !strings.Contains(err.Error(), "the Fire TV took too long to answer") {
			t.Errorf("%v", err)
		}
	case <-time.After(10 * time.Second):
		t.Error("it's still waiting")
	}
	if got := tv.State(); len(got.Keys) != 0 {
		t.Errorf("the TV got %v", got.Keys)
	}
}

// Half an answer, and then silence or the end, is no answer: nothing is read from it.
func TestHalfAnAnswer(t *testing.T) {
	waits(t, &commandWait, 300*time.Millisecond)
	waits(t, &pictureWait, 300*time.Millisecond)
	tv := newTV(t, map[string]any{"kind": "set", "volume": 7, "app": "com.netflix.ninja"}, nil).pair()
	for breaks, kind := range map[string]error{"half": device.ErrNoAnswer, "gone": device.ErrUnreachable} {
		for _, name := range []string{"status", "volume", "a level", "apps", "on screen", "a picture", "identity"} {
			t.Run(breaks+"/"+name, func(t *testing.T) {
				s := tv.connect()
				tv.set(map[string]any{"breaks": breaks})
				if err := operations[name](t.Context(), s); !errors.Is(err, kind) {
					t.Errorf("%v, want %v", err, kind)
				}
			})
		}
	}
	if got := tv.State().Volume; got != 7 {
		t.Errorf("the volume is %d", got)
	}
}

// Whatever is going on ends with the connection.
func TestTheTVGoesAwayMeanwhile(t *testing.T) {
	tv := newTV(t, map[string]any{"kind": "set"}, nil).pair()
	for name, do := range operations {
		t.Run(name, func(t *testing.T) {
			s := tv.connect()
			tv.set(map[string]any{"clear": true, "hold": "answers"})
			defer tv.set(map[string]any{"hold": ""})
			done := make(chan error, 1)
			go func() { done <- do(t.Context(), s) }()
			for len(tv.State().Lines) == 0 {
				time.Sleep(5 * time.Millisecond)
			}
			tv.set(map[string]any{"drop": true})
			if err := <-done; !errors.Is(err, device.ErrUnreachable) || !strings.Contains(err.Error(), "the connection to the Fire TV closed") {
				t.Errorf("%v", err)
			}
		})
	}
}

// One that takes the connection and says nothing, as a TV does that is just waking up or hangs.
func TestASilentTV(t *testing.T) {
	waits(t, &connectWait, 300*time.Millisecond)
	waits(t, &statusWait, 300*time.Millisecond)
	tv := newTV(t, nil, nil).pair()
	tv.set(map[string]any{"hold": "both"})
	defer tv.set(map[string]any{"hold": ""})
	_, err := tv.d.Connect(t.Context(), device.PairIfNeeded)
	_, status := tv.d.ConnectForStatus(t.Context())
	for _, err := range []error{err, status} {
		if !errors.Is(err, device.ErrUnreachable) || !strings.Contains(err.Error(), "didn't answer") {
			t.Errorf("%v", err)
		}
	}
}

// A remote can be held up partway through getting a line of keys ready.
type timedKey func(context.Context) context.Context

func (k timedKey) In(ctx context.Context) context.Context { return k(ctx) }

func TestOneOldKeyWithAFreshOne(t *testing.T) {
	tv := newTV(t, nil, nil).pair()
	s := tv.connect()
	t.Setenv("RIMOKON_TEST_KEY_WAIT", "1")
	presses := keypress.New(func(string) {})
	defer presses.End()
	var up, down *keypress.Press
	first := func(ctx context.Context) context.Context {
		if up == nil {
			up = presses.At("up", time.Now())
			t.Cleanup(up.Done)
		}
		return up.In(ctx)
	}
	second := func(ctx context.Context) context.Context {
		if up == nil {
			return ctx // the connection is checked before the group is put together
		}
		if down == nil {
			time.Sleep(keypress.Longest() + 50*time.Millisecond)
			down = presses.At("down", time.Now())
			t.Cleanup(down.Done)
		}
		return down.In(ctx)
	}
	group := []pressed[timedKey]{{first, []int{19}}, {second, []int{20}}}
	if _, _, err := together(t.Context(), s, group); err != nil && !errors.Is(err, keypress.ErrLate) {
		t.Fatal(err)
	}
	if keys := tv.State().Keys; !slices.Equal(keys, []int{20}) {
		t.Errorf("the TV got %v, want only the fresh key", keys)
	}
}

// A pipe doesn't go on with a TV that says nothing any more: what it shows would be old.
func TestPipeOfATVThatStopsAnswering(t *testing.T) {
	waits(t, &pollWait, 300*time.Millisecond)
	waits(t, &pollTick, 20*time.Millisecond)
	tv := newTV(t, nil, nil).pair()
	s := tv.connect()
	tv.set(map[string]any{"hold": "answers"})
	defer tv.set(map[string]any{"hold": ""})
	err := s.Pipe(t.Context(), make(chan keypress.Line), io.Discard)
	if !errors.Is(err, device.ErrUnreachable) || err.Error() != "the connection to the Fire TV closed" {
		t.Errorf("%v", err)
	}
}

// ---------- power ----------

// A TV that doesn't know the key that only wakes is turned on by the one that toggles, pressed once.
func TestWakeByThePowerKey(t *testing.T) {
	waits(t, &lookAgain, time.Millisecond)
	tv := newTV(t, map[string]any{"power": "Asleep", "ignores": []int{wakeKey}}, nil).pair()
	if slept, err := tv.connect().wake(t.Context()); err != nil || !slept {
		t.Errorf("it slept: %t, %v", slept, err)
	}
	if s := tv.State(); s.Power != "Awake" || !slices.Equal(s.Keys, []int{wakeKey, powerKey, homeKey}) {
		t.Errorf("%s by %v", s.Power, s.Keys)
	}
}

// One that stays as it was is said to, and its power key isn't pressed over and over.
func TestATVThatStaysAsItWas(t *testing.T) {
	waits(t, &lookAgain, time.Millisecond)
	tv := newTV(t, map[string]any{"ignores": []int{wakeKey, sleepKey, powerKey}}, nil).pair()
	s := tv.connect()
	if err := s.Power(t.Context(), false); !errors.Is(err, device.ErrRefused) || !strings.HasPrefix(err.Error(), "the Fire TV didn't turn off") {
		t.Errorf("off: %v", err)
	}
	tv.set(map[string]any{"power": "Asleep"})
	if err := s.Power(t.Context(), true); !errors.Is(err, device.ErrRefused) || !strings.HasPrefix(err.Error(), "the Fire TV didn't turn on") {
		t.Errorf("on: %v", err)
	}
	if keys := tv.State().Keys; !slices.Equal(keys, []int{sleepKey, wakeKey, powerKey}) {
		t.Errorf("keys: %v", keys)
	}
}

// One that leaves the network as it goes to sleep can't say that it sleeps. It took the key.
func TestOffLeavesTheNetwork(t *testing.T) {
	waits(t, &statusAnswer, 300*time.Millisecond)
	tv := newTV(t, nil, nil).pair()
	for _, leaves := range []string{"closed", "silent"} {
		tv.set(map[string]any{"leaves": leaves, "power": "Awake", "clear": true})
		began := time.Now()
		if err := tv.connect().Power(t.Context(), false); err != nil || time.Since(began) > 10*time.Second {
			t.Errorf("%s: %v, after %v", leaves, err, time.Since(began))
		}
		if s := tv.State(); s.Power != "Asleep" || !slices.Equal(s.Keys, []int{sleepKey}) {
			t.Errorf("%s: %s by %v", leaves, s.Power, s.Keys)
		}
	}
}

// The screensaver ends by Wake, with no Home after it: a stick's TV is on then, and the app stays.
func TestWakeEndsTheScreensaver(t *testing.T) {
	tv := newTV(t, map[string]any{"power": "Dreaming", "app": "com.netflix.ninja"}, nil).pair()
	if slept, err := tv.connect().wake(t.Context()); err != nil || !slept {
		t.Errorf("it slept: %t, %v", slept, err)
	}
	if s := tv.State(); s.Power != "Awake" || s.App != "com.netflix.ninja" || !slices.Equal(s.Keys, []int{wakeKey}) {
		t.Errorf("%s with %s by %v", s.Power, s.App, s.Keys)
	}
}

// A wake packet is for a TV that doesn't answer, and whose MAC address is known.
func TestWakePacket(t *testing.T) {
	silent := errors.New("silent")
	for name, c := range map[string]struct {
		host, mac, elsewhere string
		sent                 bool
	}{
		"no MAC address saved":       {"192.0.2.1", "", "", false},
		"not a MAC address":          {"192.0.2.1", "00:00:00:00:00:00", "", false},
		"saved":                      {"192.0.2.1", "02:00:00:00:00:0f", "", true},
		"its variable gives another": {"192.0.2.1", "02:00:00:00:00:0f", "192.0.2.2", false},
		"this computer, by number":   {"127.0.0.1", "02:00:00:00:00:0f", "", false},
		"this computer, by its name": {"localhost", "02:00:00:00:00:0f", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(config.AddressVariable(kind), c.elsewhere)
			d := New(device.Config{Kind: kind, Name: "den", Host: c.host, Fields: map[string]string{"mac": c.mac}}).(*Driver)
			said, err := d.wakePacket(t.Context(), silent)
			if c.sent != (err == nil) || c.sent != strings.Contains(said, "sent it a wake packet") || !c.sent && !errors.Is(err, silent) {
				t.Errorf("%q, %v", said, err)
			}
		})
	}
}

// While nobody is there, only an `on` turns the TV on. Whatever else a timer or Home Assistant does finds it off, and
// says so. A screensaver ends by an app all the same: the TV is on.
func TestNobodyThere(t *testing.T) {
	waits(t, &lookAgain, time.Millisecond)
	tv := newTV(t, map[string]any{"power": "Asleep"}, nil).pair()
	t.Cleanup(discover.NobodyThere())
	does := map[string]func(ctx context.Context) error{
		"an app": func(ctx context.Context) error {
			s := tv.connect()
			defer s.Close()
			return s.Launch(ctx, s.app("com.netflix.ninja"), nil)
		},
		"a video": func(ctx context.Context) error { return tv.d.PlayYouTube(ctx, "dQw4w9WgXcQ", nil) },
	}
	for name, do := range does {
		if err := do(t.Context()); !errors.Is(err, wol.ErrUnasked) {
			t.Errorf("%s: %v", name, err)
		}
		if s := tv.State(); s.Power != "Asleep" || len(s.Keys)+len(s.Launches) > 0 {
			t.Errorf("%s: it's %s, by %v, with %v", name, s.Power, s.Keys, s.Launches)
		}
	}
	for name, do := range does {
		tv.set(map[string]any{"power": "Dreaming", "clear": true})
		if err := do(t.Context()); err != nil {
			t.Errorf("%s, in the screensaver: %v", name, err)
		}
		if s := tv.State(); s.Power != "Awake" || len(s.Launches) != 1 {
			t.Errorf("%s, in the screensaver: it's %s, with %v", name, s.Power, s.Launches)
		}
	}
	tv.set(map[string]any{"power": "Asleep"})
	if _, err := tv.d.Wake(wol.Asked(t.Context())); err != nil || tv.State().Power != "Awake" {
		t.Errorf("on: %v; it's %s", err, tv.State().Power)
	}
}

// Why no wake packet was sent is what Rimokon says: that discovery is off, say, or that the TV is away from home.
func TestNoWakePacket(t *testing.T) {
	d := New(device.Config{Kind: kind, Name: "den", Host: "192.0.2.1", Fields: map[string]string{"mac": itsMAC}}).(*Driver)
	silent := errors.New("silent")
	t.Setenv("RIMOKON_TEST_NO_WOL", "") // (discovery is off in these tests, so none goes out)
	t.Setenv(route.Selected, "192.0.2.1")
	noMAC := New(device.Config{Kind: kind, Name: "den", Host: "192.0.2.1"}).(*Driver)
	for name, d := range map[string]*Driver{"a MAC address saved": d, "none": noMAC} { // the way out is the same: none goes from here
		if said, err := d.wakePacket(t.Context(), silent); !errors.Is(err, route.ErrWake) {
			t.Errorf("away from home, %s: %q, %v", name, said, err)
		}
	}
	t.Setenv(route.Selected, "")
	if said, err := noMAC.wakePacket(t.Context(), silent); err != silent {
		t.Errorf("no MAC address: %q, %v", said, err)
	}
	if said, err := d.wakePacket(t.Context(), silent); !errors.Is(err, wol.ErrSuppressed) || err.Error() != wol.ErrSuppressed.Error() {
		t.Errorf("discovery off: %q, %v", said, err)
	}
	defer discover.NobodyThere()()
	if said, err := d.wakePacket(t.Context(), silent); !errors.Is(err, wol.ErrUnasked) {
		t.Errorf("nobody there: %q, %v", said, err)
	}
}

// ---------- which one it is ----------

// The simulated TV's MAC address, and another.
const itsMAC, anotherMAC = "02:00:00:00:00:0f", "02:00:00:00:00:1f"

// Which Fire TVs can be told apart: one with a MAC address saved, and a port that can be used.
func TestKnownFireTV(t *testing.T) {
	for name, c := range map[string]struct {
		fields map[string]string
		known  bool
	}{
		"no MAC address saved": {nil, false},
		"saved":                {map[string]string{"mac": itsMAC}, true},
		"not a MAC address":    {map[string]string{"mac": "00:00:00:00:00:00"}, false},
		"not a port":           {map[string]string{"mac": itsMAC, "api_port": "x"}, false},
	} {
		d := New(device.Config{Kind: kind, Name: "den", Host: "192.0.2.1", Fields: c.fields}).(*Driver)
		if (d.known != nil) != c.known {
			t.Errorf("%s: known %v", name, d.known != nil)
		}
		if c.known {
			continue
		}
		if same, told := d.Is(t.Context(), "127.0.0.1"); same || told {
			t.Errorf("%s: the same %v, told %v", name, same, told)
		}
		if same, told := d.SameCard("127.0.0.1"); same || told {
			t.Errorf("%s: the same card %v, told %v", name, same, told)
		}
	}
}

// Another Fire TV at the address is asked its MAC address and nothing else, and no key is pressed there. One that hasn't
// allowed this computer doesn't ask about it at its screen.
func TestAnotherFireTVIsOnlyAskedWhoItIs(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the neighbour table of a made-up network is Linux's here")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ip"), []byte("#!/bin/sh\necho \"$3 dev lan0 lladdr "+itsMAC+" REACHABLE\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	follow.OnLoopback(t)
	for open, lines := range map[bool][]string{true: {"ip addr show"}, false: {}} {
		tv := newTV(t, map[string]any{"no_prompt": open}, map[string]string{"mac": anotherMAC})
		err := tv.d.with(t.Context(), func(s *session) error { return s.Key(t.Context(), "HOME") })
		if !errors.Is(err, follow.ErrAnother) {
			t.Errorf("no prompt %t: %v", open, err)
		}
		if s := tv.State(); !slices.Equal(s.Lines, lines) || len(s.Keys) > 0 || s.Prompts > 0 {
			t.Errorf("no prompt %t: it was asked %q, and it asked at its screen %d times", open, s.Lines, s.Prompts)
		}
		if same, told := tv.d.Is(t.Context(), tv.Host()); same || !told {
			t.Errorf("no prompt %t: the same %t, told %t", open, same, told)
		}
	}
}

// The saved one is known by what it says itself, and its settings get that MAC address once.
func TestItsOwnMACAddress(t *testing.T) {
	follow.OnLoopback(t)
	tv := newTV(t, map[string]any{"no_prompt": true}, map[string]string{"mac": strings.ToUpper(itsMAC)})
	if same, told := tv.d.Is(t.Context(), tv.Host()); !same || !told {
		t.Errorf("the same %t, told %t", same, told)
	}
	if got := tv.d.Identity(t.Context()); got != itsMAC {
		t.Errorf("it says %q", got)
	}
}

// A guest's TV is only ever used at its address (device.Config.Pinned): nothing is searched for.
func TestAPinnedFireTVIsntLookedFor(t *testing.T) {
	t.Setenv("RIMOKON_NO_DISCOVERY", "0")
	for _, pinned := range []bool{false, true} {
		d := New(device.Config{Kind: kind, Name: "den", Host: "192.0.2.1", Fields: map[string]string{"mac": itsMAC}, Pinned: pinned}).(*Driver)
		searches := 0
		d.known.Knock = func(context.Context, string) bool { return false }
		d.known.Again = func(context.Context, func(context.Context, string) bool) string { searches++; return "" }
		if h, err := d.Host(t.Context()); h != "192.0.2.1" || err != nil || (searches == 0) != pinned {
			t.Errorf("pinned %v: %q, %v, %d searches", pinned, h, err, searches)
		}
	}
}

// Settings that can't be right are said to be, before anything connects.
func TestSettingsThatCantBe(t *testing.T) {
	for name, c := range map[string]device.Config{
		"no address":      {},
		"a link":          {Host: "http://192.0.2.1/"},
		"no port":         {Host: "192.0.2.1", Fields: map[string]string{"api_port": "0"}},
		"too high a port": {Host: "192.0.2.1", Fields: map[string]string{"api_port": "70000"}},
		"a word":          {Host: "192.0.2.1", Fields: map[string]string{"api_port": "adb"}},
	} {
		c.Kind, c.Name = kind, "den"
		if _, err := New(c).Connect(t.Context(), device.PairIfNeeded); err == nil || errors.Is(err, device.ErrUnreachable) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The MAC address is that of the interface with the address reached. The loopback has none, and what it has an address for
// too is on another one.
func TestTheMACAddressOfAnInterface(t *testing.T) {
	const said = "1: lo: <UP>\n    link/loopback 00:00:00:00:00:00 brd 00:00:00:00:00:00\n    inet 127.0.0.1/8 scope host lo\n" +
		"2: eth0: <UP>\n    link/ether 02:00:00:00:00:e0 brd ff:ff:ff:ff:ff:ff\n    inet 192.0.2.7/24 scope global eth0\n" +
		"3: wlan0: <UP>\n    link/ether 02:00:00:00:00:0f brd ff:ff:ff:ff:ff:ff\n    inet 192.0.2.8/24 scope global wlan0\n    inet 127.0.0.1/24 scope global wlan0\n"
	for host, want := range map[string]string{"192.0.2.7": "02:00:00:00:00:e0", "192.0.2.8": itsMAC, "127.0.0.1": itsMAC, "192.0.2.9": "", "tv.example": ""} {
		if got := macWith(said, host); got != want {
			t.Errorf("%s: %q, and not %q", host, got, want)
		}
	}
}
