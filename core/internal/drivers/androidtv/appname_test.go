package androidtv

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// silentNotes are the notes kept of TVs that don't say their app.
func silentNotes(t *testing.T) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(config.StateDir(), "androidtv-silent-*"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// noted is when a note was written.
func noted(t *testing.T, note string) time.Time {
	t.Helper()
	st, err := os.Stat(note)
	if err != nil {
		t.Fatal(err)
	}
	return st.ModTime()
}

// atOnce is long for a status that doesn't wait for the app, on a busy computer too. But it's shorter than the 16 seconds
// after which the simulator, which says nothing by itself, counts as gone: that would end the wait as well.
const atOnce = 10 * time.Second

// A TV that never says its app is waited for in three statuses, and then in one every ten minutes.
func TestATVThatNeverSaysItsApp(t *testing.T) {
	sim, d := aTV(t, nil)
	set(t, sim, map[string]any{"app": ""})
	settleWait = 2 * time.Minute
	status := func(what string, waits bool) {
		t.Helper()
		appWait = time.Minute
		if waits {
			appWait = 150 * time.Millisecond
		}
		s := open(t, d)
		defer s.Close()
		start := time.Now()
		st, err := s.Status(bg)
		took := time.Since(start)
		if err != nil || st.App != "" {
			t.Errorf("%s: %+v %v", what, st, err)
		}
		if waits && took < appWait || took > atOnce {
			t.Errorf("%s took %v, and should wait: %v", what, took, waits)
		}
	}
	for _, what := range []string{"the first status", "the second", "the third"} {
		status(what, true)
	}
	notes := silentNotes(t)
	if len(notes) != 1 {
		t.Fatalf("notes %v, want one", notes)
	}
	since := noted(t, notes[0])
	status("the fourth", false)
	status("the fifth", false)
	if now := noted(t, notes[0]); !now.Equal(since) { // (the app asks every few seconds, and it would never wait again)
		t.Errorf("the statuses that didn't wait put the next one that does off by %v", now.Sub(since))
	}
	for what, at := range map[string]time.Time{"a note that has had its time": time.Now().Add(-silentFor), "one from the future": time.Now().Add(time.Hour)} {
		if err := os.Chtimes(notes[0], at, at); err != nil {
			t.Fatal(err)
		}
		status("with "+what, true)
		status("after one with "+what, false)
	}
	// It said its app, to whichever command asked: the next statuses wait again
	for what, ask := range map[string]func(*session) string{
		"status":     func(s *session) string { st, _ := s.Status(bg); return st.App },
		"foreground": func(s *session) string { a, _ := s.Foreground(bg); return a.ID },
	} {
		set(t, sim, map[string]any{"app": "com.netflix.ninja"})
		s := open(t, d)
		if got := ask(s); got != "com.netflix.ninja" {
			t.Errorf("%s: %q", what, got)
		}
		s.Close()
		if left := silentNotes(t); len(left) != 0 {
			t.Errorf("after %s, notes left: %v", what, left)
		}
		set(t, sim, map[string]any{"app": ""})
		for range 3 {
			status("once it had said it to "+what, true)
		}
	}
}

// A TV that can't say its app now isn't waited for, and nothing is noted about it.
func TestAStatusThatDoesntWaitForTheApp(t *testing.T) {
	for what, changes := range map[string]map[string]any{
		"in standby":                           {"power": "standby"},
		"a remote service without the feature": {"features": 1 | 2 | 32 | 64 | 512},
	} {
		t.Run(what, func(t *testing.T) {
			sim, d := aTV(t, nil)
			settleWait, appWait = 2*time.Minute, time.Minute
			set(t, sim, map[string]any{"app": ""})
			set(t, sim, changes)
			s := open(t, d)
			defer s.Close()
			start := time.Now()
			if st, _ := s.Status(bg); st.App != "" || time.Since(start) > atOnce {
				t.Errorf("%+v after %v", st, time.Since(start))
			}
			if notes := silentNotes(t); len(notes) != 0 {
				t.Errorf("notes %v", notes)
			}
		})
	}
}

// A status cut short by Ctrl-C, or by a TV that went away, ends at once. It says nothing about the TV.
func TestAStatusCutShortNotesNothing(t *testing.T) {
	for what, cut := range map[string]func(cancel func(), gone func()){
		"Ctrl-C":               func(cancel, _ func()) { cancel() },
		"the connection's end": func(_, gone func()) { gone() },
	} {
		t.Run(what, func(t *testing.T) {
			sim, d := aTV(t, nil)
			settleWait, appWait = 2*time.Minute, time.Minute
			set(t, sim, map[string]any{"app": ""})
			s := open(t, d)
			defer s.Close()
			ctx, cancel := context.WithCancel(bg)
			defer cancel()
			time.AfterFunc(50*time.Millisecond, func() { cut(cancel, func() { sim.Close() }) })
			start := time.Now()
			if st, _ := s.Status(ctx); st.Power != "Active" || time.Since(start) > atOnce {
				t.Errorf("%+v after %v", st, time.Since(start))
			}
			if notes := silentNotes(t); len(notes) != 0 {
				t.Errorf("notes %v", notes)
			}
		})
	}
}

// Whatever became of the note, a status still says how the TV is. One that can't be read counts as none, and one that
// can't be written costs the next status its wait again.
func TestADamagedNote(t *testing.T) {
	has := func(text string) func(string) error {
		return func(note string) error { return os.WriteFile(note, []byte(text), 0o600) }
	}
	for what, c := range map[string]struct {
		damage func(note string) error
		waits  bool
		after  int // two statuses later
	}{
		"empty":          {has(""), true, 2},
		"not a number":   {has("3\x00\xff"), true, 2},
		"less than none": {has("-7"), true, 2},
		"far too many":   {has("99999999999999999999"), false, 3},
		"a folder":       {func(note string) error { return os.Mkdir(note, 0o700) }, true, 0},
		"nowhere to write it": {func(note string) error {
			if err := os.RemoveAll(filepath.Dir(note)); err != nil {
				return err
			}
			return has("")(filepath.Dir(note))
		}, true, 0},
	} {
		t.Run(what, func(t *testing.T) {
			sim, d := aTV(t, nil)
			set(t, sim, map[string]any{"app": ""})
			settleWait, appWait = 2*time.Minute, 150*time.Millisecond
			if !c.waits {
				appWait = time.Minute
			}
			s := open(t, d)
			defer s.Close()
			note := s.silentNote()
			if err := c.damage(note); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				start := time.Now()
				st, err := s.Status(bg)
				if took := time.Since(start); err != nil || st.Power != "Active" || st.App != "" || c.waits && took < appWait || took > atOnce {
					t.Errorf("%+v %v after %v, and should wait: %v", st, err, took, c.waits)
				}
			}
			if n := silentBefore(note); n != c.after {
				t.Errorf("two statuses later it counts %d without the app, want %d", n, c.after)
			}
		})
	}
}
