package androidtv

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/drivers/androidtv/remotev2"
	"github.com/eyadsibai/rimokon/core/internal/shared/androidshell"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
)

// A text is what a pipe writes, read as it comes.
type text struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (x *text) Write(b []byte) (int, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.b.Write(b)
}

func (x *text) String() string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.b.String()
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Errorf("never: %s", what)
			return
		}
	}
}

// A piping is a pipe running: in to write its commands to, out and errs what it says.
type piping struct {
	t         *testing.T
	in        *io.PipeWriter
	out, errs text
	s         *session
	done      chan error
}

func pipeTo(t *testing.T, d *Driver) *piping {
	t.Helper()
	return pipeUntil(t, bg, d)
}

// pipeUntil is pipeTo, ended by ctx too.
func pipeUntil(t *testing.T, ctx context.Context, d *Driver) *piping {
	t.Helper()
	p := &piping{t: t, done: make(chan error, 1)}
	d.PromptTo(&p.errs)
	p.s = open(t, d)
	r, w := io.Pipe()
	p.in = w
	lines, stop := keypress.New(func(cmd string) { t.Errorf("%s: dropped", cmd) }).Lines(r)
	go func() { p.done <- p.s.Pipe(ctx, lines, &p.out) }()
	t.Cleanup(func() { w.Close(); stop(); p.s.Close() })
	return p
}

func (p *piping) send(lines ...string) {
	for _, l := range lines {
		io.WriteString(p.in, l+"\n")
	}
}

func (p *piping) ends() error {
	p.t.Helper()
	select {
	case err := <-p.done:
		return err
	case <-time.After(10 * time.Second):
		p.t.Fatal("the pipe never ended")
		return nil
	}
}

const readyLine = `{"ready": true, "keyboard": true, "pad": "dpad", "hold_keys": ["UP", "DOWN", "LEFT", "RIGHT", "ENTER", "HOME", "BACK"]}` + "\n"

func TestPipe(t *testing.T) {
	sim, d := aTV(t, nil)
	p := pipeTo(t, d)
	hello := readyLine + `{"power": "Active"}` + "\n" + `{"app": "com.google.android.tvlauncher", "grid": ""}` + "\n"
	eventually(t, "what it says first", func() bool { return p.out.String() == hello })
	p.send("key up", "text hi", "enter", "del 2", "del", "del -3", "click", "key", "text", "nonsense", "wake", "seek 5")
	p.send("key bogus", "move 1", "move 1 2 3", "move x 1", "move 1 y", "move nan 1", "scroll", "scroll x", "del x", "del 99999999999999999999", "key h\xffome", "scroll 1")
	want := codes(t, "DPAD_UP", "ENTER", "DEL", "DEL", "DEL", "DEL", "ENTER", "HOME", "DPAD_DOWN")
	want[1], want[6] = codes(t, "DPAD_CENTER")[0], codes(t, "DPAD_CENTER")[0]
	eventually(t, "the keys", func() bool { return len(pressed(sim)) >= len(want) })
	if k := pressed(sim); !reflect.DeepEqual(k, want) {
		t.Errorf("pressed %v, want %v", k, want)
	}
	if e := edits(sim); !reflect.DeepEqual(e, []string{"hi"}) {
		t.Errorf("typed %v", e)
	}
	set(t, sim, map[string]any{"app": "com.x.é"})
	set(t, sim, map[string]any{"power": "standby"})
	eventually(t, "the changes", func() bool {
		return p.out.String() == hello+`{"app": "com.x.\u00e9", "grid": ""}`+"\n"+`{"power": "Standby"}`+"\n"
	})
	// wake: POWER once, though the TV hasn't said it's on yet
	n := len(pressed(sim))
	p.in.Write([]byte("wake\nwake\nscroll 9"))
	p.in.Close() // its last line has no end, and what's queued then is dropped
	if err := p.ends(); err != nil {
		t.Error(err)
	}
	// The keys are sent by now, but the TV may not have read them. A key after them on the same
	// connection, which is still open, comes last
	last := codes(t, "INFO")[0]
	if err := p.s.press(context.Background(), "KEYCODE_INFO"); err != nil {
		t.Error(err)
	}
	eventually(t, "the wake, then the last key", func() bool { return slices.Contains(pressed(sim)[n:], last) })
	if k := pressed(sim)[n:]; len(k) == 0 || k[0] != codes(t, "POWER")[0] || len(k) > 1 && k[1] == k[0] {
		t.Errorf("woken with %v", k)
	}
	if got := p.errs.String(); got != `rimokon: pipe: key: unknown key 'bogus'
rimokon: pipe: move: not enough values to unpack (expected 2, got 1)
rimokon: pipe: move: too many values to unpack (expected 2)
rimokon: pipe: move: could not convert string to float: 'x'
rimokon: pipe: move: could not convert string to float: 'y'
rimokon: pipe: scroll: could not convert string to float: ''
rimokon: pipe: scroll: could not convert string to float: 'x'
rimokon: pipe: del: invalid literal for int() with base 10: 'x'
rimokon: pipe: del: that's too many
` {
		t.Errorf("said %s", got)
	}
}

