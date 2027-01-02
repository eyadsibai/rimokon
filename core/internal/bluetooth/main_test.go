package bluetooth

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/screen"
	"github.com/eyadsibai/rimokon/core/internal/shared/dbus"
	"github.com/eyadsibai/rimokon/core/internal/shared/dbus/dbustest"
	"github.com/eyadsibai/rimokon/core/internal/sim/bluez"
	"github.com/eyadsibai/rimokon/core/internal/sim/logind"
	"github.com/eyadsibai/rimokon/core/internal/sim/soundserver"
	"github.com/eyadsibai/rimokon/core/internal/testguard"
)

// SAFETY. The computer that the tests run on may have Bluetooth and sound of its own: nothing here may
// reach them. Each test has a bus of its own, and a sound server in its own process.
func TestMain(m *testing.M) {
	for _, v := range []string{"DBUS_SYSTEM_BUS_ADDRESS", "DBUS_SESSION_BUS_ADDRESS"} {
		os.Setenv(v, "unix:path=/nowhere/bus")
	}
	testguard.Main(m)
}

// sounds is a stand-in sound server as the package asks it, without the pactl between them.
type sounds struct{ *soundserver.Server }

func (s sounds) run(args ...string) (string, error) {
	a := s.Run(args...)
	if a.Code != 0 {
		return "", errorf(a.Err)
	}
	return a.Out, nil
}

type errorf string

func (e errorf) Error() string { return string(e) }

func (s sounds) rows(what string) (rows [][]string, err error) {
	out, err := s.run("list", "short", what)
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if f := strings.Fields(l); len(f) > 1 {
			rows = append(rows, f)
		}
	}
	return rows, err
}

func (s sounds) Up(context.Context) (bool, error) { _, err := s.run("info"); return err == nil, nil }
func (s sounds) DefaultSink(context.Context) (string, error) {
	out, err := s.run("get-default-sink")
	return strings.TrimSpace(out), err
}
func (s sounds) Sinks(context.Context) (all []screen.Sink, err error) {
	rows, err := s.rows("sinks")
	for _, f := range rows {
		all = append(all, screen.Sink{Index: f[0], Name: f[1]})
	}
	return all, err
}
func (s sounds) Streams(context.Context) (all []screen.Stream, err error) {
	rows, err := s.rows("sink-inputs")
	for _, f := range rows {
		all = append(all, screen.Stream{ID: f[0], Sink: f[1]})
	}
	return all, err
}
func (s sounds) SetDefault(_ context.Context, sink string) error {
	_, err := s.run("set-default-sink", sink)
	return err
}
func (s sounds) Move(_ context.Context, stream, sink string) error {
	_, err := s.run("move-sink-input", stream, sink)
	return err
}
func (s sounds) Volume(_ context.Context, sink string) (int, error) {
	if _, err := s.run("get-sink-volume", sink); err != nil {
		return 0, err
	}
	o, _ := s.Output(sink)
	return o.Volume, nil
}
func (s sounds) SetVolume(_ context.Context, sink string, percent int) error {
	_, err := s.run("set-sink-volume", sink, strconv.Itoa(percent)+"%")
	return err
}
func (s sounds) Muted(_ context.Context, sink string) (bool, error) {
	out, err := s.run("get-sink-mute", sink)
	return strings.Contains(out, "yes"), err
}
func (s sounds) Mute(_ context.Context, sink string, on bool) error {
	_, err := s.run("set-sink-mute", sink, map[bool]string{true: "1", false: "0"}[on])
	return err
}

// world is a computer with Bluetooth and sound, and the devices around it.
type world struct {
	t     *testing.T
	bus   *dbustest.Bus
	blue  *bluez.Sim
	sound *soundserver.Server
	file  string
	pace  pace

	mu     sync.Mutex
	states []State
	news   chan struct{}
}

// speaker is one that waits to be paired with.
const speaker = "5C:FB:7C:00:00:01"

func aSpeaker() bluez.Device {
	return bluez.Device{Address: speaker, Name: "JBL Go 3", Class: bluez.Speaker}
}

// patient is quick where it only looks, and waits long for what has to come: the computer that the tests run on
// may be busy. A test of what doesn't come shortens that one wait.
var patient = pace{look: 10 * time.Millisecond, wake: long, again: 10 * time.Millisecond, woken: 20 * time.Millisecond,
	search: long, twins: 50 * time.Millisecond, pair: long, connect: long,
	output: long, settle: 10 * time.Millisecond, first: 50 * time.Millisecond, watch: 50 * time.Millisecond, back: long, sound: long}

const long, short = 20 * time.Second, 300 * time.Millisecond

func newWorld(t *testing.T, opts bluez.Options) *world {
	t.Helper()
	dir, err := os.MkdirTemp("", "blue") // short: a socket's path has a limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	w := &world{t: t, sound: soundserver.New(), file: filepath.Join(dir, "state", "bluetooth.json"), pace: patient, news: make(chan struct{}, 1)}
	w.bus = dbustest.Start(t, filepath.Join(dir, "bus"), os.Getenv("RIMOKON_CONTRACT_STRICT") != "")
	t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", w.bus.Address)
	t.Setenv("PATH", dir) // none of the computer's programs, above all not systemd-inhibit
	opts.Sound = w.sound
	if w.blue, err = bluez.Start(w.bus.Address, opts); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.blue.Close)
	return w
}

