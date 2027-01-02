package microphone

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/macsound"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// startWait is how long macOS may take to start Rimokon Sound. An app that it hasn't started before takes the longest.
var startWait = 15 * time.Second

var errNotYet = errors.New("Rimokon Sound was still starting. Try again, and talk once the TV listens")

// An app is a Mac's recorder, Rimokon Sound (shared/macsound). It takes a while to start, and then sends the sound as a TV
// wants it. It's asked to end by nothing being written to it any more.
type app struct {
	pieces  chan []byte
	started chan struct{}
	wanted  context.Context // until it's asked to end
	ask     func()
	life    context.Context // until it's hung up on
	hangUp  func()
	why     error // (wait)
}

func startApp(path string) (source, error) {
	a := &app{pieces: make(chan []byte), started: make(chan struct{})}
	a.life, a.hangUp = context.WithCancel(context.Background())
	a.wanted, a.ask = context.WithCancel(a.life)
	go func() {
		defer close(a.pieces)
		a.why = a.record(path)
		a.hangUp()
	}()
	return a, nil
}

func (a *app) sound() <-chan []byte   { return a.pieces }
func (a *app) there() <-chan struct{} { return a.started }
func (a *app) end()                   { a.ask() }
func (a *app) kill()                  { a.hangUp() }
func (a *app) wait() error            { return a.why }

// record has macOS start the app, and hands on what it hears until it has ended.
func (a *app) record(path string) error {
	line, err := a.open(path)
	if err == nil {
		defer line.Close()
	}
	switch {
	case a.wanted.Err() != nil:
		return errNotYet
	case errors.Is(err, os.ErrDeadlineExceeded):
		return errors.New("Rimokon Sound didn't start. Open the Rimokon app once, then try again. It has to be as new as this rimokon")
	case err != nil:
		return fmt.Errorf("%s. Open the Rimokon app once, then try again", strings.TrimRight(err.Error(), "."))
	}
	defer context.AfterFunc(a.life, func() { line.Close() })()
	defer context.AfterFunc(a.wanted, func() { line.CloseWrite() })()
	close(a.started)
	from, heard := bufio.NewReader(line), false
	for {
		kind, body, err := macsound.Next(from)
		switch {
		case err == macsound.ErrOdd:
			return fmt.Errorf("%w. The Rimokon app has to be as new as this rimokon", err)
		case err != nil && a.wanted.Err() == nil:
			return errors.New("Rimokon Sound ended by itself. Try again")
		case err != nil && !heard:
			return errNotYet
		case err != nil:
			return nil
		case kind == macsound.Why:
			said := textfmt.Head(textfmt.Printable(string(body)), 300)
			return errors.New(cmp.Or(said, "Rimokon Sound didn't say why there's no sound"))
		case kind == macsound.Sound && len(body) > 0:
			heard = true
			a.pieces <- body
		}
	}
}

// open has macOS start the app, which connects to a socket in a folder that only this user can use. That goes again.
func (a *app) open(path string) (*net.UnixConn, error) {
	const name, socket = "rimokon-voice-", "/s" // (a socket's path has a limit, and a Mac's TMPDIR is long)
	dir, err := os.MkdirTemp("", name)
	if err != nil || len(dir+socket) >= len(syscall.RawSockaddrUnix{}.Path) { // someone's own TMPDIR is gone, or too long
		os.Remove(dir)
		dir, err = os.MkdirTemp("/tmp", name)
	}
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	return macsound.Start(a.wanted, path, dir+socket, startWait, "--microphone")
}
