package microphone

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
	"github.com/eyadsibai/rimokon/core/internal/sim/recorder"
)

// a mic is a folder on the PATH with these recorders in it, and what they record.
type mic struct {
	t   *testing.T
	log string
}

func install(t *testing.T, names ...string) mic {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, n := range names {
		if err := os.Symlink(self, filepath.Join(dir, n)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	m := mic{t, filepath.Join(dir, "log")}
	t.Setenv("MIC_STUB_LOG", m.log)
	return m
}

// says has what's said, and what comes after it.
func (m mic) says(what []byte, then string) {
	m.t.Helper()
	file := filepath.Join(m.t.TempDir(), "said.pcm")
	if err := os.WriteFile(file, what, 0o600); err != nil {
		m.t.Fatal(err)
	}
	m.t.Setenv("MIC_STUB_SOUND", file)
	m.t.Setenv("MIC_STUB_THEN", then)
}

// ran are the recorders that recorded, in turn.
func (m mic) ran() (names []string) {
	m.t.Helper()
	log, err := recorder.ReadLog(m.log)
	if err != nil {
		m.t.Fatal(err)
	}
	for _, e := range log {
		if e.Argv != nil {
			names = append(names, e.Name)
		}
	}
	return names
}

// began waits until a recorder records, and is its process.
func (m mic) began() int {
	m.t.Helper()
	for range 1000 {
		if log, err := recorder.ReadLog(m.log); err == nil && len(log) > 0 {
			return log[0].PID
		}
		time.Sleep(10 * time.Millisecond)
	}
	m.t.Fatal("no recorder begins")
	return 0
}

// gone fails unless every recorder that ran has ended.
func (m mic) gone() {
	m.t.Helper()
	log, _ := recorder.ReadLog(m.log)
	for _, e := range log {
		if err := syscall.Kill(e.PID, 0); err == nil {
			m.t.Errorf("%s (%d) still records", e.Name, e.PID)
		}
	}
}

// quick makes the waits short, but for those that a test is about.
func quick(t *testing.T) {
	old := []time.Duration{tap, lastWords, firstSound, longest, endWait}
	tap, lastWords, firstSound, longest, endWait = 20*time.Millisecond, 20*time.Millisecond, 10*time.Second, 20*time.Second, 5*time.Second
	t.Cleanup(func() { tap, lastWords, firstSound, longest, endWait = old[0], old[1], old[2], old[3], old[4] })
}

// words are some sound, n bytes of it.
func words(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*31 + i/256)
	}
	return b
}

// all is what's recorded until it's over, and why that was.
func all(t *testing.T, r *Recording) ([]byte, error) {
	t.Helper()
	var out []byte
	for limit := time.After(15 * time.Second); ; {
		select {
		case b, more := <-r.Sound():
			if !more {
				return out, r.Err()
			}
			out = append(out, b...)
		case <-limit:
			t.Fatal("the recording never ends")
		}
	}
}

// Whichever recorder there is, and whatever its version, the sound is plain samples, and all of it comes: what it still
// held back when the person was done, too.
func TestRecord(t *testing.T) {
	for _, c := range []struct {
		name     string
		have     []string
		pipewire string
		uses     string
	}{
		{"both", []string{"pw-record", "arecord"}, "", "pw-record"},
		{"pw-record 1.2", []string{"pw-record"}, "1.2", "pw-record"},
		{"pw-record 0.3.65", []string{"pw-record"}, "0.3.65", "pw-record"},
		{"a pw-record that only writes files", []string{"pw-record", "arecord"}, "0.3.48", "arecord"},
		{"arecord alone", []string{"arecord"}, "", "arecord"},
	} {
		t.Run(c.name, func(t *testing.T) {
			quick(t)
			m, said := install(t, c.have...), words(30001)
			m.says(said, "")
			t.Setenv("MIC_STUB_PIPEWIRE", c.pipewire)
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
			if ran := m.ran(); !slices.Equal(ran, []string{c.uses}) {
				t.Errorf("%v recorded, want %s", ran, c.uses)
			}
			m.gone()
		})
	}
}

// Without one that runs, it's said what to install. A Mac has none to install.
func TestRecord_NoRecorder(t *testing.T) {
	install(t)
	if _, err := Record(); err == nil || err.Error() != missing("linux").Error() && err.Error() != missing("darwin").Error() {
		t.Errorf("no recorder: %v", err)
	}
	if got := missing("linux").Error(); !strings.HasPrefix(got, "recording what you say needs pw-record (PipeWire) or arecord (ALSA). Install one: ") || !strings.Contains(got, "alsa-utils") {
		t.Errorf("on Linux: %q", got)
	}
	if got := missing("darwin").Error(); got != "recording what you say needs pw-record or arecord, which a Mac doesn't have. It works on Linux" {
		t.Errorf("on a Mac: %q", got)
	}
}

