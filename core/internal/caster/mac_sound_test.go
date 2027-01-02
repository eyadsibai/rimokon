package caster

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWhatAMacNeedsForItsSound(t *testing.T) {
	both, own, old := t.TempDir(), t.TempDir(), t.TempDir()
	for _, dir := range []string{both, own} {
		if err := os.MkdirAll(filepath.Join(dir, macSoundApp), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(old, "Rimokon.app/Contents/MacOS"), 0o700); err != nil { // from before it had Rimokon Sound
		t.Fatal(err)
	}
	const none = "casting this Mac's sound needs the Rimokon app in Applications, as new as this rimokon: brew install --cask eyadsibai/tap/rimokon"
	tooOld := func(version string) string {
		return "this Mac's sound can be cast from macOS 14.2 on, and this is " + version + "; play the music's file or link instead"
	}
	for _, c := range []struct {
		version string
		folders []string
		app     string // whose folder has it
		says    string
	}{
		{"15.6.1", []string{both, own}, both, ""},
		{"14.2", []string{old, own}, own, ""},
		{"26.0", []string{own}, own, ""},
		{"", []string{own}, own, ""}, // it didn't say
		{"14.1.2", []string{both}, "", tooOld("14.1.2")},
		{"13.7", []string{old}, "", tooOld("13.7")},
		{"15.0", []string{old, t.TempDir()}, "", none},
	} {
		app, err := findMacSound(c.version, c.folders...)
		if want := filepath.Join(c.app, macSoundApp); c.app != "" && (app != want || err != nil) {
			t.Errorf("macOS %s: %s, %v; want %s", c.version, app, err, want)
		}
		if c.app == "" && (app != "" || err == nil || err.Error() != c.says) {
			t.Errorf("macOS %s: %s, %v; want %s", c.version, app, err, c.says)
		}
	}
}

// The Mac app is built with Rimokon Sound where it's looked for here, for the macOS that it's started on.
func TestTheMacAppHasRimokonSound(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile("../../../macos/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	build := read("build-app.sh")
	app, inside, _ := strings.Cut(macSoundApp, "/")
	at := 0 // what's inside an app is signed before it
	for _, text := range []string{"app=build/" + app + "\n", `sound="$app/` + inside + `"`, `cp "$bin/RimokonSound" "$sound/Contents/MacOS/RimokonSound"`,
		`cat > "$sound/Contents/Info.plist"`, "<key>CFBundleExecutable</key><string>RimokonSound</string>", "<key>LSMinimumSystemVersion</key><string>14.2</string>",
		"<key>LSUIElement</key><true/>", "<key>NSAudioCaptureUsageDescription</key><string>", `codesign --force --sign - "$sound"`, `codesign --force --sign - "$app"`} {
		n := strings.Index(build[at:], text)
		if n < 0 {
			t.Fatalf("build-app.sh lacks %s, or has it too early", text)
		}
		at += n
	}
	if !strings.Contains(read("Package.swift"), `.executableTarget(name: "RimokonSound", path: "Sources/Sound")`) {
		t.Error("Package.swift doesn't build it")
	}
	if main := read("Sources/Sound/main.swift"); !strings.Contains(main, "#available(macOS 14.2, *)") {
		t.Errorf("it's for another macOS: %s", main)
	}
}

// aMac is this computer as a Mac, for a conversion of its sound: its `open` does this, and its ffmpeg hands on
// what it reads. The test is Rimokon Sound: started waits until macOS is asked for that, and connect gives its
// end of the socket.
func aMac(t *testing.T, open string) (m *macSound, started func() (socket string), connect func() net.Conn) {
	t.Helper()
	cat, err := exec.LookPath("cat")
	if err != nil {
		t.Fatal(err)
	}
	bin, _ := tools(t, map[string]string{"open": open, "ffmpeg": "exec '" + cat + "'"})
	dir, err := os.MkdirTemp("", "mac") // short: a socket's path has a limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	started = func() (socket string) {
		t.Helper()
		asked := ""
		soon(t, "Rimokon Sound to be started", func() bool {
			ran, _ := os.ReadFile(filepath.Join(bin, "ran"))
			for _, asked = range strings.SplitAfter(string(ran), "\n") {
				if strings.HasPrefix(asked, "open ") && strings.HasSuffix(asked, "\n") {
					return true
				}
			}
			return false
		})
		path, ok := strings.CutPrefix(asked, "open -n -g /Applications/Rimokon.app/Contents/Helpers/Rimokon Sound.app --args ")
		if path = strings.TrimSpace(path); !ok || filepath.Dir(path) != dir {
			t.Fatalf("macOS was asked to %q", asked)
		}
		return path
	}
	return newMacSound("/Applications/"+macSoundApp, dir), started, func() net.Conn {
		t.Helper()
		c, err := net.Dial("unix", started())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
}

// cleared waits until nothing of it is left in the service's folder.
func (m *macSound) cleared(t *testing.T) {
	t.Helper()
	soon(t, "its socket to go", func() bool {
		left, err := os.ReadDir(m.dir)
		return err == nil && len(left) == 0
	})
}

// loud is this without its silence, which may come before any sound.
func loud(b []byte) []byte { return bytes.ReplaceAll(b, []byte{0}, nil) }

// part is as Rimokon Sound sends it.
func part(kind byte, body []byte) []byte {
	return append(binary.BigEndian.AppendUint32([]byte{kind}, uint32(len(body))), body...)
}

func quietLog(string, string) {}

// What the Mac plays goes through ffmpeg to the TV, until Rimokon Sound has gone. Then the cast is over, as a
// song is.
func TestAMacsSoundGoesToTheTV(t *testing.T) {
	m, _, connect := aMac(t, "")
	v := &Sent{Convert: m.conversion(Target{WAV: true})}
	_, get, log := serving(t, v)
	got := make(chan string)
	go func() {
		defer close(got)
		_, body := get("GET", v.StreamPath(0, 1))
		got <- body
	}()
	c := connect()
	one, two := bytes.Repeat([]byte{1, 2, 3, 4}, 3000), bytes.Repeat([]byte{5, 6, 7, 8}, 3000)
	c.Write(slices.Concat(part('s', one), part('s', nil), part('s', two)))
	c.Close()
	body := <-got
	if !strings.HasPrefix(body, "RIFF") || !bytes.Equal(loud([]byte(body)[44:]), slices.Concat(one, two)) {
		t.Errorf("the TV got %d bytes", len(body))
	}
	if v.Failed() || !v.Done() || v.gaveUp(computerSound, nil) != nil || log() != "" {
		t.Errorf("failed: %v, done: %v, why: %v, log: %s", v.Failed(), v.Done(), v.gaveUp(computerSound, nil), log())
	}
	m.cleared(t)
}

func TestAMacsSoundIsWhatFFmpegReads(t *testing.T) {
	m := newMacSound("", "")
	want := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-f", "s16le", "-ar", "48000", "-ac", "2", "-i", "pipe:0", "-flush_packets", "1",
		"-map", "0:a:0", "-vn", "-c:a", "libmp3lame", "-b:a", "320k", "-ar", "48000", "-ac", "2", "-f", "mp3", "pipe:1"}
	for _, target := range []Target{{}, {Speakers: &plainFormats}} { // speakers get it as a TV does, and not as a file
		c := m.conversion(target)
		if got := c.Args(0, false); !slices.Equal(got, want) || c.isFile() {
			t.Errorf("%q", got)
		}
	}
}

// While Rimokon Sound starts, or the Mac plays nothing, silence goes out for as long as that lasts, so that the
// TV goes on. What a TV missed while it was paused is over.
func TestAMacThatPlaysNothing(t *testing.T) {
	m, _, connect := aMac(t, "")
	s := m.open(t.Context(), quietLog)
	buf := make([]byte, macSoundRate*macSoundFrame)
	read := func() []byte {
		t.Helper()
		n, err := s.Read(buf)
		if err != nil || n == 0 || n%macSoundFrame != 0 {
			t.Fatalf("%d bytes, %v", n, err)
		}
		return buf[:n]
	}
	silence := func(what string, least time.Duration) {
		t.Helper()
		got := read()
		long := time.Duration(len(got)/macSoundFrame) * time.Second / macSoundRate
		if long < least-time.Millisecond || long > 2*lull || len(loud(got)) > 0 {
			t.Errorf("%s: %s of silence, want %s to %s", what, long, least, 2*lull)
		}
	}
	sound := func(want ...byte) {
		t.Helper()
		got := read()
		for len(loud(got)) == 0 { // it's on its way
			got = read()
		}
		if !bytes.Equal(got, want) {
			t.Errorf("then %v, want %v", got, want)
		}
	}
	silence("before it's there", lull)
	c := connect()
	silence("before it hears anything", lull)
	c.Write(part('s', []byte{1, 2, 3, 4}))
	sound(1, 2, 3, 4)
	silence("after a sound", lull)
	s.upTo = time.Now().Add(-time.Hour)
	silence("after an hour's pause", 2*lull)
	c.Write(part('s', []byte{5, 6, 7, 8, 9})) // less than a whole sample at its end is none
	sound(5, 6, 7, 8)
}

// A cast that's stopped ends Rimokon Sound, whether it has connected by then or not.
func TestAMacsSoundIsStopped(t *testing.T) {
	stopped := errors.New("stopped")
	for when, connects := range map[string]bool{"while it's heard": true, "before it's there": false} {
		t.Run(when, func(t *testing.T) {
			m, started, connect := aMac(t, "")
			ctx, stop := context.WithCancelCause(t.Context())
			ended := make(chan error, 1)
			go func() {
				_, err := m.conversion(Target{}).run(ctx, nil, io.Discard, 0, quietLog)
				ended <- err
			}()
			if connects {
				c := connect()
				c.Write(part('s', []byte{1, 2, 3, 4}))
				stop(stopped)
				isOver(t, c)
			} else {
				started()
				stop(stopped)
			}
			if err := <-ended; err != stopped || m.why.Load() != nil {
				t.Errorf("ended with %v, and %v", err, m.why.Load())
			}
			m.cleared(t)
		})
	}
}

// isOver waits until this end of Rimokon Sound's is told that nobody listens any more: then it ends.
func isOver(t *testing.T, c net.Conn) {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(20 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("Rimokon Sound goes on: %v", err)
	}
}

// overByNow is a context that's over when it's asked, and hasn't told who waits for it yet.
type overByNow struct{ context.Context }

func (overByNow) Err() error { return context.Canceled }

// So does a stop in the very moment that it connects.
func TestAMacsSoundIsStoppedAsItConnects(t *testing.T) {
	m, _, connect := aMac(t, "")
	ended := make(chan error, 1)
	go func() { ended <- m.receive(overByNow{t.Context()}, quietLog, nil) }()
	isOver(t, connect())
	if err := <-ended; err != io.EOF || m.why.Load() != nil {
		t.Errorf("ended with %v, and %v", err, m.why.Load())
	}
}

func TestAMacWithoutItsSound(t *testing.T) {
	const start = "can't get this Mac's sound: Rimokon Sound didn't start. Open the Rimokon app once and try again, or see: rimokon logs"
	for _, c := range []struct {
		name, open string
		wait       time.Duration
		sends      []byte
		says, logs string
	}{
		{"macOS refuses to open it", `echo "$3 can't be opened" >&2; exit 1`, time.Minute, nil, start, "WARN macOS didn't open Rimokon Sound: the app can't be opened"},
		{"it never connects", "", 50 * time.Millisecond, nil, start, ""},
		{"Core Audio refuses", "", time.Minute, part('e', []byte("AudioDeviceStart said\n2003329396")),
			"can't get this Mac's sound: AudioDeviceStart said 2003329396", ""},
		{"without saying why", "", time.Minute, part('e', nil), "can't get this Mac's sound: macOS didn't say why", ""},
		{"it's another program", "", time.Minute, []byte("GET / HTTP/1.1\r\n\r\n"), "can't get this Mac's sound: Rimokon Sound said something odd", ""},
		{"it breaks down at once", "", time.Minute, []byte{}, "can't get this Mac's sound: Rimokon Sound ended before it heard anything", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, _, connect := aMac(t, c.open)
			m.wait = c.wait
			v := &Sent{Convert: m.conversion(Target{})}
			_, get, log := serving(t, v)
			ended := make(chan bool)
			go func() {
				defer close(ended)
				get("GET", v.StreamPath(0, 1))
			}()
			if c.sends != nil {
				rimokonSound := connect()
				rimokonSound.Write(c.sends)
				rimokonSound.Close()
			}
			<-ended
			if why := v.gaveUp(computerSound, nil); !v.Failed() || v.Done() || why == nil || why.Message != c.says {
				t.Errorf("failed: %v, done: %v, why: %v", v.Failed(), v.Done(), why)
			}
			if log() != c.logs {
				t.Errorf("log: %s", log())
			}
		})
	}
}

