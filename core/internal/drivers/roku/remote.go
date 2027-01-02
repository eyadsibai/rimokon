package roku

import (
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

const remoteHelp = "remote: arrows move · Enter OK · Backspace back · h home · i info\n        + / - volume · m mute · space play/pause · q quit"

// remoteKeys are what the terminal's keys press.
var remoteKeys = map[string]string{"\x1b[A": "Up", "\x1b[B": "Down", "\x1b[C": "Right", "\x1b[D": "Left", "\r": "Select", "\n": "Select",
	"\x7f": "Back", "\x08": "Back", "h": "Home", "i": "Info", "+": "VolumeUp", "=": "VolumeUp", "-": "VolumeDown", "m": "VolumeMute", " ": "Play"}

// Remote is rimokon remote (device.Remoter, on the Driver): the connection, its help, then the terminal
// in raw mode until a quit (keysFrom). The terminal is put back as it was, and a line ended, however it ends.
func (d *Driver) Remote(ctx context.Context, tty *os.File, out io.Writer) error {
	fd := tty.Fd()
	old, err := term.Get(fd)
	if err != nil {
		return device.Errorf(device.ErrCantDo, "remote needs a terminal")
	}
	presses := keypress.New(func(string) { fmt.Fprintf(out, "\r\n%v\r\n", keypress.ErrLate) })
	defer presses.End()
	began, connected := time.Now(), keypress.Opening(presses.In(ctx))
	opened, err := d.Connect(ctx, device.PairNever)
	connected()
	if err != nil {
		return err
	}
	defer opened.Close()
	fmt.Fprintln(out, remoteHelp)
	raw := *old
	term.MakeRaw(&raw)
	if err := term.Set(fd, &raw); err != nil {
		return device.Errorf(device.ErrCantDo, "remote needs a terminal")
	}
	defer func() { term.Set(fd, old); fmt.Fprintln(out) }()
	keys := term.ReadKeys(tty, term.Waiting(int(fd), began)) // what was typed while it connected is as old as that
	defer keys.Stop()
	return opened.(*session).keysFrom(ctx, keys, presses, out)
}

// keysFrom presses the keys, as remoteKeys says, until q, Ctrl-C or Ctrl-D, the end of input (nil: EIO, a terminal
// that went away, is one too), ctx's end, or a key that the Roku refused or didn't answer. A key that can't go out in
// time is dropped, and that's said.
func (s *session) keysFrom(ctx context.Context, keys *term.Keys, presses *keypress.Presses, out io.Writer) error {
	for {
		var read term.Read
		var ok bool
		select {
		case read, ok = <-keys.C:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !ok {
			if err := keys.Err(); err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, syscall.EIO) {
				return device.Errorf(device.ErrCantDo, "can't read the terminal")
			}
			return nil
		}
		for _, k := range read.Keys {
			switch k {
			case "q", "\x03", "\x04":
				return nil
			}
			key, ok := remoteKeys[k]
			if !ok {
				continue
			}
			p := presses.At("key", read.At)
			err := s.press(p.In(ctx), "keypress", key)
			p.Done()
			switch {
			case errors.Is(err, keypress.ErrLate) || errors.Is(err, device.ErrVolumePolicy) && p.Late(): // dropped, and said
			case errors.Is(err, device.ErrVolumePolicy):
				fmt.Fprintf(out, "\r\n%v\r\n", err) // the next key can still be safe
			case err != nil:
				return err
			}
		}
	}
}
