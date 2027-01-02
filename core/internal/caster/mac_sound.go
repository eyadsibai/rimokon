package caster

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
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
	"github.com/eyadsibai/rimokon/core/internal/shared/macsound"
)

// What a Mac plays comes from Rimokon Sound (shared/macsound), which each conversion starts. It uses Core
// Audio's process taps, which came with macOS 14.2:
// https://developer.apple.com/documentation/coreaudio/capturing-system-audio-with-core-audio-taps
const (
	macSoundRate  = 48000 // in 16-bit stereo
	macSoundFrame = 4     // the bytes of both sides' next sample
)

// macSoundHere is where this Mac has Rimokon Sound. The error says what's missing.
func macSoundHere(ctx context.Context) (app string, err error) {
	if demomode.Active() != nil {
		return "", demomode.ErrOutside
	}
	r, _ := run(ctx, 5*time.Second, "", "sw_vers", "-productVersion") // without an answer it's tried
	return findMacSound(strings.TrimSpace(r.out), macsound.Folders()...)
}

func findMacSound(version string, folders ...string) (app string, err error) {
	var major, minor int
	if n, _ := fmt.Sscanf(version, "%d.%d", &major, &minor); n > 0 && (major < 14 || major == 14 && minor < 2) {
		return "", fmt.Errorf("this Mac's sound can be cast from macOS 14.2 on, and this is %s; play the music's file or link instead", version)
	}
	if app := macsound.Find(folders...); app != "" {
		return app, nil
	}
	return "", errors.New("casting this Mac's sound needs the Rimokon app in Applications, as new as this rimokon: " + macsound.Install)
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

// start starts Rimokon Sound. Its socket has a short name, as such a path may be, and one that cleanUp knows.
func (m *macSound) start(ctx context.Context, log func(level, line string)) (*net.UnixConn, error) {
	conn, err := macsound.Start(ctx, m.app, filepath.Join(m.dir, "item"+secret(3)), m.wait)
	if err != nil && ctx.Err() == nil && !errors.Is(err, os.ErrDeadlineExceeded) {
		log("WARN", err.Error())
	}
	return conn, err
}

// receive hands on what one Rimokon Sound hears, and says why that's over.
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
		kind, part, err := macsound.Next(from)
		switch {
		case err == macsound.ErrOdd:
			return m.fails(err.Error())
		case err != nil && !began && ctx.Err() == nil:
			return m.fails("Rimokon Sound ended before it heard anything")
		case err != nil:
			return io.EOF
		}
		switch kind {
		case macsound.Sound:
			if !m.heard.Load() && len(bytes.Trim(part, "\x00")) > 0 {
				m.heard.Store(true)
			}
			select {
			case to <- part[:len(part)/macSoundFrame*macSoundFrame]:
			case <-ctx.Done():
				return io.EOF
			}
		case macsound.Why:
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
		var part []byte
		more, silence := true, false
		select {
		case part, more = <-s.parts: // what waits goes first, however long ago the TV took the last
		default:
			select {
			case part, more = <-s.parts:
			case <-time.After(time.Until(s.upTo.Add(lull))):
				silence = true
			}
		}
		if !more {
			return 0, s.end
		}
		now := time.Now()
		if silence { // after a pause of the TV it's no more than this, as what it missed is over
			part = make([]byte, int(min(now.Sub(s.upTo), 2*lull).Seconds()*macSoundRate)*macSoundFrame)
		}
		s.left, s.upTo = part, now
	}
	n := copy(p, s.left)
	s.left = s.left[n:]
	return n, nil
}
