//go:build linux || darwin

package microphone

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/macsound"
	"github.com/eyadsibai/rimokon/core/internal/sim/recorder"
)

// aMac has this computer be one, with the Rimokon app. Its open and the small app inside that are stand-ins.
func aMac(t *testing.T) mic {
	t.Helper()
	quick(t)
	m := install(t, "open")
	system(t, true)
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, "Applications", macsound.App), 0o700); err != nil {
		t.Fatal(err)
	}
	return m
}

// left waits until no Rimokon Sound is there any more: it isn't this program's child, and ends a moment later. Nor is there
// anything in the folder for temporary files.
func (m mic) left() {
	m.t.Helper()
	log, _ := recorder.ReadLog(m.log)
	for _, e := range log {
		soon(m.t, fmt.Sprintf("the end of %s (%d)", e.Name, e.PID), func() bool {
			stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", e.PID)) // (a Mac has none)
			return syscall.Kill(e.PID, 0) != nil || err == nil && strings.Contains(string(stat), ") Z ")
		})
	}
	soon(m.t, "its socket's folder to go", func() bool {
		left, err := filepath.Glob(filepath.Join(os.TempDir(), "rimokon-voice-*"))
		return err == nil && left == nil
	})
}

func soon(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !is(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("waited in vain for " + what)
		}
	}
}

// temporary has a folder of this test's own for temporary files. It's short, as a socket's path has a limit.
func temporary(t *testing.T) {
	t.Helper()
	dir, err := os.MkdirTemp("", "mic")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("TMPDIR", dir)
}

// All of what's said comes, and what the app held back when the person was done too. Other recorders on a Mac aren't used.
func TestOnAMac(t *testing.T) {
	temporary(t)
	m, said := aMac(t), words(30001)
	m.says(said, "")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(self, filepath.Join(os.Getenv("PATH"), "pw-record")); err != nil {
		t.Fatal(err)
	}
	r, err := Record()
	if err != nil {
		t.Fatal(err)
	}
	got := <-r.Sound()
	r.Finish()
	rest, err := all(t, r)
	if got = append(got, rest...); err != nil || !bytes.Equal(got, said) {
		t.Errorf("%d of %d bytes came, and %v", len(got), len(said), err)
	}
	r.Stop()
	if ran := m.ran(); !slices.Equal(ran, []string{recorder.RimokonSound}) {
		t.Errorf("%v recorded", ran)
	}
	m.left()
}

// Without the app it's said how to get it.
func TestOnAMac_WithoutTheApp(t *testing.T) {
	if macsound.Find("/Applications") != "" {
		t.Skip("this Mac has the Rimokon app")
	}
	aMac(t)
	t.Setenv("HOME", t.TempDir())
	const want = "recording what you say needs the Rimokon app in Applications, as new as this rimokon: brew install --cask eyadsibai/tap/rimokon"
	if _, err := Record(); err == nil || err.Error() != want {
		t.Errorf("it says %v, want %s", err, want)
	}
}

