package samsung

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/shared/term"
)

// beam remote: the remote in a terminal, as samsungtv remote was.

const remoteHelp = `remote: arrows move · Enter OK · Backspace back · h home · s source · i info
        + / - volume · m mute · space pause · p play · q quit`

// remoteKeys are what the terminal's keys send.
var remoteKeys = map[string]string{"\x1b[A": "KEY_UP", "\x1b[B": "KEY_DOWN", "\x1b[C": "KEY_RIGHT",
	"\x1b[D": "KEY_LEFT", "\r": "KEY_ENTER", "\n": "KEY_ENTER", "\x7f": "KEY_RETURN", "\x08": "KEY_RETURN",
	"h": "KEY_HOME", "s": "KEY_SOURCE", "i": "KEY_INFO", "+": "KEY_VOLUP", "=": "KEY_VOLUP",
	"-": "KEY_VOLDOWN", "m": "KEY_MUTE", " ": "KEY_PAUSE", "p": "KEY_PLAY"}

// quits are what ends the remote: q, Ctrl-C and Ctrl-D (raw mode reads them as bytes).
var quits = map[string]bool{"q": true, "\x03": true, "\x04": true}

// readKeys is term.ReadKeys (a test gives the remote a terminal whose reads fail).
var readKeys = term.ReadKeys

// Remote is beam remote (device.Remoter): its help, then the terminal in raw mode
// (keysFrom). The remote WebSocket opens at the first key, as samsungtvws connected then. The
// terminal is put back as it was, and a line ended, however it ends.
func (s *session) Remote(ctx context.Context, tty *os.File, out io.Writer) error {
	fd := tty.Fd()
	old, err := term.Get(fd)
	if err != nil {
		return device.Errorf(device.ErrCantDo, "remote needs a terminal")
	}
	fmt.Fprintln(out, remoteHelp)
	raw := *old
	term.MakeRaw(&raw)
	if err := term.Set(fd, &raw); err != nil {
		return device.Errorf(device.ErrCantDo, "remote needs a terminal")
	}
	defer func() {
		term.Set(fd, old)
		fmt.Fprintln(out)
	}()
	keys := readKeys(tty, time.Time{})
	defer keys.Stop()
	return s.keysFrom(ctx, keys, out)
}

// keysFrom sends the keys, as remoteKeys says, until a quit (nil), the
// end of input (nil), any other read that fails ("can't read the terminal"), the end of
// ctx, or a key the TV didn't take. EIO is the end of input too, as for LG's and HDMI-CEC's
// remotes: Linux says it for a terminal that went away (its window closed), before or
// instead of nothing to read (samsungtv read on and on there). A background process whose
// group is orphaned gets it as well when it reads a terminal: it has no keys coming
// either, so it ends as quietly. A key that can't go out in time is dropped, and that's said; one
// the network couldn't deliver ends the remote, with its connection. In a terminal that says when
// a key is let go, if it's asked to, the TV holds the keys of longPressKeys down meanwhile.
func (s *session) keysFrom(ctx context.Context, keys *term.Keys, out io.Writer) (err error) {
	presses := keypress.New(func(string) { fmt.Fprintf(out, "\r\n%v\r\n", keypress.ErrLate) })
	defer presses.End()
	event := func(k string) (term.RemoteKeyEvent, bool) {
		return term.RemoteKeyEvent{Key: k, Phase: term.KeyLegacyTap}, true
	}
	if os.Getenv("BEAM_REMOTE_KEY_EVENTS") == "1" {
		restore, err := term.EnableRemoteKeyEvents(out)
		if err != nil {
			return device.Errorf(device.ErrCantDo, "can't write to the terminal: "+osText(err))
		}
		defer restore()
		event = term.RemoteEvent
	}
	var read term.Read
	held := term.NewRemoteHold(func(key string) error {
		keypress.Pressed(ctx, strings.TrimPrefix(remoteKeys[key], "KEY_"))
		p := presses.At("key", read.At)
		defer p.Done()
		err := s.press(p.In(ctx), remoteKeys[key])
		if errors.Is(err, device.ErrVolumePolicy) && p.Late() {
			return keypress.ErrLate
		}
		return err
	}, func(key string) (func() error, error) {
		p := presses.At("hold", read.At)
		defer p.Done()
		down, err := s.keyDown(p.In(ctx), remoteKeys[key])
		return down.Up, s.keyErr(err)
	})
	defer func() {
		if upErr := held.Cancel(); err == nil {
			err = upErr
		}
	}()
	for {
		var ok bool
		var gone <-chan struct{} // the connection's end, once there's one
		if s.ch != nil {
			gone = s.ch.done
		}
		select {
		case read, ok = <-keys.C:
		case <-held.Deadline():
			if err := held.Cancel(); err != nil {
				return err
			}
			continue
		case <-gone:
			if held.Deadline() != nil { // a key is down
				if err := held.Cancel(); err != nil {
					return err
				}
				continue
			}
			if s.ch.link.KeyLost() {
				return s.keyErr(ended(s.ch.err))
			}
			select { // it had nothing to deliver: the next key says so
			case read, ok = <-keys.C:
			case <-ctx.Done():
			}
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !ok {
			if err := keys.Err(); err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, syscall.EIO) {
				return device.Errorf(device.ErrCantDo, "can't read the terminal: "+osText(err))
			}
			return nil
		}
		for _, k := range read.Keys {
			e, ok := event(k)
			if !ok {
				continue
			}
			mode := term.TapOnly
			if e.Phase == term.KeyPress || e.Phase == term.KeyLegacyTap {
				code := remoteKeys[e.Key]
				switch {
				case quits[e.Key]:
					return nil
				case code == "":
					if err := held.Cancel(); err != nil {
						return err
					}
					continue
				case canHold(code):
					mode = term.NativeHold
				case code == "KEY_VOLUP" || code == "KEY_VOLDOWN":
					mode = term.RepeatHold
				}
			}
			switch err := held.Handle(e, mode); {
			case errors.Is(err, keypress.ErrLate): // dropped, and said
			case errors.Is(err, device.ErrVolumePolicy):
				fmt.Fprintln(out, err)
			case err != nil:
				return err
			}
		}
	}
}
