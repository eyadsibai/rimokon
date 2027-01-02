package calls

import (
	"context"
	"encoding/json"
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
	newHome(t)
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

// Only what belongs to nobody and names nobody is the sound server's own. Anything else is an app, also one that
// says nothing of itself.
func TestWhatTheSoundServerRecordsForItself(t *testing.T) {
	for said, own := range map[string]bool{
		`{"client": null, "properties": {"media.name": "loopback input"}}`: true,
		`{"client": "n/a", "properties": {}}`:                              true, // pactl's own words where it has no null
		`{"client": "43", "properties": {}}`:                               false,
		`{"client": null, "properties": {"application.name": "Phone"}}`:    false,
	} {
		var s stream
		if err := json.Unmarshal([]byte(said), &s); err != nil {
			t.Fatal(err)
		}
		if s.own() != own {
			t.Errorf("%s: %t", said, s.own())
		}
	}
}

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
		{"a loopback of the sound server's own", []pactl.Stream{{Server: true}}, "", false},
		{"an app, and a noise filter in front of the microphone", []pactl.Stream{{Server: true}, phone}, "my-softphone", true},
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

// newHome has the settings in a folder of the test's own.
func newHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
}

// settingsAre writes these lines as the [calls] settings.
func settingsAre(t *testing.T, lines string) {
	t.Helper()
	file := config.ConfigFile()
	err := os.MkdirAll(filepath.Dir(file), 0o700)
	if err == nil {
		err = os.WriteFile(file+".new", []byte("[calls]\n"+lines+"\n"), 0o600)
	}
	if err == nil {
		err = os.Rename(file+".new", file)
	}
	if err != nil {
		t.Fatal(err)
	}
}

const on = "pause = true"

// following is a Watch that runs by the settings, with its waits a tenth of the real ones.
type following struct {
	t     *testing.T
	calls chan bool
	since chan time.Time // of the calls that began
	notes chan string
	ended chan struct{}
}

func follow(t *testing.T) *following {
	t.Helper()
	b, e, l, f, r, s := beginsAfter, endsAfter, lookEvery, firstRetry, lastRetry, settingsLook
	beginsAfter, endsAfter, lookEvery, firstRetry, lastRetry, settingsLook = b/10, e/10, l/10, f/10, r/10, s/100
	ctx, stop := context.WithCancel(t.Context())
	w := &following{t: t, calls: make(chan bool, 9), since: make(chan time.Time, 9), notes: make(chan string, 9), ended: make(chan struct{})}
	go func() {
		defer close(w.ended)
		Watch(ctx, Settings(), func(s string) { w.notes <- s }, func(on bool, since time.Time) {
			if on {
				w.since <- since
			}
			w.calls <- on
		})
	}()
	t.Cleanup(func() {
		stop()
		<-w.ended
		beginsAfter, endsAfter, lookEvery, firstRetry, lastRetry, settingsLook = b, e, l, f, r, s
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
	settingsAre(t, on)
	w := follow(t)
	until(t, "it listens", func() bool { return s.Asked("subscribe") == 1 })
	began := time.Now()
	s.Records(zoom)
	w.says(true)
	if since := <-w.since; since.Before(began) || time.Since(since) < beginsAfter {
		t.Errorf("the app records since %s after it did, and the call began %s later", since.Sub(began), time.Since(since))
	}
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
	settingsAre(t, on)
	s.Set(pactl.State{Streams: []pactl.Stream{zoom}, Silent: true})
	w := follow(t)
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
	for name, streams := range map[string][]pactl.Stream{"nobody": nil, "dictation": {{Program: "voxtype"}},
		"dictation through a noise filter": {{Program: "voxtype"}, {Server: true}}, "a loopback, to hear oneself": {{Server: true}}} {
		t.Run(name, func(t *testing.T) {
			s := server(t)
			settingsAre(t, on)
			s.Records(streams...)
			follow(t)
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
	settingsAre(t, on)
	s.Records(zoom)
	w := follow(t)
	w.says(true)
	s.Set(pactl.State{Gone: true})
	w.notesThat("can't see which apps record: pactl can't list source-outputs: Connection failure: Connection refused")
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

// pactl may come later, with the sound server's tools.
func TestWatchWithoutPactlForAWhile(t *testing.T) {
	s := server(t)
	settingsAre(t, on)
	tool := filepath.Join(os.Getenv("PATH"), Tool)
	if err := os.Rename(tool, tool+".away"); err != nil {
		t.Fatal(err)
	}
	s.Records(zoom)
	w := follow(t)
	w.notesThat("pactl isn't here, and only that says when this computer is on a call")
	if err := os.Rename(tool+".away", tool); err != nil {
		t.Fatal(err)
	}
	w.says(true)
}

// The settings count as they are now: nobody has to start the media keys again.
func TestWatchGoesByTheSettingsAsTheyAre(t *testing.T) {
	s := server(t)
	settingsAre(t, "")
	s.Records(zoom)
	w := follow(t)
	time.Sleep(5 * settingsLook)
	if n := s.Asked("source-outputs") + s.Asked("subscribe"); n != 0 {
		t.Errorf("it's off, and it has asked %d times", n)
	}
	settingsAre(t, on)
	w.says(true)
	settingsAre(t, on+"\nignore = ['zoom']")
	w.says(false)
	settingsAre(t, on+"\nonly = ['zoom']")
	w.says(true)
	settingsAre(t, "pause = false")
	w.says(false)
	asked := s.Asked("subscribe")
	time.Sleep(3 * firstRetry)
	if n := s.Asked("subscribe"); n != asked {
		t.Error("it's off, and it goes on listening")
	}
}

func TestTheSettingsAreReadWhenTheyChange(t *testing.T) {
	newHome(t)
	settingsAre(t, on)
	now := Settings()
	first := now()
	if !first.On() {
		t.Fatal("it's on, and it says no")
	}
	if now() != first {
		t.Error("it read the same file again")
	}
	file := config.ConfigFile()
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	// One from another generation of a system's own settings: as long, and with the same date
	settingsAre(t, "pause = nope")
	os.Chtimes(file, info.ModTime(), info.ModTime())
	if now() != first {
		t.Error("there's a mistake in the file, and it goes by something else than before")
	}
	settingsAre(t, "pause=false ")
	os.Chtimes(file, info.ModTime(), info.ModTime())
	if now().On() {
		t.Error("it's off, and it says that it's on")
	}
	settingsAre(t, on)
	if !now().On() {
		t.Error("it's on again, and it says no")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if now().On() {
		t.Error("the settings are gone, and it's on")
	}
}