// macOS gives silence, and no error, to an app that may not record. So that's said once nothing else has come
// for a while, and no longer than that.
func TestAMacThatGivesOnlySilence(t *testing.T) {
	m, _, connect := aMac(t, "")
	m.quiet = 10 * time.Millisecond
	v := &Sent{Convert: m.conversion(Target{})}
	_, get, log := serving(t, v)
	ended := make(chan bool)
	go func() {
		defer close(ended)
		get("GET", v.StreamPath(0, 1))
	}()
	c := connect()
	c.Write(part('s', make([]byte, 400)))
	soon(t, "it to say so", func() bool {
		return strings.Contains(v.onlySilence(), "allow Rimokon Sound in System Settings > Privacy & Security > Screen & System Audio Recording")
	})
	c.Write(part('s', []byte{0, 0, 1, 0}))
	soon(t, "it to say no more", func() bool { return v.onlySilence() == "" })
	c.Close()
	<-ended
	if want := "WARN only silence has come from this Mac: nothing plays, or Rimokon Sound may not record it"; log() != want {
		t.Errorf("log: %s", log())
	}
	if (&Sent{File: "a.mp3"}).onlySilence() != "" || (&Sent{Convert: &Conversion{}}).onlySilence() != "" || (*Sent)(nil).onlySilence() != "" {
		t.Error("so does something else")
	}
}

