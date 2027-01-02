package firetv

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/androidshell"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// rimokon pipe: one connection driven from stdin, for the remotes. Commands come in, one a line:
//
//	key NAME · text STR · enter · del [N] · wake · move DX DY · click · scroll N · seek SECS
//
// and JSON lines go out: ready, with keyboard and pad, and then {"power": ...}, {"app": ..., "grid": ""} and
// {"playing": {...}|null} as they change.
//
// A Fire TV never says by itself what changes, so it's asked every few seconds, and at once after a key that turns it
// on or off. Keys can't be held: each press is a program that runs on the TV.

// pollWait is how long the TV may take to say how it is. One that takes longer is gone, and so the pipe ends.
// pollTick is how often what plays is counted on. They're variables for the tests.
var (
	pollWait = 10 * time.Second
	pollTick = androidshell.PlayTick
)

// pipe is one run of rimokon pipe.
type pipe struct {
	s     *session
	watch *androidshell.Watch
	look  chan struct{} // has the watch ask at once

	mu         sync.Mutex // out, and what follows
	out        io.Writer
	power, app string // as last said
}

// emit writes a JSON line, with p.mu held.
func (p *pipe) emit(o *jsonv.Object) { io.WriteString(p.out, jsonv.Dumps(o, true)+"\n") }

// say is a line on stderr: what went wrong, the pipe going on.
func (p *pipe) say(format string, a ...any) {
	p.s.d.say(textfmt.PrintableLines(naming.Front(p.s.d.cfg.Called, "pipe") + fmt.Sprintf(format, a...)))
}

// Pipe runs the pipe (device.Piper).
func (s *session) Pipe(ctx context.Context, in <-chan keypress.Line, out io.Writer) (err error) {
	s.WarnOnInvalidConfig(cmp.Or(s.d.tell, io.Discard), naming.Front("pipe"))
	start := time.Now()
	rimokonlog.LogSafe("rimokon", "INFO", "firetv pipe: opened for the TV", "")
	defer func() {
		how := "closed"
		if err != nil {
			how = "ended by a failure"
		}
		rimokonlog.LogSafe("rimokon", "INFO", fmt.Sprintf("firetv pipe: %s after %.0fs", how, time.Since(start).Seconds()), "")
	}()
	ctx, cancel := context.WithCancel(ctx)
	var tasks sync.WaitGroup
	defer tasks.Wait()
	defer cancel()

	p := &pipe{s: s, out: out, look: make(chan struct{}, 1)}
	p.watch = &androidshell.Watch{Ask: p.ask, SeekTo: s.player(s.tv()).SeekTo, Tick: pollTick, Mu: &p.mu, Emit: p.emit, Say: p.say, Look: p.look,
		Front: func() string { return p.app }}
	p.mu.Lock()
	p.emit(jsonv.NewObject().Set("ready", true).Set("keyboard", true).Set("pad", "dpad"))
	p.mu.Unlock()
	tasks.Add(1)
	go func() {
		defer tasks.Done()
		p.watch.Run(ctx)
	}()
	cmds := &commands{p: p, tasks: &tasks, lines: in}
	err = cmds.run(ctx)
	lost := errors.Is(err, device.ErrUnreachable) && ctx.Err() == nil && (cmds.typing || cmds.typedLeft() || s.conn.Link().TextLost())
	return keypress.Ended(err, lost)
}

// ask asks the TV how it is, says what changed, and gives what plays.
func (p *pipe) ask(ctx context.Context) (*device.Playing, error) {
	now, err := p.s.now(ctx, shellTV{p.s, pollWait})
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case errors.Is(err, device.ErrNoAnswer):
		rimokonlog.LogSafe("rimokon", "INFO", "firetv pipe: the TV doesn't answer any more", "")
		p.s.conn.Close()
		return nil, err
	case err != nil:
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if w := now.word(); w != p.power {
		p.power = w
		p.emit(jsonv.NewObject().Set("power", w))
	}
	if now.app != "" && now.app != p.app {
		p.app = now.app
		p.emit(jsonv.NewObject().Set("app", now.app).Set("grid", ""))
	}
	return now.playing, nil
}

// askNow has the watch ask at once.
func (p *pipe) askNow() {
	select {
	case p.look <- struct{}{}:
	default:
	}
}

// ---------- the commands ----------

// commands are the pipe's, done one after another: those that wait, and can go together, in one line to the TV.
type commands struct {
	p      *pipe
	tasks  *sync.WaitGroup // the pipe's background work, which a seek joins
	lines  <-chan keypress.Line
	next   *keypress.Line // read already, and not done yet
	pad    androidshell.Pad
	typing bool // the last lines typed, and failed
}

