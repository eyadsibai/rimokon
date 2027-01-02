package command

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func sh(t *testing.T, ctx context.Context, script, input string) (Result, error) {
	t.Helper()
	return Run(ctx, []string{"/bin/sh", "-c", script}, os.Environ(), input)
}

func TestRun(t *testing.T) {
	for _, c := range []struct {
		script, input string
		want          Result
	}{
		{"cat; echo no >&2; exit 3", "a link\n", Result{3, "a link\n", "no\n"}},
		{"cat", "", Result{0, "", ""}}, // nothing on stdin, and not the server's own
		{"kill -9 $$", "", Result{-9, "", ""}},
		{`printf 'a\377b'`, "", Result{0, "a\ufffdb", ""}},
		{"exit 0", strings.Repeat("x", 1<<20), Result{0, "", ""}}, // it doesn't read it
	} {
		if got, err := sh(t, context.Background(), c.script, c.input); err != nil || got != c.want {
			t.Errorf("%q: %+v, %v; want %+v", c.script, got, err, c.want)
		}
	}
	_, err := Run(context.Background(), []string{"/nowhere/rimokon"}, nil, "")
	if err == nil || Why(err) != "No such file or directory" {
		t.Errorf("a command that isn't there: %v", err)
	}
}

// A command that's no longer wanted ends with all it started, one that ignores TERM too, and one
// that's left behind by a command that ends at once.
func TestStopped(t *testing.T) {
	const busy = "while :; do echo . >>%; sleep 0.05; done"
	for name, script := range map[string]string{
		"its child": "(" + busy + ") & wait",
		"stubborn":  "trap '' TERM; (" + busy + ") & wait; wait",
		"left":      "(trap '' TERM; " + busy + ") >/dev/null 2>&1 & wait",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			file := filepath.Join(t.TempDir(), "alive")
			size := func() int64 {
				if st, err := os.Stat(file); err == nil {
					return st.Size()
				}
				return 0
			}
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			go func() {
				defer stop()
				for began := time.Now(); size() == 0 && time.Since(began) < 10*time.Second; {
					time.Sleep(10 * time.Millisecond)
				}
			}()
			began := time.Now()
			if _, err := sh(t, ctx, strings.ReplaceAll(script, "%", file), ""); !errors.Is(err, context.Canceled) {
				t.Fatalf("%v", err)
			}
			if took := time.Since(began); took > 20*time.Second {
				t.Errorf("it took %s", took)
			}
			time.Sleep(200 * time.Millisecond)
			was := size()
			if was == 0 {
				t.Fatal("it never started")
			}
			time.Sleep(500 * time.Millisecond)
			if size() != was {
				t.Error("what it started still runs")
			}
		})
	}
}

// Something left running with the command's output open (a service it started) isn't waited for.
func TestOutputLeftOpen(t *testing.T) {
	began := time.Now()
	got, err := sh(t, context.Background(), "sleep 30 & echo done", "")
	if err != nil || got != (Result{0, "done\n", ""}) {
		t.Errorf("%+v, %v", got, err)
	}
	if took := time.Since(began); took > 20*time.Second {
		t.Errorf("it took %s", took)
	}
}

// A command's lines are heard as it prints them, from both its outputs, while it goes on. What it printed
// is still there whole at its end.
func TestFollow(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "gate")
	script := `printf 'one\nhalf of'; printf 'a \377 here\n' >&2; while [ ! -e ` + gate + ` ]; do sleep 0.01; done; printf ' two\n\nno end'`
	heard := make(chan string, 9)
	type ended struct {
		Result
		err error
	}
	end := make(chan ended, 1)
	go func() {
		r, err := Follow(t.Context(), []string{"/bin/sh", "-c", script}, os.Environ(), "", func(line string) { heard <- line })
		end <- ended{r, err}
	}()
	next := func() string {
		select {
		case line := <-heard:
			return line
		case <-time.After(10 * time.Second):
			t.Fatal("it said nothing")
			return ""
		}
	}
	first := []string{next(), next()}
	slices.Sort(first) // two outputs: either may come first
	if !slices.Equal(first, []string{"a \ufffd here", "one"}) {
		t.Errorf("while it runs: %q", first)
	}
	select {
	case line := <-heard:
		t.Errorf("half a line was heard: %q", line)
	case got := <-end:
		t.Fatalf("it ended: %+v", got)
	default:
	}
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if rest := []string{next(), next()}; !slices.Equal(rest, []string{"half of two", ""}) {
		t.Errorf("at its end: %q", rest)
	}
	if got, want := <-end, (ended{Result{0, "one\nhalf of two\n\nno end", "a \ufffd here\n"}, nil}); got != want {
		t.Errorf("it returned %+v, want %+v", got, want)
	}
}