// What goes wrong there, and what's said then.
func TestOnAMac_Trouble(t *testing.T) {
	said := words(20000)
	for _, c := range []struct {
		name   string
		env    string
		sound  []byte // nil: none ever comes
		then   string
		finish bool // the person is done as soon as all of it has come
		comes  int
		says   string
	}{
		{"it may not use the microphone", "MIC_STUB_WHY=Rimokon Sound may not use the microphone. Allow it", said, "", false, 0,
			"Rimokon Sound may not use the microphone. Allow it"},
		{"it says more than fits a line", "MIC_STUB_WHY= AVFoundation\x1b[31m\nsaid\x07 " + strings.Repeat("no", 500), said, "", false, 0,
			("AVFoundation[31m said " + strings.Repeat("no", 500))[:300]},
		{"it says nothing", "MIC_STUB_WHY= ", said, "", false, 0, "Rimokon Sound didn't say why there's no sound"},
		{"macOS doesn't open it", "MIC_STUB_FAILS=open", said, "", false, 0, "macOS didn't open Rimokon Sound: " +
			"_LSOpenURLsWithCompletionHandler() failed for the application the app with error -10810. Open the Rimokon app once, then try again"},
		{"it breaks down", "MIC_STUB_FAILS=RimokonSound", said, "", false, 0, "Rimokon Sound ended by itself. Try again"},
		{"no microphone answers", "", nil, "", false, 0, "no sound came from the microphone. Is one connected?"},
		{"muted", "", make([]byte, 2*device.VoiceRate), "", true, 2 * device.VoiceRate, "only silence came from the microphone. Is it muted?"},
		{"it's pulled out", "", said, "gone", false, len(said), "the recording ended early: the microphone was disconnected"},
		{"it breaks down in the middle of a word", "", said, "crash", false, len(said), "the recording ended early: Rimokon Sound ended by itself. Try again"},
		{"it's one of another Rimokon", "", said, "odd", false, len(said), "the recording ended early: " +
			"Rimokon Sound said something odd. The Rimokon app has to be as new as this rimokon"},
	} {
		t.Run(c.name, func(t *testing.T) {
			temporary(t)
			m := aMac(t)
			if c.sound != nil {
				m.says(c.sound, c.then)
			}
			if k, v, ok := strings.Cut(c.env, "="); ok {
				t.Setenv(k, v)
			}
			if c.sound == nil {
				firstSound = 300 * time.Millisecond
			}
			r, err := Record()
			if err != nil {
				t.Fatal(err)
			}
			var got []byte
			for c.finish && len(got) < c.comes-1500 { // (what it holds back comes at its end)
				got = append(got, <-r.Sound()...)
			}
			if c.finish {
				r.Finish()
			}
			rest, err := all(t, r)
			if len(got)+len(rest) != c.comes {
				t.Errorf("%d bytes came, want %d", len(got)+len(rest), c.comes)
			}
			if err == nil || err.Error() != c.says {
				t.Errorf("it says %v, want %q", err, c.says)
			}
			r.Stop()
			m.left()
		})
	}
}

