package caster

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/demomode"
)

// What a Mac plays comes from Rimokon Sound, a small app inside the Rimokon app (macos/Sources/Sound). macOS
// asks whether the program that takes it in may do that, and for a command that would be the terminal. So
// each conversion starts that app, which sends the sound here over a socket, and ends when that closes. It
// uses Core Audio's process taps, which came with macOS 14.2:
// https://developer.apple.com/documentation/coreaudio/capturing-system-audio-with-core-audio-taps
const (
	macSoundApp   = "Rimokon.app/Contents/Helpers/Rimokon Sound.app"
	macSoundRate  = 48000 // in 16-bit stereo
	macSoundFrame = 4     // the bytes of both sides' next sample
)

// macSoundHere is where this Mac has Rimokon Sound. The error says what's missing.
func macSoundHere(ctx context.Context) (app string, err error) {
	if demomode.Active() != nil {
		return "", demomode.ErrOutside
	}
	r, _ := run(ctx, 5*time.Second, "", "sw_vers", "-productVersion") // without an answer it's tried
	home, _ := os.UserHomeDir()
	return findMacSound(strings.TrimSpace(r.out), "/Applications", filepath.Join(home, "Applications"))
}

func findMacSound(version string, folders ...string) (app string, err error) {
	var major, minor int
	if n, _ := fmt.Sscanf(version, "%d.%d", &major, &minor); n > 0 && (major < 14 || major == 14 && minor < 2) {
		return "", fmt.Errorf("this Mac's sound can be cast from macOS 14.2 on, and this is %s; play the music's file or link instead", version)
	}
	for _, folder := range folders {
		app := filepath.Join(folder, macSoundApp)
		if st, err := os.Stat(app); err == nil && st.IsDir() {
			return app, nil
		}
	}
	return "", errors.New("casting this Mac's sound needs the Rimokon app in Applications, as new as this rimokon: brew install --cask eyadsibai/tap/rimokon")
}

// macSound is what this Mac plays, for one conversion.
type macSound struct {
	app   string        // Rimokon Sound
	dir   string        // the service's own, for its sockets
	wait  time.Duration // for it to start
	quiet time.Duration // how long there may be only silence before status says so

	heard  atomic.Bool // there was more than silence
	silent atomic.Bool // there wasn't, in all that time
	why    atomic.Pointer[Error]
}

func newMacSound(app, dir string) *macSound {
	return &macSound{app: app, dir: dir, wait: 20 * time.Second, quiet: 20 * time.Second}
}

// conversion is of this sound, which ffmpeg reads from its stdin.
func (m *macSound) conversion(target Target) *Conversion {
	c := target.sound(0, "pipe:0")
	c.From, c.Live, c.Mac = []string{"-f", "s16le", "-ar", fmt.Sprint(macSoundRate), "-ac", "2"}, true, m
	return c
}

// onlySilence is what status says when nothing but that has come: macOS gives an app that may not record
// silence, and no error, so the two can't be told apart.
func (m *macSound) onlySilence() string {
	if m == nil || !m.silent.Load() || m.heard.Load() {
		return ""
	}
	return "Only silence comes from this Mac. If it's playing something, allow Rimokon Sound in System Settings > Privacy & Security > Screen & System Audio Recording"
}

// open starts Rimokon Sound and gives what it sends, until ctx is done. Its first start may take macOS some
// seconds: there's silence meanwhile, so that no TV gives up.
func (m *macSound) open(ctx context.Context, log func(level, line string)) *macStream {
	m.why.Store(nil)
	s := &macStream{parts: make(chan []byte), upTo: time.Now()}
	go func() {
		defer close(s.parts)
		s.end = m.receive(ctx, log, s.parts)
	}()
	return s
}

// fails notes why there's no sound, for status.
func (m *macSound) fails(why string) *Error {
	err := &Error{"can't get this Mac's sound: " + why, "can't get this Mac's sound: " + why}
	m.why.Store(err)
	return err
}