// Arrows from the pad go out paced, from a short queue, before the click after them.
func TestPipePad(t *testing.T) {
	sim, d := aTV(t, nil)
	p := pipeTo(t, d)
	p.send("move 900 0", "click")
	eventually(t, "the click", func() bool {
		k := pressed(sim)
		return len(k) > 0 && k[len(k)-1] == codes(t, "DPAD_CENTER")[0]
	})
	keys := sim.State().Keys
	if n := len(keys) - 1; n < androidshell.PadBacklog || n > androidshell.PadBacklog+1 {
		t.Errorf("%d arrows", n)
	}
	if gap := keys[1].At - keys[0].At; gap < androidshell.ArrowGap.Seconds()*0.8 {
		t.Errorf("arrows %vs apart", gap)
	}
}

// A click ends the movement before it: what was left of a swipe isn't added to the next.
func TestPipeClickEndsAMove(t *testing.T) {
	sim, d := aTV(t, nil)
	p := pipeTo(t, d)
	most := fmt.Sprintf("move %g 0", androidshell.PadStep*0.7) // two of them are an arrow
	p.send(most, "click", most, "click")
	eventually(t, "the clicks", func() bool { return len(pressed(sim)) >= 2 })
	p.send("key UP") // (after anything the clicks had waiting)
	ok := codes(t, "DPAD_CENTER", "DPAD_CENTER", "DPAD_UP")
	eventually(t, "the key after them", func() bool { k := pressed(sim); return len(k) > 0 && k[len(k)-1] == ok[2] })
	if got := pressed(sim); !reflect.DeepEqual(got, ok) {
		t.Errorf("pressed %v, not %v", got, ok)
	}
}

// logged is rimokon's log (a new one for each aTV).
func logged() string {
	b, _ := os.ReadFile(filepath.Join(config.StateDir(), "rimokon.log"))
	return string(b)
}

// A move that isn't a number doesn't stall the pad.
func TestPipePadAfterNonsense(t *testing.T) {
	sim, d := aTV(t, nil)
	p := pipeTo(t, d)
	for _, bad := range []string{"move nan 0", "move inf 0"} {
		n := len(pressed(sim))
		p.send(bad, "move -200 0", "click")
		eventually(t, "arrows after "+bad, func() bool {
			k := pressed(sim)[n:]
			return len(k) > 1 && k[0] == codes(t, "DPAD_LEFT")[0] && k[len(k)-1] == codes(t, "DPAD_CENTER")[0]
		})
	}
}

