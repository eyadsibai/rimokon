//go:build linux || darwin

package macsound

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestFind(t *testing.T) {
	first, second, old := t.TempDir(), t.TempDir(), t.TempDir()
	for _, folder := range []string{first, second} {
		if err := os.MkdirAll(filepath.Join(folder, App), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// From before the Rimokon app had it, and something else of that name
	if err := os.MkdirAll(filepath.Join(old, filepath.Dir(App)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, App), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		folders []string
		want    string
	}{
		{[]string{first, second}, filepath.Join(first, App)},
		{[]string{old, t.TempDir(), second}, filepath.Join(second, App)},
		{[]string{old, filepath.Join(old, "nowhere")}, ""},
		{nil, ""},
	} {
		if got := Find(c.folders...); got != c.want {
			t.Errorf("in %q it found %q, want %q", c.folders, got, c.want)
		}
	}
	t.Setenv("HOME", second)
	if got := Folders(); len(got) != 2 || got[0] != "/Applications" || got[1] != filepath.Join(second, "Applications") {
		t.Errorf("a Mac has its apps in %q", got)
	}
	os.Unsetenv("HOME") // never an app of the folder that somebody is in
	for _, folder := range Folders() {
		if !filepath.IsAbs(folder) {
			t.Errorf("without a HOME a Mac has its apps in %q", folder)
		}
	}
}

// macOS has this program in place of its open, and a folder for the socket.
func opens(t *testing.T, script string) (dir string) {
	t.Helper()
	// Short, as a socket's path has a limit
	dir, err := os.MkdirTemp("", "mac")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "open"), []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	return dir
}

// macOS is asked to start the app with its words and then the socket's path, and what connects there is the app. The
// socket is gone then, so that nobody else gets in.
func TestStart(t *testing.T) {
	asked := filepath.Join(t.TempDir(), "asked")
	dir := opens(t, `printf '%s\n' "$*" > "`+asked+`"`)
	path := filepath.Join(dir, "s")
	go func() {
		for {
			if b, _ := os.ReadFile(asked); strings.HasSuffix(string(b), "\n") {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		c, err := net.Dial("unix", path)
		if err != nil {
			t.Error(err)
			return
		}
		c.Write([]byte("hello"))
		c.Close()
	}()
	c, err := Start(t.Context(), "/Applications/"+App, path, time.Minute, "--microphone")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got, err := io.ReadAll(c); string(got) != "hello" || err != nil {
		t.Errorf("it said %q, %v", got, err)
	}
	if got, _ := os.ReadFile(asked); string(got) != "-n -g /Applications/"+App+" --args --microphone "+path+"\n" {
		t.Errorf("macOS was asked to open %q", got)
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Errorf("%v is left, %v", left, err)
	}
}

func TestStart_Trouble(t *testing.T) {
	for _, c := range []struct {
		name, open string
		wait       time.Duration
		says       string // "": that it took too long
	}{
		{"macOS refuses", `echo "$3 can't be opened" >&2; exit 1`, time.Minute, "macOS didn't open Rimokon Sound: the app can't be opened"},
		{"and doesn't say why", "exit 7", time.Minute, "macOS didn't open Rimokon Sound: exit status 7"},
		{"it never connects", "", 50 * time.Millisecond, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := opens(t, c.open)
			conn, err := Start(t.Context(), "/Applications/"+App, filepath.Join(dir, "s"), c.wait)
			if conn != nil || err == nil || errors.Is(err, os.ErrDeadlineExceeded) != (c.says == "") || c.says != "" && err.Error() != c.says {
				t.Errorf("%v, %v", conn, err)
			}
			if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
				t.Errorf("%v is left, %v", left, err)
			}
		})
	}
	t.Run("there's no open", func(t *testing.T) {
		dir := opens(t, "")
		t.Setenv("PATH", dir)
		if _, err := Start(t.Context(), App, filepath.Join(dir, "s"), time.Minute); err == nil || !strings.HasPrefix(err.Error(), "macOS didn't open Rimokon Sound: ") {
			t.Error(err)
		}
	})
	t.Run("there's no folder for the socket", func(t *testing.T) {
		dir := opens(t, "")
		_, err := Start(t.Context(), App, filepath.Join(dir, "nowhere", "s"), time.Minute)
		if err == nil || !strings.HasPrefix(err.Error(), "no socket for Rimokon Sound: ") || strings.Contains(err.Error(), dir) {
			t.Error(err)
		}
	})
	t.Run("it's no longer wanted, and macOS's open hangs", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "pid")
		dir := opens(t, `echo $$ > "`+file+`"; kill -STOP $$`)
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		var pid int
		go func() {
			defer stop()
			for range 2000 {
				if b, _ := os.ReadFile(file); strings.HasSuffix(string(b), "\n") {
					pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
		}()
		if _, err := Start(ctx, App, filepath.Join(dir, "s"), time.Minute); !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
		if pid == 0 {
			t.Fatal("open never ran")
		}
		defer syscall.Kill(pid, syscall.SIGKILL)
		for range 2000 {
			if syscall.Kill(pid, 0) != nil {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Error("open is still there")
	})
	t.Run("it's no longer wanted", func(t *testing.T) {
		dir := opens(t, "")
		ctx, stop := context.WithCancel(t.Context())
		time.AfterFunc(20*time.Millisecond, stop)
		if _, err := Start(ctx, App, filepath.Join(dir, "s"), time.Minute); !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	})
}

// It sends parts: a letter, a length in 4 bytes, and as many bytes.
func TestNext(t *testing.T) {
	part := func(kind byte, body string) string {
		return string(binary.BigEndian.AppendUint32([]byte{kind}, uint32(len(body)))) + body
	}
	from := strings.NewReader(part(Sound, "\x01\x02") + part(Sound, "") + part(Why, "no microphone") + part(Sound, "cut short")[:9])
	for _, want := range []struct {
		kind byte
		body string
		err  error
	}{{Sound, "\x01\x02", nil}, {Sound, "", nil}, {Why, "no microphone", nil}, {0, "", io.ErrUnexpectedEOF}, {0, "", io.EOF}} {
		kind, body, err := Next(from)
		if kind != want.kind || string(body) != want.body || err != want.err {
			t.Errorf("%q %q %v, want %q %q %v", kind, body, err, want.kind, want.body, want.err)
		}
	}
	// Whatever else is there isn't it, and isn't read on and on
	if _, _, err := Next(strings.NewReader("GET / HTTP/1.1\r\n\r\n")); err != ErrOdd {
		t.Error(err)
	}
	if _, _, err := Next(bytes.NewReader([]byte{Sound, 0, 0x10, 0, 1})); err != ErrOdd {
		t.Error(err)
	}
}
