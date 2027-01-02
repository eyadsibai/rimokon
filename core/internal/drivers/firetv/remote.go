package firetv

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/shared/term"
)

// rimokon remote: the remote in a terminal.

const remoteHelp = `remote: arrows move · Enter OK · Backspace back · h home · u menu
        + / - volume · m mute · space play/pause · t type text · q quit`

// remoteKeys are what the terminal's keys press.
var remoteKeys = map[string]string{"\x1b[A": "UP", "\x1b[B": "DOWN", "\x1b[C": "RIGHT", "\x1b[D": "LEFT",
	"\r": "ENTER", "\n": "ENTER", "\x7f": "BACK", "\x08": "BACK", "h": "HOME", "u": "MENU",
	"+": "VOLUMEUP", "=": "VOLUMEUP", "-": "VOLUMEDOWN", "m": "MUTE", " ": "PLAYPAUSE"}

// Remote is rimokon remote (device.Remoter, on the Driver): the connection, its help, then the terminal in raw mode
// until a quit (keysFrom). The terminal is put back as it was, and a line ended, however it ends.
func (d *Driver) Remote(ctx context.Context, tty *os.File, out io.Writer) error {
	fd := tty.Fd()
	old, err := term.Get(fd)
	if err != nil {
		return device.Errorf(device.ErrCantDo, "remote needs a terminal")
	}
	presses := keypress.New(func(string) { fmt.Fprintf(out, "\r\n%v\r\n", keypress.ErrLate) })
	defer presses.End()
	began, connected := time.Now(), keypress.Opening(presses.In(ctx))
	opened, err := d.Connect(ctx, device.PairIfNeeded)
	connected()
	if err != nil {
		return err
	}
	defer opened.Close()
	s := opened.(*session)
	fmt.Fprintln(out, remoteHelp)
	raw := *old
	term.MakeRaw(&raw)
	if err := term.Set(fd, &raw); err != nil {
		return device.Errorf(device.ErrCantDo, "remote needs a terminal")
	}
	defer func() { term.Set(fd, old); fmt.Fprintln(out) }()
	keys := term.ReadKeys(tty, term.Waiting(int(fd), began)) // what was typed while it connected is as old as that
	defer keys.Stop()
	err = s.keysFrom(ctx, &terminal{keys: keys, closed: s.conn.Done()}, presses, out)
	return keypress.Ended(err, ctx.Err() == nil && s.conn.Link().TextLost())
}

// struck is a key of the terminal.
type struck struct {
	key string
	at  time.Time
}

// terminal is the keys that somebody types, one at a time.
type terminal struct {
	keys   *term.Keys
	closed <-chan struct{} // once the TV is gone
	rest   []struck        // read, and not done yet
}

// next waits for a key: until ctx is done, the TV is gone or the terminal has ended (io.EOF, or why it can't be read).
func (t *terminal) next(ctx context.Context) (struck, error) {
	for {
		select {
		case <-ctx.Done():
			return struck{}, ctx.Err()
		case <-t.closed:
			return struck{}, errGone
		default:
		}
		if len(t.rest) > 0 {
			return t.take(), nil
		}
		select {
		case read, ok := <-t.keys.C:
			if !ok {
				return struck{}, cmp.Or(t.keys.Err(), io.EOF)
			}
			t.add(read)
		case <-t.closed:
		case <-ctx.Done():
		}
	}
}

// more is the next key, if somebody typed one already and it fits.
func (t *terminal) more(fits func(key string) bool) (k struck, ok bool) {
	if len(t.rest) == 0 {
		select {
		case read := <-t.keys.C: // (nothing, once it's closed)
			t.add(read)
		default:
		}
	}
	if len(t.rest) == 0 || !fits(t.rest[0].key) {
		return struck{}, false
	}
	return t.take(), true
}