// What goes wrong with a recorder, and what's said then.
func TestRecord_Trouble(t *testing.T) {
	said := words(20000)
	for _, c := range []struct {
		name     string
		have     []string
		env      []string
		sound    []byte // nil: none ever comes
		then     string
		finish   bool // the person is done as soon as there's sound
		comes    int
		says     string
		recorded []string
	}{
		{"PipeWire doesn't run, and ALSA does", []string{"pw-record", "arecord"}, []string{"MIC_STUB_FAILS=pw-record"}, said, "", true, len(said), "", []string{"arecord"}},
		{"neither works", []string{"pw-record", "arecord"}, []string{"MIC_STUB_FAILS=pw-record arecord"}, said, "", false, 0,
			"arecord failed: main:852: audio open error: No such file or directory", nil},
		{"PipeWire doesn't run", []string{"pw-record"}, []string{"MIC_STUB_FAILS=pw-record"}, said, "", false, 0,
			"pw-record failed: error: pw_context_connect() failed: Host is down. arecord (ALSA) may do it: " + installhint.Recorder.Hint(), nil},
		{"only a pw-record that writes files", []string{"pw-record"}, []string{"MIC_STUB_PIPEWIRE=0.3.48"}, said, "", false, 0,
			"this pw-record is too old, as it can only record to a file. arecord (ALSA) may do it: " + installhint.Recorder.Hint(), nil},
		{"no microphone", []string{"pw-record"}, nil, nil, "", false, 0, "no sound came from the microphone. Is one connected?", []string{"pw-record"}},
		{"muted", []string{"arecord"}, nil, make([]byte, 2*device.VoiceRate), "", true, 2 * device.VoiceRate,
			"only silence came from the microphone. Is it muted?", []string{"arecord"}},
		{"a quiet moment", []string{"arecord"}, nil, make([]byte, 8000), "", true, 8000, "", []string{"arecord"}},
		{"it's pulled out", []string{"pw-record"}, nil, said, "gone", false, len(said),
			"the recording ended early: pw-record failed: stream node 57 error: no target node available", []string{"pw-record"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			quick(t)
			firstSound = 300 * time.Millisecond
			m := install(t, c.have...)
			if c.sound != nil {
				m.says(c.sound, c.then)
			}
			for _, kv := range c.env {
				k, v, _ := strings.Cut(kv, "=")
				t.Setenv(k, v)
			}
			r, err := Record()
			if err != nil {
				t.Fatal(err)
			}
			var got []byte
			if c.finish {
				got = <-r.Sound()
				for len(got) < c.comes { // (pw-record's last part comes at its end)
					b, more := <-r.Sound()
					if !more {
						break
					}
					got = append(got, b...)
				}
				r.Finish()
			}
			rest, err := all(t, r)
			if len(got)+len(rest) != c.comes {
				t.Errorf("%d bytes came, want %d", len(got)+len(rest), c.comes)
			}
			if c.says == "" && err != nil || c.says != "" && (err == nil || err.Error() != c.says) {
				t.Errorf("it says %v, want %q", err, c.says)
			}
			r.Stop()
			if ran := m.ran(); !slices.Equal(ran, c.recorded) {
				t.Errorf("%v recorded, want %v", ran, c.recorded)
			}
			m.gone()
		})
	}
}

// Let go at once, it was a tap: nothing of it is sound, and there's nobody to send it to.
func TestRecord_ATap(t *testing.T) {
	quick(t)
	tap = 10 * time.Second
	m := install(t, "pw-record")
	m.says(words(20000), "noise")
	r, err := Record()
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	r.Finish()
	if got, err := all(t, r); len(got) != 0 || !errors.Is(err, ErrTap) {
		t.Errorf("%d bytes came, and %v", len(got), err)
	}
	r.Stop()
	m.gone()
}

