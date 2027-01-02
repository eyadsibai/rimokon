//go:build linux || darwin

package caster

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// aMac is whether this computer's sound comes from Rimokon Sound, a small app inside the Rimokon app. In these
// tests that app is made up, and the test is what macOS's open starts of it. The real one has a test of its own
// (TestMacSoundApp).
const aMac = runtime.GOOS == "darwin"

// macNoise is a sample that's easy to find again.
const macNoise = "mac!"

// rimokonSound is every Rimokon Sound that was started. Each sends the same again and again, until it's ended
// or Rimokon has hung up.
type rimokonSound struct {
	mu    sync.Mutex
	sends []byte
	runs  map[net.Conn]bool // that have sent something
}

// macPart is as macos/Sources/Sound/Session.swift makes it.
func macPart(kind byte, body string) []byte {
	return append(binary.BigEndian.AppendUint32([]byte{kind}, uint32(len(body))), body...)
}

// macPlays has a Mac play something, which Rimokon Sound hears. On another computer nothing changes.
func (f *fixture) macPlays() *rimokonSound {
	f.t.Helper()
	s := &rimokonSound{sends: macPart('s', strings.Repeat(macNoise, 2000)), runs: map[net.Conn]bool{}}
	if !aMac {
		return s
	}
	must(f.t, os.MkdirAll(f.Path("Applications", "Rimokon.app", "Contents", "Helpers", "Rimokon Sound.app"), 0o700))
	f.Stub("sw_vers", "echo 15.0")
	f.Stub("open", `printf '%s\n' "$*" >> "$HOME/opened"`)
	over, ended := make(chan bool), make(chan bool)
	go func() {
		defer close(ended)
		for started := 0; ; {
			select {
			case <-over:
				return
			case <-time.After(10 * time.Millisecond):
			}
			b, _ := os.ReadFile(f.Path("opened"))
			for _, asked := range strings.Split(string(b), "\n")[started:max(started, bytes.Count(b, []byte("\n")))] {
				started++
				if _, path, ok := strings.Cut(asked, "/Rimokon.app/Contents/Helpers/Rimokon Sound.app --args "); ok && strings.HasPrefix(asked, "-n -g /") {
					go s.run(path)
				} else {
					f.t.Errorf("macOS was asked to open %q", asked)
				}
			}
		}
	}()
	f.t.Cleanup(func() { close(over); <-ended; s.end() })
	return s
}

func (s *rimokonSound) run(path string) {
	c, err := net.Dial("unix", path)
	if err != nil {
		return // the cast was stopped before this was up
	}
	defer func() {
		c.Close()
		s.mu.Lock()
		delete(s.runs, c)
		s.mu.Unlock()
	}()
	for {
		if _, err := c.Write(s.sends); err != nil {
			return
		}
		s.mu.Lock()
		s.runs[c] = true
		s.mu.Unlock()
		time.Sleep(20 * time.Millisecond)
	}
}

func (s *rimokonSound) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.runs {
		c.Close()
	}
}

func (s *rimokonSound) running() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.runs)
}

// hears has the TV fetch what it was last told to, until this comes. (Silence may come first.)
func (f *fixture) hears(sound string) {
	f.t.Helper()
	c := f.mediaConn(f.mediaSource())
	defer c.Close()
	_, err := c.Write([]byte("GET " + f.mediaPath() + " HTTP/1.1\r\nHost: x\r\n\r\n"))
	must(f.t, err)
	var got []byte
	for part := make([]byte, 1<<16); !bytes.Contains(got, []byte(sound)); {
		n, err := c.Read(part)
		if err != nil {
			f.t.Fatalf("it never came: %v, after %d bytes: %.400q", err, len(got), got)
		}
		got = append(got, part[:n]...)
	}
}

func TestSoundOfAMac(t *testing.T) {
	if !aMac {
		t.Skip("a Mac's")
	}
	f := newFixture(t)
	mac := f.macPlays()
	f.ok("play", "--audio", "desktop")
	f.until(object{"state": "playing"})
	f.hears(strings.Repeat(macNoise, 500))
	f.ok("stop")
	f.until(object{"state": "stopped"})
	f.Until("Rimokon Sound to end", func() bool { return mac.running() == 0 })
	must(t, filepath.WalkDir(f.Dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return nil // or it has gone since
		}
		if e.Type() == fs.ModeSocket && e.Name() != "control.sock" {
			t.Errorf("left behind: %s", path)
		}
		if b, _ := os.ReadFile(path); e.Type().IsRegular() && strings.Contains(string(b), macNoise+macNoise) {
			t.Errorf("recorded in %s", path)
		}
		return nil
	}))

	// It's over when that goes away, as it is when the person quits it
	f.ok("play", "--audio", "desktop")
	f.until(object{"state": "playing"})
	f.Until("Rimokon Sound to send something", func() bool { return mac.running() > 0 })
	mac.end()
	f.tv.Ends(0)
	mediaEqual(t, f.until(object{"state": "idle"})["message"], "Finished")
}

func TestSoundOfAMacThatCantBeHad(t *testing.T) {
	if !aMac {
		t.Skip("a Mac's")
	}
	f := newFixture(t)
	mac := f.macPlays()
	mac.sends = macPart('e', "AudioDeviceStart said 560947818")
	f.ok("play", "--audio", "desktop")
	mediaEqual(t, f.until(object{"state": "error"})["message"], "can't get this Mac's sound: AudioDeviceStart said 560947818")

	f.Stub("open", `echo "The application $3 cannot be opened." >&2; exit 1`)
	f.ok("play", "--audio", "desktop")
	mediaEqual(t, f.until(object{"state": "error"})["message"],
		"can't get this Mac's sound: Rimokon Sound didn't start. Open the Rimokon app once and try again, or see: rimokon logs")
	log := f.Rimokon("logs").Out
	if !strings.Contains(log, "macOS didn't open Rimokon Sound: The application the app cannot be opened.") || strings.Contains(log, f.Path("Applications")) {
		t.Errorf("the log: %s", log)
	}
}

// What a Mac needs is said at once, and the plan says it too.
func TestSoundOfAMacNeedsItsApp(t *testing.T) {
	if !aMac {
		t.Skip("a Mac's")
	}
	if _, err := os.Stat("/Applications/Rimokon.app/Contents/Helpers"); err == nil {
		t.Skip("this Mac has the app")
	}
	f := newFixture(t)
	for _, c := range []struct{ version, says string }{
		{"15.0", "casting this Mac's sound needs the Rimokon app in Applications, as new as this rimokon: brew install --cask eyadsibai/tap/rimokon"},
		{"14.1.2", "this Mac's sound can be cast from macOS 14.2 on, and this is 14.1.2; play the music's file or link instead"},
	} {
		f.Stub("sw_vers", "echo "+c.version)
		f.fails(c.says, "play", "--audio", "desktop")
		r := f.Rimokon("cast", "--plan", "--json", "--audio", "desktop")
		var plan object
		must(t, json.Unmarshal([]byte(r.Out), &plan))
		mediaEqual(t, []any{r.Code, plan["error"]}, []any{1, c.says})
	}
	f.macPlays()
	r := f.Rimokon("cast", "--plan", "--json", "--audio", "desktop")
	var plan object
	must(t, json.Unmarshal([]byte(r.Out), &plan))
	mediaEqual(t, []any{r.Code, text(obj(list(plan["targets"])[0])["mode"])}, []any{0, "convert"})
}