// Whoever asks what plays is told it, on one TV and on several. Anything else that there is to say goes first.
func TestStatusSaysThatAMacGivesOnlySilence(t *testing.T) {
	mac := newMacSound("", "")
	mac.silent.Store(true)
	silence := mac.conversion(Target{})
	k := newTable(t)
	k.do("play", on("192.0.2.1"), k.film("a.mp4"))
	k.settle()
	k.tvs["192.0.2.1"].say = looked{state: "PLAYING"}
	k.after(graceLoad)
	says := func(want string) {
		t.Helper()
		if got := text(k.Status().State.Get("message")); got != want {
			t.Errorf("it says %q, want %q", got, want)
		}
	}
	says("")
	k.attempt.sent.Convert = silence
	says(mac.onlySilence())
	k.message = "The TV is slow"
	says("The TV is slow")
	k.message, k.state = "", "paused"
	says("")

	w, to := newWall(t, "a lg", "b sony")
	w.do("play", to, w.film("a.mp4"))
	w.states("a playing", "b playing")
	w.group.mu.Lock()
	w.group.formats[false].sent.Convert = silence // DLNA's
	w.group.mu.Unlock()
	if got := text(w.Status().State.Get("message")); got != mac.onlySilence() {
		t.Errorf("a broadcast says %q", got)
	}
}