// start starts a route, which ends with the test at the latest.
func (w *world) start(plan Plan) *Route {
	r := start(plan, sounds{w.sound}, w.file, func(s State) {
		w.mu.Lock()
		w.states = append(w.states, s)
		w.mu.Unlock()
		select {
		case w.news <- struct{}{}:
		default:
		}
	}, w.pace)
	w.t.Cleanup(func() { r.End(); <-r.Done() })
	return r
}

// until waits for a state, from those since the last one that it was asked for.
func (w *world) until(what string, is func(State) bool) State {
	w.t.Helper()
	late := time.After(2 * long)
	var seen []State
	for {
		w.mu.Lock()
		for i, s := range w.states {
			if is(s) {
				w.states = w.states[i+1:]
				w.mu.Unlock()
				return s
			}
		}
		seen = append([]State{}, w.states...)
		w.mu.Unlock()
		select {
		case <-w.news:
		case <-late:
			w.t.Fatalf("not %s; the states were %+v, and Bluetooth was asked %q", what, seen, w.blue.Log())
		}
	}
}

func (w *world) step(s Step) State {
	w.t.Helper()
	return w.until(string(s), func(x State) bool { return x.Step == s })
}

// ends waits for the end, and is its error's text, "" for none.
func (w *world) ends(r *Route) string {
	w.t.Helper()
	s := w.step(Ended)
	<-r.Done()
	if s.Err == nil {
		return ""
	}
	return s.Err.Error()
}

// plays starts a route and waits until it plays.
func (w *world) plays(plan Plan) *Route {
	w.t.Helper()
	r := w.start(plan)
	s := w.until("playing", func(s State) bool { return s.Step == Playing || s.Step == Ended })
	if s.Step == Ended {
		w.t.Fatalf("it ended: %v; Bluetooth was asked %q", s.Err, w.blue.Log())
	}
	return r
}

// asItWas fails unless this computer's sound is as the sound server starts, and nothing of Rimokon's left.
func (w *world) asItWas() {
	w.t.Helper()
	s := w.sound.State()
	if s.Default != soundserver.Speakers || s.Streams[soundserver.Player] != soundserver.Speakers {
		w.t.Errorf("the default output is %s, and the player is on %s", s.Default, s.Streams[soundserver.Player])
	}
	if o, _ := w.sound.Output(soundserver.Speakers); o.Volume != 60 || o.Muted {
		w.t.Errorf("the output from before is %+v", o)
	}
	if len(s.Paused) > 0 {
		w.t.Errorf("the player was paused")
	}
	if w.blue.Agents() > 0 || w.blue.Searching() {
		w.t.Errorf("agents left: %d, searching: %v", w.blue.Agents(), w.blue.Searching())
	}
	if _, left := Left(w.file); left {
		w.t.Error("the note is left")
	}
}

// await waits until something is so.
func (w *world) await(what string, so func() bool) {
	w.t.Helper()
	for end := time.Now().Add(2 * long); !so(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			w.t.Fatalf("no %s; Bluetooth was asked %q", what, w.blue.Log())
		}
	}
}

// sleeps has logind say that the computer is about to sleep.
func (w *world) sleeps() {
	w.t.Helper()
	l, err := logind.Start(w.bus.Address)
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(l.Close)
	if err := l.Sleep(func() {}); err != nil {
		w.t.Fatal(err)
	}
}

// A directed signal reaches the connection even when it fails the match rule.
// The service can also arrive after the sound starts or change hands meanwhile.
func TestOnlyTheCurrentLoginManagerAnnouncesSleep(t *testing.T) {
	w := newWorld(t, bluez.Options{})
	connect := func() *dbus.Conn {
		c, err := dbus.Dial(w.bus.Address)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	bus, first, next := connect(), connect(), connect()
	seen := make(chan bool, 1)
	slept := false
	r := &radio{bus: bus, slept: func() { slept = true }}
	bus.Handle(func(m *dbus.Message) {
		if m.Member == "PrepareForSleep" {
			slept = false
			r.handle(m)
			seen <- slept
		}
	})
	r.sleeps(t.Context())
	ask := func(c *dbus.Conn, want bool) {
		t.Helper()
		_, err := c.Send(&dbus.Message{Type: dbus.TypeSignal, Destination: bus.Name(), Path: loginPath,
			Interface: loginService + ".Manager", Member: "PrepareForSleep", Signature: "b", Body: []any{true}})
		if err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-seen:
			if got != want {
				t.Errorf("sleep from %s: acted %t, want %t", c.Name(), got, want)
			}
		case <-time.After(callWait):
			t.Fatal("no answer about the sleep signal")
		}
	}
	own := func(c *dbus.Conn) {
		t.Helper()
		if _, err := c.RequestName(t.Context(), loginService, dbus.NameDoNotQueue); err != nil {
			t.Fatal(err)
		}
	}
	ask(first, false)
	own(first)
	ask(next, false)
	ask(first, true)
	if err := first.ReleaseName(t.Context(), loginService); err != nil {
		t.Fatal(err)
	}
	own(next)
	ask(first, false)
	ask(next, true)
}