// run does the commands until they end (nil), ctx does, or the TV goes away.
func (c *commands) run(ctx context.Context) error {
	for {
		line, ok, err := c.take(ctx)
		if err != nil || !ok {
			return err
		}
		if err := c.do(ctx, line); err != nil {
			return err
		}
	}
}

// take waits for the next line: ok is false at their end.
func (c *commands) take(ctx context.Context) (line keypress.Line, ok bool, err error) {
	switch gone := c.p.s.gone(); {
	case ctx.Err() != nil: // stopped: not one more line, however many have come
		return line, false, ctx.Err()
	case gone != nil:
		return line, false, gone
	case c.next != nil:
		line, c.next = *c.next, nil
		return line, true, nil
	}
	select {
	case <-ctx.Done():
		return line, false, ctx.Err()
	case <-c.p.s.conn.Done():
		return line, false, c.p.s.gone()
	case line, ok = <-c.lines:
		return line, ok, nil
	}
}

// more is the next line, if it's there already and fits.
func (c *commands) more(fits func(cmd, rest string) bool) (line keypress.Line, ok bool) {
	if c.next != nil {
		return line, false
	}
	select {
	case line, ok = <-c.lines:
		if ok && !fits(words(line)) {
			c.next, ok = &line, false
		}
	default:
	}
	return line, ok
}

// typedLeft says whether any line that wasn't done types.
func (c *commands) typedLeft() bool {
	return c.next != nil && c.next.Typed() || keypress.TypedLeft(c.lines)
}

// words are a line's command, and what follows it.
func words(line keypress.Line) (cmd, rest string) {
	cmd, rest, _ = strings.Cut(strings.TrimRight(textfmt.DecodeIgnore([]byte(line.Text)), "\n"), " ")
	return cmd, rest
}

// do does a line, and those after it that go with it.
func (c *commands) do(ctx context.Context, line keypress.Line) error {
	switch cmd, rest := words(line); cmd {
	case "key", "click", "move", "scroll":
		return c.keys(ctx, line)
	case "text":
		if rest == "" {
			return c.done(ctx, cmd, nil, line)
		}
		return c.text(ctx, line)
	case "enter", "del":
		return c.edit(ctx, line)
	case "wake":
		_, err := c.p.s.wake(line.In(ctx))
		c.p.askNow()
		return c.done(ctx, cmd, err, line)
	case "seek":
		secs, err := androidshell.Whole(rest)
		if err == nil {
			c.p.watch.Seek(ctx, c.tasks, int(min(max(0, secs), 1e9)))
		}
		return c.done(ctx, cmd, err, line)
	case "hold": // the line before was the key's press already
		line.Answer(line.In(ctx), device.Unsupported("hold that remote key"))
		line.Done()
		return nil
	default:
		return c.done(ctx, cmd, nil, line)
	}
}

// done is the end of lines that were done in one go: it says what became of them. An error ends the pipe.
func (c *commands) done(ctx context.Context, cmd string, err error, lines ...keypress.Line) error {
	late := errors.Is(err, keypress.ErrLate)
	gone := c.p.s.gone()
	c.typing = false
	for _, line := range lines {
		line.Done()
		c.typing = c.typing || line.Typed() && err != nil
		late = late || errors.Is(err, device.ErrVolumePolicy) && line.Late()
		if ctx.Err() == nil { // else the pipe's end says it
			became := err
			if errors.Is(err, device.ErrUnreachable) || err != nil && gone != nil {
				became = keypress.ErrLost
			}
			line.Answer(line.In(ctx), became, c.p.s.conn.Link())
		}
	}
	switch {
	case err == nil || late: // (a late one was dropped, and that was said)
		return nil
	case gone != nil:
		return gone
	case errors.Is(err, device.ErrUnreachable):
		return err
	case ctx.Err() != nil:
		return ctx.Err()
	}
	c.p.say("%s: %v", cmd, err)
	return nil
}

// codes are the keys that a line presses: none for a movement that's too short for an arrow.
func (c *commands) codes(ctx context.Context, line keypress.Line) ([]int, error) {
	var names []string
	var err error
	switch cmd, rest := words(line); cmd {
	case "key":
		if rest == "" {
			return nil, nil
		}
		code, err := keyCode(rest)
		return []int{code}, err
	case "click":
		c.pad.Forget()
		names = []string{"ENTER"}
	case "scroll":
		var steps float64
		if steps, err = androidshell.Whole(rest); err == nil {
			names = androidshell.Scrolled(steps)
		}
	case "move":
		at, known := keypress.Made(line.In(ctx))
		if !known {
			at = time.Now()
		}
		names, err = c.pad.Line(at, rest)
		names = names[:min(len(names), androidshell.PadBacklog)] // a wild flick doesn't run away
	}
	var codes []int
	for _, name := range names {
		code, _ := keyCode(name)
		codes = append(codes, code)
	}
	return codes, err
}

