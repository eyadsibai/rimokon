package calls

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/sim/pactl"
)

// server is a sound server whose pactl is the only program on the PATH.
func server(t *testing.T) pactl.Server {
	t.Helper()
	dir := t.TempDir()
	self, err := os.Executable()
	if err == nil {
		err = os.Symlink(self, filepath.Join(dir, Tool))
	}
	if err != nil {
		t.Fatal(err)
	}
	s := pactl.Use(t, dir)
	t.Setenv("PATH", dir)
	t.Setenv(pactl.StateVariable, strings.TrimPrefix(s.Env(), pactl.StateVariable+"="))
	t.Setenv("LC_ALL", "de_DE.UTF-8") // in a language with a comma in its numbers, and words of its own
	return s
}

var (
	zoom  = pactl.Stream{Name: "ZOOM VoiceEngine", Program: "zoom"}
	phone = pactl.Stream{Name: "Phone", Program: "my-softphone"}
)

func anyApp(config.Recorder) bool { return true }

func TestRecording(t *testing.T) {
	s := server(t)
	for _, test := range []struct {
		name    string
		streams []pactl.Stream
		apps    string
		maybe   bool
	}{
		{"nobody", nil, "", false},
		{"one app", []pactl.Stream{zoom}, "zoom", true},
		{"two", []pactl.Stream{zoom, phone}, "zoom my-softphone", true},
		{"its recording is paused", []pactl.Stream{{Program: "zoom", Paused: true}}, "", true},
		{"what the computer plays", []pactl.Stream{{Program: "cava", Sound: true}}, "", true},
		{"there's no microphone", []pactl.Stream{{Program: "zoom", Nothing: true}}, "", true},
		{"one of them has the microphone", []pactl.Stream{{Program: "cava", Sound: true}, phone}, "my-softphone", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			s.Records(test.streams...)
			apps, maybe, err := Recording(t.Context(), anyApp)
			var names []string
			for _, a := range apps {
				names = append(names, a.Program)
			}
			if got := strings.Join(names, " "); err != nil || got != test.apps || maybe != test.maybe {
				t.Errorf("records: %q, maybe %t (%v)", got, maybe, err)
			}
		})
	}
	s.Records(pactl.Stream{Name: "Some Name", Program: "a-program", ID: "org.example.App"})
	apps, _, err := Recording(t.Context(), anyApp)
	if want := (config.Recorder{Name: "Some Name", Program: "a-program", ID: "org.example.App"}); err != nil || !slices.Equal(apps, []config.Recorder{want}) {
		t.Errorf("the app is %+v (%v)", apps, err)
	}
	asked := s.Asked("sources")
	if apps, maybe, err := Recording(t.Context(), func(config.Recorder) bool { return false }); apps != nil || maybe || err != nil {
		t.Errorf("none counts: %v, %t, %v", apps, maybe, err)
	}
	if s.Asked("sources") != asked {
		t.Error("it asked for the microphones, and no app counts")
	}
}