// skip forgets how often this key still waits before any other, unless it was typed before open. Held down, it comes
// faster than a slow TV takes it, and it mustn't go on for seconds once it's let go.
func (t *terminal) skip(key string, open time.Time) {
	for ok := true; ok; _, ok = t.more(func(next string) bool { return next == key && t.rest[0].at.After(open) }) {
	}
}

func (t *terminal) add(read term.Read) {
	for _, k := range read.Keys {
		t.rest = append(t.rest, struck{k, read.At})
	}
}

func (t *terminal) take() struck {
	k := t.rest[0]
	t.rest = t.rest[1:]
	return k
}

// errGone is a connection that ended while nothing was asked.
var errGone = errors.New("the TV is gone")

// keysFrom presses the keys, as remoteKeys says, and types a line after t: until q, Ctrl-C or Ctrl-D, the end of input,
// ctx's end, the TV going away, or a key it didn't take. Keys that were typed while the TV was busy go together. One
// that can't go out in time is dropped, and that's said.
func (s *session) keysFrom(ctx context.Context, t *terminal, presses *keypress.Presses, out io.Writer) error {
	code := func(key string) int { code, _ := keyCode(remoteKeys[key]); return code } // 0 for a key that does nothing
	open := time.Now()
	for {
		k, err := t.next(ctx)
		if err != nil {
			return s.ended(err)
		}
		switch k.key {
		case "q", "\x03", "\x04":
			return nil
		case "t":
			if quit, err := s.typeLine(ctx, t, presses, out); quit || err != nil {
				return err
			}
			continue
		}
		if code(k.key) == 0 {
			continue
		}
		if s.alone(ctx, code(k.key)) {
			p := presses.At("key", k.at)
			err = s.press(p.In(ctx), code(k.key))
			p.Done()
			if errors.Is(err, device.ErrVolumePolicy) && !p.Late() {
				fmt.Fprintf(out, "\r\n%v\r\n", err) // the next key can still be safe
			}
		} else {
			var group []pressed[*keypress.Press]
			last := k.key
			for ok := true; ok; k, ok = t.more(func(key string) bool {
				return len(group) < mostTogether && code(key) != 0 && !s.alone(ctx, code(key))
			}) {
				group = append(group, pressed[*keypress.Press]{presses.At("key", k.at), []int{code(k.key)}})
				last = k.key
			}
			if len(group) == mostTogether {
				t.skip(last, open)
			}
			_, _, err = together(ctx, s, group)
			for _, k := range group {
				k.by.Done()
			}
		}
		if err != nil && !errors.Is(err, keypress.ErrLate) && !errors.Is(err, device.ErrVolumePolicy) {
			return err
		}
	}
}

// ended is why the keys ended: nil for the end of the input. A terminal that went away (EIO) is one too.
func (s *session) ended(err error) error {
	switch {
	case errors.Is(err, io.EOF) || errors.Is(err, syscall.EIO):
		return nil
	case errors.Is(err, errGone):
		return s.gone()
	case errors.Is(err, context.Canceled):
		return err
	}
	return device.Errorf(device.ErrCantDo, "can't read the terminal")
}

// typeLine reads a line in the terminal (term.TypeLine) and types it on the TV. Ctrl-C or Ctrl-D quits the remote.
func (s *session) typeLine(ctx context.Context, t *terminal, presses *keypress.Presses, out io.Writer) (quit bool, err error) {
	text, quit, err := term.TypeLine(func() (string, error) { k, err := t.next(ctx); return k.key, err }, out)
	switch {
	case err != nil:
		return false, keypress.Ended(s.ended(err), text != "" && s.gone() != nil)
	case quit:
		return true, nil
	case text != "":
		if err = s.typed(presses.In(ctx), text); errors.Is(err, device.ErrCantDo) {
			fmt.Fprintf(out, "\r\n%v", err) // what the TV can't type: the remote goes on
			err = nil
		}
		err = keypress.Ended(err, ctx.Err() == nil)
	}
	io.WriteString(out, "\r\n")
	return false, err
}
