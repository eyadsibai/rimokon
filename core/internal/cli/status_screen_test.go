package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/screen"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// Something wrong in the screen's part costs that part alone.
func TestScreenNow_AFaultThere(t *testing.T) {
	if !screenHere() {
		t.Skip("the wireless screen is Linux's")
	}
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	was := lookAtScreen
	t.Cleanup(func() { lookAtScreen = was })
	lookAtScreen = func(context.Context, *screen.Screen) screen.Status { panic("a fault") }
	c := &command{rimokon: &rimokon{settings: config.NewDict(), stdout: io.Discard, stderr: io.Discard}}
	if got := jsonv.Dumps(c.screenNow(context.Background()), false); got != "{}" {
		t.Errorf("a fault gives %s", got)
	}
	lookAtScreen = func(context.Context, *screen.Screen) screen.Status { return screen.Status{Audio: "local"} }
	want := `{"active": false, "mode": "", "layout": "", "output": "", "sunshine": false, "streaming": false, "audio": "local"}`
	if got := jsonv.Dumps(c.screenNow(context.Background()), false); got != want {
		t.Errorf("it says %s, want %s", got, want)
	}
}

func TestIsThisProgram(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := func(name string) string { return filepath.Join(dir, name) }
	file := func(name string) string {
		if err := os.MkdirAll(filepath.Dir(at(name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at(name), []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		return at(name)
	}
	link := func(to, name string) string {
		if err := os.MkdirAll(filepath.Dir(at(name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, at(name)); err != nil {
			t.Fatal(err)
		}
		return at(name)
	}
	was := running
	t.Cleanup(func() { running = was })
	running = at("running")

	program := file("lib/rimokon")
	for _, c := range []struct {
		what, path string
		want       bool
	}{
		{"its file", program, true},
		{"a link to it", link(program, "bin/rimokon"), true},
		{"a link to that", link(at("bin/rimokon"), "bin2/rimokon"), true},
		{"somebody's script beside it", file("lib/cast"), false},
		{"another release's", link(file("old/rimokon"), "bin3/rimokon"), false},
		{"a link to nothing", link(at("gone"), "bin4/rimokon"), false},
	} {
		if err := os.Symlink(program, running); err != nil {
			t.Fatal(err)
		}
		if got := (&rimokon{executable: program}).isThisProgram(c.path); got != c.want {
			t.Errorf("%s: %v, want %v", c.what, got, c.want)
		}
		if err := os.Remove(running); err != nil {
			t.Fatal(err)
		}
	}
	// One that an update put in its place isn't what runs here
	if err := os.Rename(program, running); err != nil {
		t.Fatal(err)
	}
	file("lib/rimokon")
	if (&rimokon{executable: program}).isThisProgram(at("bin/rimokon")) {
		t.Error("the program that replaced this one is taken for it")
	}
}