// On a busy computer a recorder takes longer to begin than a tap lasts. A key that's up again by then was only tapped:
// there's nothing of what was said, and the TV isn't asked to listen to the quiet after it.
func TestRecord_LetGoBeforeTheRecorderBegins(t *testing.T) {
	quick(t)
	m := install(t, "pw-record")
	m.says(words(20000), "noise")
	t.Setenv("MIC_STUB_SLOW", "100ms")
	for range 20 { // (it mustn't be up to chance)
		r, err := Record()
		if err != nil {
			t.Fatal(err)
		}
		r.Finish()
		if got, err := all(t, r); len(got) != 0 || !errors.Is(err, ErrTap) {
			t.Fatalf("%d bytes came, and %v", len(got), err)
		}
	}
	m.gone()
}

// The last word is still on its way when the person is done, so it goes on for a moment.
func TestRecord_TheLastWord(t *testing.T) {
	quick(t)
	lastWords = 300 * time.Millisecond
	m := install(t, "arecord")
	m.says(words(4000), "noise")
	r, err := Record()
	if err != nil {
		t.Fatal(err)
	}
	<-r.Sound()
	done := time.Now()
	r.Finish()
	r.Finish()
	if _, err := all(t, r); err != nil {
		t.Error(err)
	}
	r.Stop()
	log, err := recorder.ReadLog(m.log)
	if err != nil || len(log) != 2 || log[1].End == "" {
		t.Fatalf("%+v, %v: it wasn't asked to end", log, err)
	}
	if on := log[1].At.Sub(done); on < lastWords {
		t.Errorf("it was ended %v after the person was done", on)
	}
}

// A recorder that ends by itself lost what was said last, also when the person is done by then. They're told.
func TestRecord_EndsByItselfAfterThePersonIsDone(t *testing.T) {
	for _, c := range []struct {
		name  string
		sound []byte // nil: none ever comes
		says  string
	}{
		{"while the last word is on its way", words(20000), "the recording ended early: arecord failed: signal: killed"},
		{"and recorded nothing", nil, "arecord failed: signal: killed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			quick(t)
			tap, lastWords = 0, time.Minute
			m := install(t, "arecord")
			if c.sound != nil {
				m.says(c.sound, "noise")
			}
			r, err := Record()
			if err != nil {
				t.Fatal(err)
			}
			if c.sound != nil {
				<-r.Sound()
			}
			pid := m.began()
			r.Finish()
			if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
				t.Fatal(err)
			}
			if _, err := all(t, r); err == nil || err.Error() != c.says {
				t.Errorf("it says %v, want %q", err, c.says)
			}
		})
	}
}

// The same when the TV takes its time: the person is done long before it has what was said until the microphone was gone.
func TestRecord_EndsByItselfBeforeTheTVHasIt(t *testing.T) {
	quick(t)
	tap, lastWords = 0, 300*time.Millisecond
	m, said := install(t, "arecord"), words(20000)
	m.says(said, "gone")
	r, err := Record()
	if err != nil {
		t.Fatal(err)
	}
	m.began()
	time.Sleep(50 * time.Millisecond) // (it's gone at once)
	r.Finish()
	time.Sleep(2 * lastWords)
	got, err := all(t, r)
	if want := "the recording ended early: arecord failed: stream node 57 error: no target node available"; len(got) != len(said) ||
		err == nil || err.Error() != want {
		t.Errorf("%d of %d bytes came, and %v", len(got), len(said), err)
	}
	m.gone()
}

// Nobody holds a key for that long: it ends by itself, and what was said counts.
func TestRecord_TooLong(t *testing.T) {
	quick(t)
	longest = 400 * time.Millisecond
	m := install(t, "pw-record")
	m.says(words(4096), "noise")
	r, err := Record()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := all(t, r); err != nil || len(got) < 4096 {
		t.Errorf("%d bytes came, and %v", len(got), err)
	}
	r.Stop()
	m.gone()
}

// Stop leaves no recorder behind, wherever it's at, and however it takes being asked.
func TestRecord_Stop(t *testing.T) {
	for _, c := range []struct {
		name, env string
		when      func(*Recording)
	}{
		{"before any sound", "MIC_STUB_SOUND=", func(*Recording) {}},
		{"while it records", "", func(r *Recording) { <-r.Sound() }},
		{"while nobody takes the sound", "", func(*Recording) { time.Sleep(100 * time.Millisecond) }},
		{"when it doesn't end", "MIC_STUB_STUBBORN=1", func(r *Recording) { <-r.Sound(); r.Finish() }},
	} {
		t.Run(c.name, func(t *testing.T) {
			quick(t)
			m := install(t, "pw-record")
			m.says(words(20000), "noise")
			if k, v, ok := strings.Cut(c.env, "="); ok {
				t.Setenv(k, v)
			}
			r, err := Record()
			if err != nil {
				t.Fatal(err)
			}
			c.when(r)
			began := time.Now()
			r.Stop()
			r.Stop()
			if took := time.Since(began); took > 3*time.Second {
				t.Errorf("it took %v", took)
			}
			if _, err := all(t, r); err != nil {
				t.Errorf("stopped, it says %v", err)
			}
			m.gone()
		})
	}
	t.Run("one that doesn't end when it's asked to is killed", func(t *testing.T) {
		quick(t)
		endWait = 200 * time.Millisecond
		m := install(t, "pw-record")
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
		r.Stop()
		m.gone()
	})
}

