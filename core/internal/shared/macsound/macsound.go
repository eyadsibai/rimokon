// Package macsound starts Rimokon Sound and takes what it sends. That's a small app inside the Rimokon app for a Mac
// (macos/Sources/Sound), which hears what the Mac plays, or its microphone. macOS asks whether the program that does that
// may, and for a command that would be the terminal. So macOS itself starts the app, which then connects to a socket here.
// It ends when that closes.
package macsound

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

const (
	App     = "Rimokon.app/Contents/Helpers/Rimokon Sound.app" // where the Rimokon app has it
	Install = "brew install --cask eyadsibai/tap/rimokon"      // how a Mac gets that
)

// What it sends comes in parts, each of a kind.
const (
	Sound byte = 's' // some sound
	Why   byte = 'e' // why there's none
)

// ErrOdd is something else at the other end.
var ErrOdd = errors.New("Rimokon Sound said something odd")

// Folders are where a Mac has its apps.
func Folders() []string {
	home, _ := os.UserHomeDir()
	return []string{"/Applications", filepath.Join(home, "Applications")}
}

// Find is the first of it in these folders, and "" without one.
func Find(folders ...string) string {
	for _, folder := range folders {
		app := filepath.Join(folder, App)
		if st, err := os.Stat(app); err == nil && st.IsDir() {
			return app
		}
	}
	return ""
}

// Start has macOS start app, with these args and then path: the socket that it connects to, in a folder that only this
// user can use. That's gone once it has, or once it's had its time (os.ErrDeadlineExceeded).
func Start(ctx context.Context, app, path string, wait time.Duration, args ...string) (*net.UnixConn, error) {
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, fmt.Errorf("no socket for Rimokon Sound: %w", withoutPath(err))
	}
	defer l.Close() // its file goes with it
	defer context.AfterFunc(ctx, func() { l.Close() })()
	l.SetDeadline(time.Now().Add(wait))
	opening, done := context.WithCancel(ctx)
	defer done()
	refused := make(chan error, 1)
	go func() { // it may take as long as it likes, once the app is there
		if err := open(opening, app, append(args, path)); err != nil && opening.Err() == nil {
			refused <- err
			l.Close()
		}
	}()
	c, err := l.AcceptUnix()
	if err == nil {
		return c, nil
	}
	select {
	case err := <-refused:
		return nil, err
	default:
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, withoutPath(err)
}

// open has macOS start another one of app, and leave the person's windows as they are.
func open(ctx context.Context, app string, args []string) error {
	var says bytes.Buffer
	cmd := exec.CommandContext(ctx, "open", append([]string{"-n", "-g", app, "--args"}, args...)...)
	cmd.Stderr, cmd.WaitDelay = &says, time.Second
	err := cmd.Run()
	if err == nil {
		return nil
	}
	if said := textfmt.Printable(strings.ReplaceAll(says.String(), app, "the app")); said != "" {
		err = errors.New(textfmt.Head(said, 300))
	}
	return fmt.Errorf("macOS didn't open Rimokon Sound: %w", err)
}

// withoutPath is a socket's error without its name, which has the user's in it.
func withoutPath(err error) error {
	var on *net.OpError
	if errors.As(err, &on) {
		return on.Err
	}
	return err
}

// Next is the next part of what it sends: its kind, a length in 4 bytes, and as many bytes.
func Next(from io.Reader) (kind byte, body []byte, err error) {
	var head [5]byte
	if _, err := io.ReadFull(from, head[:]); err != nil {
		return 0, nil, err
	}
	size := binary.BigEndian.Uint32(head[1:])
	if size > 1<<20 {
		return 0, nil, ErrOdd
	}
	body = make([]byte, size)
	if _, err := io.ReadFull(from, body); err != nil {
		return 0, nil, io.ErrUnexpectedEOF
	}
	return head[0], body, nil
}