func TestPipeEnds(t *testing.T) {
	// the TV goes away: said, and it ends
	sim, d := aTV(t, nil)
	p := pipeTo(t, d)
	eventually(t, "ready", func() bool { return strings.Contains(p.out.String(), "power") })
	sim.Close()
	says(t, p.ends(), device.ErrUnreachable, "the connection to the TV closed")
	if got := logged(); !strings.Contains(got, "androidtv pipe: ended by a failure after ") {
		t.Errorf("logged %q", got)
	}
	_, d = aTV(t, nil)
	p = pipeTo(t, d)
	p.in.Close()
	if err, got := p.ends(), logged(); err != nil || !strings.Contains(got, "androidtv pipe: closed after ") {
		t.Errorf("%v, logged %q", err, got)
	}
	// in the middle of a long delete too
	sim, d = aTV(t, nil)
	p = pipeTo(t, d)
	p.send("del 1000000000")
	eventually(t, "a few", func() bool { return len(pressed(sim)) > 2 })
	sim.Close()
	says(t, p.ends(), device.ErrUnreachable, "the connection to the TV closed; what you typed last wasn't sent")
	if got := p.errs.String(); got != "" { // rimokon says how it ended
		t.Errorf("said %q", got)
	}
	// closed while adb is still trying: nothing said about that
	a := withAdb(t, nil)
	a.set(map[string][]adbSays{"*": {{Wait: 5 * time.Second}}})
	_, d = aTV(t, map[string]string{"adb": "1"})
	p = pipeTo(t, d)
	eventually(t, "adb", func() bool { return len(a.calls()) > 0 })
	p.in.Close()
	if err := p.ends(); err != nil || p.errs.String() != "" {
		t.Errorf("%v, said %q", err, p.errs.String())
	}
	// the caller stops it
	_, d = aTV(t, nil)
	s := open(t, d)
	defer s.Close()
	ctx, cancel := context.WithCancel(bg)
	cancel()
	if err := s.Pipe(ctx, make(chan keypress.Line), io.Discard); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
	if s.ev.on != nil || s.ev.live {
		t.Error("the pipe still listens")
	}
}

// What a TV reports as an error is said as it comes.
func TestPipeSaysErrorsAsTheyCome(t *testing.T) {
	sim, d := aTV(t, nil)
	set(t, sim, map[string]any{"refuse_text": true})
	p := pipeTo(t, d)
	p.send("text secret")
	eventually(t, "the error", func() bool { return p.errs.String() != "" })
	if got := p.errs.String(); got != "rimokon: the TV reported an error (it refused remote_ime_batch_edit)\n" {
		t.Errorf("said %q", got)
	}
}

func TestPipePlaying(t *testing.T) {
	a := withAdb(t, nil)
	playTick = 20 * time.Millisecond
	_, d := aTV(t, map[string]string{"adb": "1"})
	serial := d.host + ":5555"
	script, ff := "-s "+serial+" shell "+androidshell.PlayingLine, "-s "+serial+" shell cmd media_session dispatch fast-forward"
	devices := []adbSays{{Out: serial + "\tdevice\n"}}
	a.set(map[string][]adbSays{"devices": devices, script: {{}, {}, film(100)}})
	p := pipeTo(t, d)
	plays := func(pos string) string {
		return `{"playing": {"app": "Film", "package": "a.film", "id": "", "title": "A Film", "channel": "", "state": "paused", "position": ` + pos + `, "duration": 0}}`
	}
	count := func(s string) func() bool { return func() bool { return strings.Count(p.out.String(), s) == 1 } }
	eventually(t, "nothing, said once", count(`{"playing": null}`))
	eventually(t, "the film", count(plays("100")))
	landed := film(130)
	landed.After = true
	// a seek: steps there, and says where it is at once
	a.set(map[string][]adbSays{"devices": devices, script: {film(100), landed}, ff: {{Jumps: true}}})
	p.send("seek 130.9", "seek x")
	eventually(t, "the seek", count(plays("130")))
	if !strings.Contains(strings.Join(a.calls(), "\n"), ff) {
		t.Errorf("adb ran %v", a.calls())
	}
	// failures: said once, at the third
	a.set(map[string][]adbSays{"*": {{Err: "error: closed", Code: 1}}})
	eventually(t, "the failure", func() bool { return strings.Contains(p.errs.String(), "what's playing: ") })
	time.Sleep(30 * playTick)
	p.send("seek 5")
	eventually(t, "the seek's failure", func() bool {
		return strings.Contains(p.errs.String(), "pipe: seek: the TV") || strings.Contains(p.errs.String(), "\nrimokon: pipe: seek: ")
	})
	p.in.Close()
	if err := p.ends(); err != nil {
		t.Error(err)
	}
	if got := p.errs.String(); strings.Count(got, "what's playing: ") != 1 || !strings.Contains(got, "seek: could not convert string to float: 'x'\n") {
		t.Errorf("said %s", got)
	}
}