// ears is a TV that listens: what it hears, and how it takes it.
type ears struct {
	heard  []byte
	enough int   // after so many bytes it has heard enough
	fails  error // it can't listen
	asked  int
}

func (e *ears) Talk(ctx context.Context, sound <-chan []byte, listening func()) error {
	e.asked++
	if e.fails != nil {
		return e.fails
	}
	for first := true; ; first = false {
		select {
		case b, more := <-sound:
			if !more {
				return nil
			}
			if first {
				listening()
			}
			if e.heard = append(e.heard, b...); e.enough > 0 && len(e.heard) >= e.enough {
				return nil
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Talk: the TV hears what was recorded until the person is done, and it's said once that it listens.
func TestTalk(t *testing.T) {
	quick(t)
	m, said := install(t, "pw-record"), words(30000)
	m.says(said, "")
	tv, done, listens := &ears{}, make(chan struct{}), 0
	if err := Talk(t.Context(), tv, done, func() { listens++; close(done) }); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(tv.heard, said) || listens != 1 {
		t.Errorf("the TV heard %d of %d bytes, and it was said %d times that it listens", len(tv.heard), len(said), listens)
	}
	m.gone()
}

func TestTalk_Trouble(t *testing.T) {
	cant := device.Unsupported("listen to what you say")
	for _, c := range []struct {
		name string
		have []string
		tv   *ears
		env  string
		want func(error) bool
	}{
		{"the TV has heard enough", []string{"pw-record"}, &ears{enough: 1}, "", func(err error) bool { return err == nil }},
		{"the TV can't", []string{"pw-record"}, &ears{fails: cant}, "", func(err error) bool { return errors.Is(err, cant) }},
		{"the TV can't, and there's no recorder", nil, &ears{fails: cant}, "", func(err error) bool { return errors.Is(err, cant) }},
		{"the TV can't be reached, and there's no recorder", nil, &ears{fails: device.Errorf(device.ErrUnreachable, "gone")}, "",
			func(err error) bool { return strings.Contains(err.Error(), "recording what you say needs") }},
		{"no recorder", nil, &ears{}, "", func(err error) bool { return strings.Contains(err.Error(), "recording what you say needs") }},
		{"the recorder fails", []string{"pw-record"}, &ears{}, "MIC_STUB_FAILS=pw-record",
			func(err error) bool { return strings.Contains(err.Error(), "pw-record failed") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			quick(t)
			m := install(t, c.have...)
			m.says(words(20000), "noise")
			if k, v, ok := strings.Cut(c.env, "="); ok {
				t.Setenv(k, v)
			}
			err := Talk(t.Context(), c.tv, make(chan struct{}), func() {})
			if c.name == "the TV has heard enough" && err != nil || c.name != "the TV has heard enough" && err == nil || !c.want(err) || c.tv.asked != 1 {
				t.Errorf("%v, and the TV was asked %d times", err, c.tv.asked)
			}
			m.gone()
		})
	}
	t.Run("stopped", func(t *testing.T) {
		quick(t)
		m := install(t, "pw-record")
		m.says(words(20000), "noise")
		ctx, stop := context.WithCancel(t.Context())
		if err := Talk(ctx, &ears{}, make(chan struct{}), stop); !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
		m.gone()
	})
}

// What a recorder says last is what's told. It goes to the person's terminal, and does nothing to it.
func TestFailed(t *testing.T) {
	for _, c := range []struct {
		says string
		err  error
		want string
	}{
		{"Recording raw data\narecord: no \x1b[31mcard\x1b[0m\x07 here\n\n", errors.New("exit status 1"), "arecord failed: no [31mcard[0m here"},
		{" \n", errors.New("exit status 3"), "arecord failed: exit status 3"},
		{"", nil, "arecord failed: it recorded nothing"},
	} {
		if got := failed("arecord", []byte(c.says), c.err).Error(); got != c.want {
			t.Errorf("%q: it says %q, want %q", c.says, got, c.want)
		}
	}
}
