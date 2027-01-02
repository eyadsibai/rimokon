package androidtv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/drivers/androidtv/remotev2"
	"github.com/eyadsibai/rimokon/core/internal/shared/androidshell"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// rimokon pipe: one connection driven from stdin, for the bar's remote. Commands in, one a
// line:
//
//	key NAME · hold NAME · release NAME · text STR · enter · del [N] · wake · move DX DY · click · scroll N · seek SECS
//
// and JSON lines out: ready with keyboard, pad and hold_keys first, then
// {"power": ...} and {"app": ..., "grid": ""} as they change, and with network debugging
// {"playing": {...}|null}, each second something plays.
//
// Where the TV listens, hold_keys has VOICE too: what's said here goes to the TV while that's held. {"talk":
// "listening"} says that the TV listens, and {"talk": "over"} that it stopped while the key is still down. {"talk":
// "tapped"} is that it was let go too soon for a word.

// wakeGuard is how long a wake counts as on its way: POWER toggles, and the TV says it's on
// only a while later, so a second wake before that would put it back to sleep.
const wakeGuard = 10 * time.Second

// pipe is one run of rimokon pipe.
type pipe struct {
	s    *session
	mu   sync.Mutex // out, and what follows
	out  io.Writer
	said struct{ power, app string }
	woke time.Time // when POWER was last sent to wake the TV
}

// emit writes a JSON line, with p.mu held.
func (p *pipe) emit(o *jsonv.Object) { io.WriteString(p.out, jsonv.Dumps(o, true)+"\n") }

func (p *pipe) power(on bool) {
	now := "Standby"
	if on {
		now = "Active"
		p.woke = time.Time{}
	}
	if now != p.said.power {
		p.said.power = now
		p.emit(jsonv.NewObject().Set("power", now))
	}
}

func (p *pipe) app(app string) {
	if app != "" && app != p.said.app {
		p.said.app = app
		p.emit(jsonv.NewObject().Set("app", app).Set("grid", ""))
	}
}

// event is the TV saying something changed (the connection's reader goroutine).
func (p *pipe) event(e remotev2.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e.Kind == remotev2.EventPower {
		p.power(e.On)
	} else {
		p.app(e.App)
	}
}

// say is a line on stderr: what went wrong, the pipe going on.
func (p *pipe) say(format string, a ...any) {
	if w := p.s.d.stderr; w != nil {
		fmt.Fprintln(w, naming.Front(p.s.d.called, "pipe")+textfmt.PrintableLines(fmt.Sprintf(format, a...)))
	}
}

// Pipe runs the pipe (device.Piper). It owns the session's life: it listens to the TV,
// starts the pipe's background work (what plays, the pad's arrows), and when the commands,
// the TV or ctx end it, stops listening and waits for that work.
func (s *session) Pipe(ctx context.Context, in <-chan keypress.Line, out io.Writer) (err error) {
	s.audioSettings.WarnOnInvalidConfig(s.d.stderr, naming.Front("pipe"))
	start := time.Now()
	rimokonlog.LogSafe("rimokon", "INFO", "androidtv pipe: opened for the TV", "")
	defer func() {
		how := "closed"
		if err != nil {
			how = "ended by a failure"
		}
		rimokonlog.LogSafe("rimokon", "INFO", fmt.Sprintf("androidtv pipe: %s after %.0fs", how, time.Since(start).Seconds()), "")
	}()
	ctx, cancel := context.WithCancel(ctx)
	var tasks sync.WaitGroup
	defer tasks.Wait()
	defer cancel()

	p := &pipe{s: s, out: out}
	p.listen()
	defer s.unlisten()

	input := &pipeInput{p: p, tasks: &tasks, started: make(chan *androidshell.Watch, 1), arrows: androidshell.NewArrows(), talks: newTalks(ctx, s.d, &tasks)}
	defer func() { input.talks.close(err) }()
	// What plays, in the background: an adb that can't reach the TV takes seconds to give
	// up, and keys mustn't wait for that
	if s.d.adb() {
		inBackground(&tasks, func() { p.followPlaying(ctx, input.started) })
	}
	// An arrow that fails ends the connection, and so the pipe (s.r.Done)
	inBackground(&tasks, func() {
		input.arrows.Send(ctx, func(k string) {
			p := keypress.Now(ctx, "move")
			defer p.Done()
			s.press(p.In(ctx), k)
		})
	})

	err = input.run(ctx, in)
	// (not s.gone(): after a write that failed, the reader may not have ended yet)
	lost := errors.Is(err, device.ErrUnreachable) && ctx.Err() == nil && (input.typing || s.r.Link().TextLost() || keypress.TypedLeft(in))
	return keypress.Ended(err, lost)
}

// How often the pipe counts on what plays, and how long an answer about it may take.
var (
	playTick = androidshell.PlayTick
	playWait = 6 * time.Second
)

// followPlaying says what plays until ctx is done, once adb reaches the TV, and gives the
// watch to started, for seeks.
func (p *pipe) followPlaying(ctx context.Context, started chan<- *androidshell.Watch) {
	t, err := p.s.d.adbDevice(ctx, "what's playing", adbTimeout)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		p.say("network debugging is set up but adb can't reach the TV; no playbar (see: %s)", p.s.d.rimokon("tv adb status"))
		return
	}
	w := p.watch(t)
	started <- w
	w.Run(ctx)
}

func (p *pipe) watch(t *adbTV) *androidshell.Watch {
	return &androidshell.Watch{Ask: t.player(playWait).Playing, SeekTo: t.player(t.timeout).SeekTo, Tick: playTick,
		Mu: &p.mu, Emit: p.emit, Say: p.say, Front: func() string { return p.said.app }}
}

// listen says that the pipe is ready and how the TV is, and from then on what the TV says.
func (p *pipe) listen() {
	// The TV may say something while these go out: it waits its turn (p.mu)
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.s
	s.ev.mu.Lock()
	s.ev.on, s.ev.live = p.event, true
	s.ev.mu.Unlock()
	st := s.r.State()
	names := make([]any, len(holdKeys))
	for i, key := range holdKeys {
		names[i] = key
	}
	if s.canTalk() {
		names = append(names, voiceHold)
	}
	p.emit(jsonv.NewObject().Set("ready", true).Set("keyboard", true).Set("pad", "dpad").Set("hold_keys", names))
	p.power(st.On)
	p.app(st.App)
}

// talk says how talking to the TV goes: listening, over or tapped.
func (p *pipe) talk(how string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.emit(jsonv.NewObject().Set("talk", how))
}

// unlisten ends listen: what the TV says goes to no pipe.
func (s *session) unlisten() {
	s.ev.mu.Lock()
	defer s.ev.mu.Unlock()
	s.ev.on, s.ev.live = nil, false
}

func inBackground(tasks *sync.WaitGroup, f func()) {
	tasks.Add(1)
	go func() {
		defer tasks.Done()
		f()
	}()
}