// The socket finds another place when TMPDIR isn't there, or is too long for a socket's path. That's left tidy too.
func TestOnAMac_TMPDIR(t *testing.T) {
	long := filepath.Join(t.TempDir(), strings.Repeat("long", 25))
	if err := os.Mkdir(long, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, dir := range map[string]string{"it isn't there": filepath.Join(long, "nowhere"), "it's too long": long} {
		t.Run(name, func(t *testing.T) {
			m, said := aMac(t), words(9000)
			m.says(said, "gone")
			before, _ := filepath.Glob("/tmp/rimokon-voice-*")
			t.Setenv("TMPDIR", dir)
			r, err := Record()
			if err != nil {
				t.Fatal(err)
			}
			if got, err := all(t, r); !bytes.Equal(got, said) {
				t.Errorf("%d of %d bytes came, and %v", len(got), len(said), err)
			}
			r.Stop()
			m.left()
			soon(t, "the other place to be tidy", func() bool {
				now, _ := filepath.Glob("/tmp/rimokon-voice-*")
				return slices.Equal(now, before)
			})
		})
	}
}

// macOS may take a while to start it, the first time above all. That doesn't count for the microphone's first sound.
func TestOnAMac_ASlowStart(t *testing.T) {
	temporary(t)
	m, said := aMac(t), words(9000)
	firstSound = 200 * time.Millisecond
	m.says(said, "")
	t.Setenv("MIC_STUB_SLOW", "600ms")
	r, err := Record()
	if err != nil {
		t.Fatal(err)
	}
	got := <-r.Sound()
	r.Finish()
	rest, err := all(t, r)
	if got = append(got, rest...); err != nil || !bytes.Equal(got, said) {
		t.Errorf("%d of %d bytes came, and %v", len(got), len(said), err)
	}
	m.left()

	// But it has to start at last
	startWait = 50 * time.Millisecond
	if r, err = Record(); err != nil {
		t.Fatal(err)
	}
	if _, err := all(t, r); err == nil || err.Error() != "Rimokon Sound didn't start. Open the Rimokon app once, then try again. It has to be as new as this rimokon" {
		t.Errorf("it says %v", err)
	}
	m.left()
}

// Until it records, what's said is lost. So a person who's done before that is told to wait for the TV.
func TestOnAMac_DoneBeforeItRecords(t *testing.T) {
	const want = "Rimokon Sound was still starting. Try again, and talk once the TV listens"
	for name, env := range map[string]string{"it isn't there yet": "MIC_STUB_SLOW=2s", "nor is the microphone": "MIC_STUB_SOUND="} {
		t.Run(name, func(t *testing.T) {
			temporary(t)
			m := aMac(t)
			tap = time.Millisecond // they hold it for longer than that
			m.says(words(9000), "")
			k, v, _ := strings.Cut(env, "=")
			t.Setenv(k, v)
			r, err := Record()
			if err != nil {
				t.Fatal(err)
			}
			if k == "MIC_STUB_SOUND" {
				m.began()
			}
			time.Sleep(50 * tap)
			began := time.Now()
			r.Finish()
			if got, err := all(t, r); len(got) != 0 || err == nil || err.Error() != want {
				t.Errorf("%d bytes came, and %v", len(got), err)
			}
			if took := time.Since(began); took > time.Second {
				t.Errorf("it's told after %v", took)
			}
			m.left()
		})
	}
}

// A tap is a tap there too, and a Rimokon Sound that starts after it records nothing.
func TestOnAMac_ATap(t *testing.T) {
	temporary(t)
	m := aMac(t)
	tap = 10 * time.Second
	m.says(words(9000), "noise")
	t.Setenv("MIC_STUB_SLOW", "100ms")
	r, err := Record()
	if err != nil {
		t.Fatal(err)
	}
	r.Finish()
	if got, err := all(t, r); len(got) != 0 || !errors.Is(err, ErrTap) {
		t.Errorf("%d bytes came, and %v", len(got), err)
	}
	r.Stop()
	time.Sleep(200 * time.Millisecond)
	if ran := m.ran(); ran != nil {
		t.Errorf("%v recorded", ran)
	}
	m.left()
}

// Stop ends it wherever it's at, and however it takes being asked.
func TestOnAMac_Stop(t *testing.T) {
	for _, c := range []struct {
		name, env string
		when      func(mic, *Recording)
	}{
		{"before it's there", "MIC_STUB_SLOW=100ms", func(mic, *Recording) {}},
		{"before any sound", "MIC_STUB_SOUND=", func(m mic, _ *Recording) { m.began() }},
		{"while it records", "", func(_ mic, r *Recording) { <-r.Sound() }},
		{"while nobody takes the sound", "", func(m mic, _ *Recording) { m.began() }},
		{"when it doesn't end", "MIC_STUB_STUBBORN=1", func(_ mic, r *Recording) { <-r.Sound(); r.Finish() }},
	} {
		t.Run(c.name, func(t *testing.T) {
			temporary(t)
			m := aMac(t)
			m.says(words(20000), "noise")
			if k, v, ok := strings.Cut(c.env, "="); ok {
				t.Setenv(k, v)
			}
			r, err := Record()
			if err != nil {
				t.Fatal(err)
			}
			c.when(m, r)
			began := time.Now()
			r.Stop()
			if took := time.Since(began); took > 3*time.Second {
				t.Errorf("it took %v", took)
			}
			if _, err := all(t, r); err != nil {
				t.Errorf("stopped, it says %v", err)
			}
			m.left()
		})
	}
	t.Run("one that doesn't end when it's asked to is hung up on", func(t *testing.T) {
		temporary(t)
		m := aMac(t)
		endWait = 200 * time.Millisecond
		m.says(words(20000), "noise")
		t.Setenv("MIC_STUB_STUBBORN", "1")
		r, err := Record()
		if err != nil {
			t.Fatal(err)
		}
		<-r.Sound()
		r.Finish()
		if _, err := all(t, r); err != nil {
			t.Error(err)
		}
		m.left()
	})
}