func TestPipeWithNoAdbAnswer(t *testing.T) {
	withAdb(t, nil)
	sim, d := aTV(t, map[string]string{"adb": "1"})
	p := pipeTo(t, d)
	p.send("key up", "seek 5")
	eventually(t, "the key", func() bool { return len(pressed(sim)) == 1 })
	eventually(t, "why there's no playbar", func() bool {
		return p.errs.String() == "rimokon: pipe: network debugging is set up but adb can't reach the TV; no playbar (see: rimokon -t living tv adb status)\n"
	})
	p.in.Close()
	if err := p.ends(); err != nil || strings.Contains(p.out.String(), "playing") {
		t.Errorf("%v, %s", err, p.out.String())
	}
}

// An error that names no request Rimokon knows is said without one.
func TestAnErrorWithNoName(t *testing.T) {
	_, d := aTV(t, nil)
	var said text
	d.PromptTo(&said)
	s := open(t, d)
	s.event(remotev2.Event{Kind: remotev2.EventError})
	s.event(remotev2.Event{Kind: remotev2.EventApp, App: "x"}) // (no pipe to tell)
	if said.String() != "" {                                   // a command says them as it ends
		t.Errorf("said early: %q", said.String())
	}
	s.Close()
	if said.String() != "rimokon: the TV reported an error\n" {
		t.Errorf("said %q", said.String())
	}
}

// Only what changed is said; and it's awake again before POWER may be sent once more.
func TestPipeSaysOnlyChanges(t *testing.T) {
	var out text
	p := &pipe{s: &session{d: &Driver{}}, out: &out, woke: time.Now()}
	for _, e := range []remotev2.Event{{Kind: remotev2.EventPower}, {Kind: remotev2.EventPower}, {Kind: remotev2.EventApp, App: "a"},
		{Kind: remotev2.EventApp, App: "a"}, {Kind: remotev2.EventApp}, {Kind: remotev2.EventPower, On: true}} {
		p.event(e)
	}
	if got := out.String(); got != "{\"power\": \"Standby\"}\n{\"app\": \"a\", \"grid\": \"\"}\n{\"power\": \"Active\"}\n" || !p.woke.IsZero() {
		t.Errorf("said %s, woken %v", got, p.woke)
	}
	p.say("nobody to tell %d", 1)
	var said text
	p.s.d.stderr = &said
	p.say("seek: %s", "the TV says \x1b[2J50%d") // its words, without what a terminal would obey
	if got := said.String(); got != "rimokon: pipe: seek: the TV says [2J50%d\n" {
		t.Errorf("said %q", got)
	}
}

// A link the TV refuses after the launch was done waiting is said at the end, by its field.
func TestALinkRefusedLate(t *testing.T) {
	_, d := aTV(t, nil)
	var said text
	d.PromptTo(&said)
	s := open(t, d)
	s.event(remotev2.Event{Kind: remotev2.EventError, Refused: []string{"remote_app_link_launch_request"}})
	s.Close()
	if said.String() != "rimokon: the TV reported an error (it refused remote_app_link_launch_request)\n" {
		t.Errorf("said %q", said.String())
	}
}

// pressesTo are a terminal remote's presses, whose dropped ones are said to out.
func pressesTo(out io.Writer) *keypress.Presses {
	return keypress.New(func(string) { fmt.Fprintln(out, keypress.ErrLate) })
}
