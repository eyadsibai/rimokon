package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// rimokon's own pipe, for a TV whose driver has no Piper of its own (HDMI-CEC, Roku and Samsung):
// the bar's live connection, one JSON-lines protocol whatever the TV. cectv pipe's, so far:
//
//	in, a command a line:  key NAME · hold NAME · release NAME · enter · wake
//	out, a JSON object a line:  {"power": "Active"|"Standby"} each time it changes (asked
//	at once, then every PollEvery), and {"ready": true, "keyboard": false} once, after the
//	first answer, with "info": false for a TV that doesn't act on INFO (device.Kind.NoInfo), and
//	"hold_keys", the names that hold takes (device.LongPresser)
//
// What this protocol can't drive yet (move, click, scroll, seek; text and del on a TV that can't
// be typed on, and hold on one whose keys can't be held, which a numbered line is told) is
// skipped, as is any line it doesn't know. A key that can't go out in time is dropped (keypress).
// A key that's held is let go by its release, by any other line, after holdLimit, and at the
// pipe's end (pipe_hold.go). A command that fails is said on stderr ("rimokon: pipe: <command>:
// <why>", with the TV's name before "pipe" when several are set up) and the pipe goes on; the
// session makes the next command reach the TV afresh. It ends when its input does (nil), when ctx
// is done, or when the TV can't say whether it's on (the first time: why; later, anything but
// ErrBusy, which is asked again later).
// A session that holds what other commands need (device.Idler: HDMI-CEC's adapter) lets
// it go whenever the pipe hasn't used it for its IdleAfter, or a command's press waits for it.

// lines is where a pipe's lines go, each written at once: some come from other goroutines.
type lines struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lines) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(b)
}

// wakePoll is how soon after a wake the power is asked again.
const wakePoll = 5 * time.Second

// sessionPipe runs rimokon's own pipe on s, which says its power through p.
func (c *command) sessionPipe(ctx context.Context, s device.Session, p device.PowerPoller, lines <-chan keypress.Line, out io.Writer) (err error) {
	if w, ok := s.(device.SettingsWarner); ok {
		w.WarnOnInvalidConfig(c.stderr, naming.Front("pipe"))
	}
	emit := func(line string) { io.WriteString(out, line+"\n") }
	// idle fires from a use of the session until it's been let go (never, without Idler)
	idler, _ := s.(device.Idler)
	idle, lastUse := time.NewTimer(time.Hour), time.Time{}
	idle.Stop()
	defer idle.Stop()
	used := func() {
		if idler != nil {
			lastUse = time.Now()
			idle.Reset(device.IdleCheck) // (Go 1.23's timers: no stale fire to drain)
		}
	}
	power := ""
	poll := func() error {
		defer used()
		on, err := p.PowerOn(ctx)
		if err != nil {
			return err
		}
		now := "Standby"
		if on {
			now = "Active"
		}
		if now != power {
			power = now
			emit(`{"power": "` + now + `"}`)
		}
		return nil
	}
	if err := poll(); err != nil {
		return err
	}
	emit(readyLine(s, device.About(c.kind)))

	next := time.NewTimer(p.PollEvery())
	defer next.Stop()
	say := func(cmd string, err error) {
		if err != nil && ctx.Err() == nil { // stopped (Ctrl-C): nothing to say, the pipe ends
			fmt.Fprintln(c.stderr, naming.Front(c.called(), "pipe", cmd)+textfmt.PrintableLines(fmt.Sprint(err)))
		}
	}
	held := &heldKey{}
	defer func() {
		if upErr := held.letGo(); err == nil {
			err = upErr
		}
	}()
	// do runs one line
	do := func(line keypress.Line) {
		ctx := line.In(ctx)
		defer line.Done()
		cmd, rest, _ := strings.Cut(strings.TrimSuffix(line.Text, "\n"), " ")
		var err error
		if cmd != "release" { // one that comes late mustn't let go of another key
			say("release", held.letGo())
		}
		switch {
		case cmd == "key" && rest != "":
			err = s.Key(ctx, device.Key(rest))
		case cmd == "hold" && rest != "":
			l, ok := s.(device.LongPresser)
			if !ok {
				line.Answer(ctx, device.Unsupported("hold that remote key"))
				return
			}
			err = held.press(ctx, l, rest)
		case cmd == "release":
			if held.is(rest) {
				err = held.letGo()
			}
		case cmd == "text" && rest != "":
			if t, ok := s.(device.Typer); ok {
				err = t.Type(ctx, rest, false)
			} else {
				line.Answer(ctx, device.Unsupported("type"))
				return
			}
		case cmd == "del":
			if _, ok := s.(device.Typer); !ok {
				line.Answer(ctx, device.Unsupported("type"))
				return
			} else {
				n := 1
				if rest != "" {
					var parseErr error
					n, parseErr = strconv.Atoi(rest)
					if parseErr != nil || n < 1 || n > 1000 {
						return
					}
				}
				for range n {
					if err = s.Key(ctx, "BACKSPACE"); err != nil {
						break
					}
				}
			}
		case cmd == "enter":
			if t, ok := s.(device.Typer); ok {
				err = t.Type(ctx, "", true)
			} else {
				err = s.Key(ctx, "ENTER")
			}
		case cmd == "wake":
			if err = s.Power(ctx, true); err == nil {
				next.Reset(wakePoll) // (Go 1.23's timers: no stale fire to drain)
			}
		default:
			return
		}
		used()
		if ctx.Err() == nil {
			line.Answer(ctx, err)
		}
		if errors.Is(err, keypress.ErrLate) || errors.Is(err, device.ErrVolumePolicy) && line.Late() {
			return // dropped, and said
		}
		say(cmd, err)
	}
	for {
		if ctx.Err() != nil { // stopped: not one more line, however many have come
			return ctx.Err()
		}
		// A line that has come goes first: the poll and the idle wait are for when none
		// has (as cectv's queue was read before it looked at the time)
		select {
		case line, ok := <-lines:
			if !ok {
				return nil
			}
			do(line)
			continue
		default:
		}
		polls := next.C
		if held.Up != nil {
			polls = nil // letting go would wait for the TV's answer
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-idle.C:
			if !device.LetGo(idler, lastUse) {
				idle.Reset(device.IdleCheck)
			}
		case <-held.expires:
			say("release", held.letGo())
		case <-held.Lost:
			say("release", held.letGo())
			next.Reset(0) // was the TV turned off?
		case <-polls:
			if err := poll(); err != nil && !errors.Is(err, device.ErrBusy) {
				return err
			}
			next.Reset(p.PollEvery())
		case line, ok := <-lines:
			if !ok {
				return nil
			}
			do(line)
		}
	}
}