func TestASoundServerThatDoesntSay(t *testing.T) {
	s := server(t)
	for want, st := range map[string]pactl.State{
		"pactl can't list source-outputs: Connection failure: Connection refused": {Gone: true},
		"pactl can't list source-outputs: pactl: invalid option -- 'f'":           {Old: true},
	} {
		s.Set(st)
		if _, _, err := Recording(t.Context(), anyApp); err == nil || err.Error() != want {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
	t.Setenv("PATH", t.TempDir())
	if _, _, err := Recording(t.Context(), anyApp); err == nil || !strings.Contains(err.Error(), Tool) {
		t.Errorf("with no pactl: %v", err)
	}
}

func TestWhenACallBeginsAndIsOver(t *testing.T) {
	at := time.Now()
	after := func(d time.Duration) time.Time { return at.Add(d) }
	var c spell
	step := func(when time.Duration, found, changed, on bool, left time.Duration) {
		t.Helper()
		if got := c.look(found, after(when)); got != changed || c.on != on {
			t.Errorf("at %s: changed %t, on %t", when, got, c.on)
		}
		if got := c.left(after(when)); got != left {
			t.Errorf("at %s: %s left, not %s", when, got, left)
		}
	}
	step(0, false, false, false, 0)
	step(time.Second, true, false, false, beginsAfter)
	step(2*time.Second, false, false, false, 0) // it only tried the microphone
	step(3*time.Second, true, false, false, beginsAfter)
	step(4*time.Second, true, false, false, beginsAfter-time.Second)
	step(3*time.Second+beginsAfter, true, true, true, 0)
	step(time.Minute, true, false, true, 0)
	step(61*time.Second, false, false, true, endsAfter)
	step(62*time.Second, true, false, true, 0) // another microphone
	step(70*time.Second, false, false, true, endsAfter)
	step(70*time.Second+endsAfter, false, true, false, 0)
	step(80*time.Second+endsAfter, false, false, false, 0)
}

// following is a Watch that runs, with its waits a tenth of the real ones.
type following struct {
	t     *testing.T
	calls chan bool
	notes chan string
	stop  context.CancelFunc
	ended chan struct{}
}

func follow(t *testing.T, settings *config.Calls) *following {
	t.Helper()
	b, e, l, f, r := beginsAfter, endsAfter, lookEvery, firstRetry, lastRetry
	beginsAfter, endsAfter, lookEvery, firstRetry, lastRetry = b/10, e/10, l/10, f/10, r/10
	ctx, stop := context.WithCancel(t.Context())
	w := &following{t: t, calls: make(chan bool, 9), notes: make(chan string, 9), stop: stop, ended: make(chan struct{})}
	go func() {
		defer close(w.ended)
		Watch(ctx, settings, func(s string) { w.notes <- s }, func(on bool) { w.calls <- on })
	}()
	t.Cleanup(func() {
		stop()
		<-w.ended
		beginsAfter, endsAfter, lookEvery, firstRetry, lastRetry = b, e, l, f, r
	})
	return w
}

func (w *following) says(on bool) {
	w.t.Helper()
	select {
	case got := <-w.calls:
		if got != on {
			w.t.Fatalf("a call is on: %t", got)
		}
	case note := <-w.notes:
		w.t.Fatalf("it notes %q", note)
	case <-time.After(20 * time.Second):
		w.t.Fatalf("it never said that a call is on: %t", on)
	}
}

func (w *following) notesThat(what string) {
	w.t.Helper()
	select {
	case note := <-w.notes:
		if !strings.Contains(note, what) {
			w.t.Fatalf("it notes %q", note)
		}
	case <-time.After(20 * time.Second):
		w.t.Fatalf("it never noted %q", what)
	}
}

// until waits for something that the stand-in has written down.
func until(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !is(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it never came to this: " + what)
		}
	}
}

func TestWatchFollowsACall(t *testing.T) {
	s := server(t)
	w := follow(t, nil)
	until(t, "it listens", func() bool { return s.Asked("subscribe") == 1 })
	s.Records(zoom)
	w.says(true)
	s.Records()
	w.says(false)
	s.Records(pactl.Stream{Program: "voxtype"}, phone)
	w.says(true)
	s.Records(pactl.Stream{Program: "voxtype"}) // dictation goes on, and that's no call
	w.says(false)
}

// A call that was on before the media keys began counts, and so does one whose pause nobody tells of.
func TestWatchLooksByItself(t *testing.T) {
	s := server(t)
	s.Set(pactl.State{Streams: []pactl.Stream{zoom}, Silent: true})
	w := follow(t, nil)
	w.says(true)
	paused := zoom
	paused.Paused = true
	s.Set(pactl.State{Streams: []pactl.Stream{paused}, Silent: true})
	w.says(false)
	s.Set(pactl.State{Streams: []pactl.Stream{zoom}, Silent: true})
	w.says(true)
}

// Nothing is asked again and again while no app records, or only one that never counts.
func TestWatchIsQuietWithNobodyRecording(t *testing.T) {
	for name, streams := range map[string][]pactl.Stream{"nobody": nil, "dictation": {{Program: "voxtype"}}} {
		t.Run(name, func(t *testing.T) {
			s := server(t)
			s.Records(streams...)
			follow(t, nil)
			until(t, "it has looked twice, as it began", func() bool { return s.Asked("source-outputs") == 2 })
			time.Sleep(3 * lookEvery)
			if n := s.Asked("source-outputs"); n != 2 {
				t.Errorf("it has looked %d times", n)
			}
		})
	}
}

// The sound server goes, and comes back: a call that was on is still on, and is over when it says so.
func TestWatchWithoutTheSoundServerForAWhile(t *testing.T) {
	s := server(t)
	s.Records(zoom)
	w := follow(t, nil)
	w.says(true)
	s.Set(pactl.State{Gone: true})
	w.notesThat("can't see which apps record")
	until(t, "it has listened again", func() bool { return s.Asked("subscribe") > 2 })
	select {
	case on := <-w.calls:
		t.Fatalf("with no answer, it says that a call is on: %t", on)
	default:
	}
	s.Records()
	w.says(false)
	select {
	case note := <-w.notes:
		t.Errorf("it notes %q too", note)
	default:
	}
}

func TestWatchWithoutPactl(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	w := follow(t, nil)
	w.notesThat("pactl isn't here, and only that says when this computer is on a call")
	<-w.ended
}