// start has macOS start the app, which then connects to a socket in a folder that only this user can use. Its
// name is short, as a socket's path may be, and cleanUp knows it.
func (m *macSound) start(ctx context.Context, log func(level, line string)) (net.Conn, error) {
	path := filepath.Join(m.dir, "item"+secret(3))
	l, err := net.Listen("unix", path)
	if err != nil {
		log("WARN", "no socket for Rimokon Sound: "+withoutPath(err))
		return nil, err
	}
	defer l.Close() // its file goes with it
	defer context.AfterFunc(ctx, func() { l.Close() })()
	l.(*net.UnixListener).SetDeadline(time.Now().Add(m.wait))
	opening, done := context.WithCancel(ctx)
	defer done()
	go func() { // it may take as long as it likes, once the app is there
		r, err := run(opening, m.wait, "", "open", "-n", "-g", m.app, "--args", path)
		if opening.Err() == nil && (err != nil || r.code != 0) {
			said := strings.TrimSpace(r.err)
			if err != nil {
				said = err.Error()
			}
			log("WARN", "macOS didn't open Rimokon Sound: "+strings.ReplaceAll(said, m.app, "the app"))
			l.Close()
		}
	}()
	return l.Accept()
}

// withoutPath is a file's error without its name, which has the user's in it.
func withoutPath(err error) string {
	var on *net.OpError
	if errors.As(err, &on) {
		err = on.Err
	}
	return err.Error()
}

// receive hands on what one Rimokon Sound hears, and says why that's over. It comes in parts: a letter, a
// length in 4 bytes, and as many bytes. After an "s" they're sound, after an "e" they say why there's none.
func (m *macSound) receive(ctx context.Context, log func(level, line string), to chan<- []byte) error {
	conn, err := m.start(ctx, log)
	if err == nil {
		defer conn.Close() // which ends Rimokon Sound too
	}
	if ctx.Err() != nil {
		return io.EOF
	}
	if err != nil {
		return m.fails("Rimokon Sound didn't start. Open the Rimokon app once and try again, or see: rimokon logs")
	}
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	defer time.AfterFunc(m.quiet, func() {
		if !m.heard.Load() {
			m.silent.Store(true)
			log("WARN", "only silence has come from this Mac: nothing plays, or Rimokon Sound may not record it")
		}
	}).Stop()
	from := bufio.NewReader(conn)
	for began := false; ; began = true {
		var head [5]byte
		if _, err := io.ReadFull(from, head[:]); err != nil {
			if !began && ctx.Err() == nil {
				return m.fails("Rimokon Sound ended before it heard anything")
			}
			return io.EOF
		}
		size := binary.BigEndian.Uint32(head[1:])
		if size > 1<<20 {
			return m.fails("Rimokon Sound said something odd")
		}
		part := make([]byte, size)
		if _, err := io.ReadFull(from, part); err != nil {
			return io.EOF
		}
		switch head[0] {
		case 's':
			if !m.heard.Load() && len(bytes.Trim(part, "\x00")) > 0 {
				m.heard.Store(true)
			}
			select {
			case to <- part[:len(part)/macSoundFrame*macSoundFrame]:
			case <-ctx.Done():
				return io.EOF
			}
		case 'e':
			return m.fails(cmp.Or(tagText(string(part)), "macOS didn't say why"))
		}
	}
}

// macStream is that sound as ffmpeg reads it.
type macStream struct {
	parts chan []byte
	end   error     // why there are no more, once that's closed
	left  []byte    // of the part that's being read
	upTo  time.Time // when that was made
}

// lull is how long nothing may come before silence takes its place.
const lull = 250 * time.Millisecond

// Read gives the sound as it comes, and silence when none does: while the Mac plays nothing, macOS may have
// nothing to give, and a TV that gets nothing stops.
func (s *macStream) Read(p []byte) (int, error) {
	for len(s.left) == 0 {
		select {
		case part, more := <-s.parts:
			if !more {
				return 0, s.end
			}
			s.left, s.upTo = part, time.Now()
		case <-time.After(time.Until(s.upTo.Add(lull))):
			// After a pause of the TV it's no more than this, as what it missed is over
			now := time.Now()
			gone := min(now.Sub(s.upTo), 2*lull)
			s.left, s.upTo = make([]byte, int(gone.Seconds()*macSoundRate)*macSoundFrame), now
		}
	}
	n := copy(p, s.left)
	s.left = s.left[n:]
	return n, nil
}
