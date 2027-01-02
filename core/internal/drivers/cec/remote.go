package cec

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/shared/term"
)

// Hold the adapter while keys arrive. Release it after three idle seconds or as soon as another
// command needs it.

const remoteHelp = `remote: arrows move · Enter OK · Backspace back · h home · u menu · i info · s source
        + / - volume · m mute · space play/pause · q quit`

var remoteKeys = map[string]string{"\x1b[A": "UP", "\x1b[B": "DOWN", "\x1b[C": "RIGHT", "\x1b[D": "LEFT",
	"\r": "ENTER", "\n": "ENTER", "\x7f": "BACK", "\x08": "BACK", "h": "HOME", "u": "MENU",
	"i": "INFO", "s": "SOURCE", "+": "VOLUMEUP", "=": "VOLUMEUP", "-": "VOLUMEDOWN",
	"m": "MUTE", " ": "PLAYPAUSE"}

var errNoTerminal = device.Errorf(device.ErrCantDo, "remote needs a terminal")

// Remote reads keys in raw mode until q, Ctrl-C, Ctrl-D, EOF or cancellation. Invalid settings end the
// session. Report late keys and drop them. On a bus or adapter failure, release the adapter and retry
// on the next key.
func (s *session) Remote(ctx context.Context, tty *os.File, out io.Writer) error {
	fd := int(tty.Fd())
	old, err := term.Get(uintptr(fd))
	if err != nil {
		return errNoTerminal
	}
	fmt.Fprintln(out, remoteHelp)
	raw := *old
	term.MakeRaw(&raw)
	if err := term.Set(uintptr(fd), &raw); err != nil {
		return errNoTerminal
	}
	defer s.Close()
	defer func() {
		term.Set(uintptr(fd), old)
		fmt.Fprintln(out)
	}()
	keys := term.ReadKeys(tty, time.Time{})
	defer keys.Stop()
	presses := keypress.New(func(string) { fmt.Fprintf(out, "\r\n%v\r\n", keypress.ErrLate) })
	defer presses.End()
	unused, lastUse := time.NewTimer(idle), time.Now()
	defer unused.Stop()
	for {
		var read term.Read
		var ok bool
		select {
		case read, ok = <-keys.C:
		case <-unused.C:
			if !device.LetGo(s, lastUse) {
				unused.Reset(device.IdleCheck)
			}
			continue
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !ok {
			return nil // The terminal closed.
		}
		for _, k := range read.Keys {
			switch k {
			case "q", "\x03", "\x04":
				return nil
			}
			name, ok := remoteKeys[k]
			if !ok {
				continue
			}
			p := presses.At("key", read.At)
			err := s.policyPress(p.In(ctx), name) // one that fails has let the adapter go
			p.Done()
			lastUse = time.Now()
			unused.Reset(device.IdleCheck) // (Go 1.23's timers: no stale fire to drain)
			switch {
			case ctx.Err() != nil:
				return ctx.Err()
			case err == nil, errors.Is(err, keypress.ErrLate), errors.Is(err, device.ErrVolumePolicy) && p.Late():
				continue
			case errors.Is(err, device.ErrVolumePolicy):
				// The next key can still be safe.
			case errors.Is(err, device.ErrCantDo): // A bad address or missing cec-client needs a change to the setup.
				return err
			}
			fmt.Fprintf(out, "\r\n%v\r\n", err) // the bus, the adapter, cec-client not starting: the next key tries again
		}
	}
}
