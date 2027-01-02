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
		if waits && took < appWait || took > 30*time.Second {
			t.Errorf("%s took %v, and should wait: %v", what, took, waits)
		}
	}
	for _, what := range []string{"the first status", "the second", "the third"} {
		status(what, true)
	}
	status("the fourth", false)
	status("the fifth", false)
	notes := silentNotes(t)
	if len(notes) != 1 {
		t.Fatalf("notes %v, want one", notes)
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
		for range silentTimes {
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
			if st, _ := s.Status(bg); st.App != "" || time.Since(start) > 30*time.Second {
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
			if st, _ := s.Status(ctx); st.Power != "Active" || time.Since(start) > 30*time.Second {
				t.Errorf("%+v after %v", st, time.Since(start))
			}
			if notes := silentNotes(t); len(notes) != 0 {
				t.Errorf("notes %v", notes)
			}
		})
	}
}