// keys presses a line's keys, with those of the lines that came meanwhile.
func (c *commands) keys(ctx context.Context, line keypress.Line) error {
	var group []pressed[keypress.Line]
	all, swiped := 0, 0
	for ok := true; ok; {
		codes, err := c.codes(ctx, line)
		cmd, _ := words(line)
		if cmd == "move" || cmd == "scroll" { // a long swipe mustn't build up arrows ahead of the next click
			codes = codes[:min(len(codes), androidshell.PadBacklog-swiped)]
			swiped += len(codes)
		} else {
			swiped = 0
		}
		switch {
		case err != nil || len(codes) == 0: // the others don't wait for it
			if err := c.done(ctx, cmd, err, line); err != nil {
				return err
			}
		case !c.p.s.alone(ctx, codes[0]):
			group = append(group, pressed[keypress.Line]{line, codes})
			all += len(codes)
		case len(group) > 0:
			c.next = &line
			return c.press(ctx, group)
		default:
			return c.pressAlone(ctx, line, codes[0])
		}
		line, ok = c.more(func(cmd, _ string) bool {
			return all < mostTogether && (cmd == "key" || cmd == "click" || cmd == "move" || cmd == "scroll")
		})
	}
	return c.press(ctx, group)
}

// pressAlone presses a key that goes with no other.
func (c *commands) pressAlone(ctx context.Context, line keypress.Line, code int) error {
	err := c.p.s.press(line.In(ctx), code)
	if code != volumeUp && code != volumeDown && code != muteKey {
		c.p.askNow()
	}
	return c.done(ctx, "key", err, line)
}

// press presses the keys of these lines in one go.
func (c *commands) press(ctx context.Context, group []pressed[keypress.Line]) error {
	if len(group) == 0 {
		return nil
	}
	sent, late, err := together(ctx, c.p.s, group)
	for _, k := range sent {
		if slices.Contains(k.codes, homeKey) {
			c.p.askNow()
		}
	}
	if len(late) > 0 {
		if err := c.done(ctx, "key", keypress.ErrLate, lines(late)...); err != nil {
			return err
		}
	}
	return c.done(ctx, "key", err, lines(sent)...)
}

func lines(group []pressed[keypress.Line]) (lines []keypress.Line) {
	for _, k := range group {
		lines = append(lines, k.by)
	}
	return lines
}

// text types a line's text, with that of the lines that came meanwhile.
func (c *commands) text(ctx context.Context, line keypress.Line) error {
	_, text := words(line)
	group := []keypress.Line{line}
	for androidshell.Typeable(text) { // what can't be typed fails by itself
		next, ok := c.more(func(cmd, rest string) bool {
			return cmd == "text" && len(text)+len(rest) <= mostTyped && androidshell.Typeable(rest)
		})
		if !ok {
			break
		}
		_, rest := words(next)
		text += rest
		group = append(group, next)
	}
	return c.done(ctx, "text", c.p.s.typed(line.In(ctx), text), group...)
}

// edit is for Enter and deletions, which belong to what's typed.
func (c *commands) edit(ctx context.Context, line keypress.Line) error {
	var group []keypress.Line
	var codes []int
	for ok := true; ok; {
		add, err := edits(line)
		if err != nil {
			if err := c.done(ctx, "del", err, line); err != nil {
				return err
			}
		} else {
			group, codes = append(group, line), append(codes, add...)
		}
		line, ok = c.more(func(cmd, _ string) bool { return len(codes) < mostKeys && (cmd == "del" || cmd == "enter") })
	}
	if len(group) == 0 {
		return nil
	}
	var err error
	for left := codes; len(left) > 0 && err == nil; {
		n := min(len(left), mostKeys)
		err = c.p.s.send(group[0].In(ctx), left[:n]...)
		left = left[n:]
	}
	cmd, _ := words(group[0])
	return c.done(ctx, cmd, err, group...)
}

// mostDeleted is how much one line may delete.
const mostDeleted = 1000

// edits are the keys of "enter", and of "del" or "del N".
func edits(line keypress.Line) ([]int, error) {
	cmd, rest := words(line)
	if cmd == "enter" {
		return []int{enterKey}, nil
	}
	n := 1
	if rest != "" {
		v, ok := textfmt.Int(rest)
		if !ok {
			return nil, fmt.Errorf("invalid literal for int() with base 10: %s", textfmt.Repr(rest))
		}
		if !v.IsInt64() || v.Int64() > mostDeleted {
			return nil, errors.New("that's too many")
		}
		n = int(max(1, v.Int64()))
	}
	return slices.Repeat([]int{deleteKey}, n), nil
}
