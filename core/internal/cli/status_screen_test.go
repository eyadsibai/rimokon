package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/py"
	"github.com/eyadsibai/rimokon/core/internal/screen"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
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
	c := &command{beam: &beam{settings: config.NewDict(), stdout: io.Discard, stderr: io.Discard}}
	if got := py.Dumps(c.screenNow(context.Background()), false); got != "{}" {
		t.Errorf("a fault gives %s", got)
	}
	lookAtScreen = func(context.Context, *screen.Screen) screen.Status { return screen.Status{Audio: "local"} }
	want := `{"active": false, "mode": "", "layout": "", "output": "", "sunshine": false, "streaming": false, "audio": "local"}`
	if got := py.Dumps(c.screenNow(context.Background()), false); got != want {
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
	was := nixStore
	t.Cleanup(func() { nixStore = was })
	nixStore = at("store") + "/"

	program := file("lib/rimokon")
	wrapped := file("store/1-core/bin/beam")
	file("store/2-rimokon/bin/rimokon")
	started := link(at("store/2-rimokon/bin/rimokon"), "profile/rimokon")
	for _, c := range []struct {
		what, path         string
		program, startedAs string
		want               bool
	}{
		{"a link to it", link(program, "bin/tv-screen"), program, "", true},
		{"a link to its other name", link(at("bin/tv-screen"), "bin2/tv-screen"), program, "", true},
		{"somebody's script beside it", file("lib/tv-screen"), program, program, false},
		{"another release's", link(file("old/rimokon"), "bin3/tv-screen"), program, "", false},
		{"a link to nothing", link(at("gone"), "bin4/tv-screen"), program, "", false},
		{"a Nix package's script", link(file("store/2-rimokon/bin/tv-screen"), "profile/tv-screen"), wrapped, started, true},
		{"another Nix package's", file("store/3-old/bin/tv-screen"), wrapped, started, false},
	} {
		if got := (&command{beam: &beam{executable: c.program, startedAs: c.startedAs}}).isThisProgram(c.path); got != c.want {
			t.Errorf("%s: %v, want %v", c.what, got, c.want)
		}
	}
}
