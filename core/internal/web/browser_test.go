package web

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// browser is Chrome or Chromium without a window, for what only a browser can tell of a page: how large a
// word is, and whether it fits. It's told what to do over two pipes, in Chrome's DevTools protocol: one JSON
// message after another, each with a zero byte behind it.
type browser struct {
	t      *testing.T
	in     io.Writer
	out    *bufio.Reader
	stderr *bytes.Buffer
	last   int
	tab    string   // the session of the one page it has
	events []string // that came while an answer was waited for
}

func startBrowser(t *testing.T) *browser {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("a browser lays out the page in the tests on Linux only")
	}
	home, err := os.MkdirTemp("", "browser")
	must(t, err)
	// It sees only the page's own server, and nothing of this desktop
	env := []string{"HOME=" + home, "TMPDIR=" + home, "XDG_RUNTIME_DIR=" + home, "DBUS_SESSION_BUS_ADDRESS=disabled:", "DBUS_SYSTEM_BUS_ADDRESS=disabled:",
		"PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	program := ""
	for _, name := range []string{"google-chrome-stable", "google-chrome", "chromium", "chromium-browser"} {
		version := exec.Command(name, "--version")
		version.Env = env
		if version.Run() == nil { // (Ubuntu's Chromium is a snap, which doesn't run with another home folder)
			program = name
			break
		}
	}
	if program == "" {
		os.RemoveAll(home)
		if os.Getenv("RIMOKON_CONTRACT_STRICT") != "" && os.Getenv("RIMOKON_TEST_BROWSER") != "0" {
			t.Fatal("needs Chrome or Chromium to lay out the page (RIMOKON_CONTRACT_STRICT is set)")
		}
		t.Skip("needs Chrome or Chromium to lay out the page")
	}
	theirIn, in, err := os.Pipe()
	must(t, err)
	out, theirOut, err := os.Pipe()
	must(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	cmd := exec.CommandContext(ctx, program, "--headless=new", "--remote-debugging-pipe", "--user-data-dir="+filepath.Join(home, "profile"),
		"--no-sandbox", "--disable-gpu", "--disable-dev-shm-usage", "--no-first-run", "--no-default-browser-check", "--disable-extensions",
		"--disable-background-networking", "--disable-component-update", "--disable-sync", "--disable-default-apps", "--mute-audio",
		"--password-store=basic", "--force-color-profile=srgb", "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1", "about:blank")
	cmd.Env = env
	b := &browser{t: t, in: in, out: bufio.NewReader(out), stderr: &bytes.Buffer{}}
	cmd.ExtraFiles, cmd.Stderr, cmd.WaitDelay = []*os.File{theirIn, theirOut}, b.stderr, 10*time.Second
	must(t, cmd.Start())
	theirIn.Close()
	theirOut.Close()
	t.Cleanup(func() {
		in.Close() // it ends with the pipe
		io.Copy(io.Discard, out)
		out.Close()
		if err := cmd.Wait(); err != nil && !errors.As(err, new(*exec.ExitError)) {
			t.Log(err)
		}
		cancel()
		// Its helpers may still be writing there for a moment (so this isn't a t.TempDir)
		for tries := 0; os.RemoveAll(home) != nil && tries < 50; tries++ {
			time.Sleep(100 * time.Millisecond)
		}
	})
	var made struct{ TargetID string }
	b.call("Target.createTarget", object{"url": "about:blank"}, &made)
	var attached struct{ SessionID string }
	b.call("Target.attachToTarget", object{"targetId": made.TargetID, "flatten": true}, &attached)
	b.tab = attached.SessionID
	b.call("Page.enable", nil, nil)
	return b
}

// A strict run fails without a browser, and without Node, for the page's own code: a skipped test would look like one that
// passed. Nix's build is strict, but says that it has no browser.
func TestAStrictRunHasABrowserAndNode(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil && os.Getenv("RIMOKON_CONTRACT_STRICT") != "" {
		t.Error("needs node, or the tests of the page's code are skipped (RIMOKON_CONTRACT_STRICT is set)")
	}
	if runtime.GOOS != "linux" {
		t.Skip("a browser lays out the page in the tests on Linux only")
	}
	for _, c := range []struct{ strict, browser, ends string }{{"", "", "SKIP"}, {"1", "", "FAIL"}, {"1", "0", "SKIP"}} {
		without := exec.Command(os.Args[0], "-test.v", "-test.run=^TestAFingerOnALargeKey$")
		without.Env = append(os.Environ(), "PATH="+t.TempDir(), "RIMOKON_CONTRACT_STRICT="+c.strict, "RIMOKON_TEST_BROWSER="+c.browser)
		if said, _ := without.CombinedOutput(); !strings.Contains(string(said), "--- "+c.ends+": TestAFingerOnALargeKey") {
			t.Errorf("without a browser, strict %q and RIMOKON_TEST_BROWSER %q, want %s:\n%s", c.strict, c.browser, c.ends, said)
		}
	}
}

// send has the browser do something, and doesn't wait for it.
func (b *browser) send(method string, params object) {
	b.t.Helper()
	b.last++
	ask := object{"id": b.last, "method": method, "params": params}
	if params == nil {
		delete(ask, "params")
	}
	if b.tab != "" {
		ask["sessionId"] = b.tab
	}
	text, err := json.Marshal(ask)
	must(b.t, err)
	if _, err := b.in.Write(append(text, 0)); err != nil {
		b.t.Fatalf("%s: the browser is gone: %v\n%s", method, err, b.stderr)
	}
}

// call has the browser do something, and puts its answer in to.
func (b *browser) call(method string, params object, to any) {
	b.t.Helper()
	b.send(method, params)
	for {
		said := b.read(method)
		if said.ID != b.last {
			continue
		}
		if said.Error != nil {
			b.t.Fatalf("%s: %s", method, said.Error.Message)
		}
		if to != nil {
			must(b.t, json.Unmarshal(said.Result, to))
		}
		return
	}
}

type browserSaid struct {
	ID     int
	Method string
	Result json.RawMessage
	Error  *struct{ Message string }
}

func (b *browser) read(waitsFor string) (said browserSaid) {
	b.t.Helper()
	text, err := b.out.ReadBytes(0)
	if err != nil {
		b.t.Fatalf("%s: the browser is gone: %v\n%s", waitsFor, err, b.stderr)
	}
	must(b.t, json.Unmarshal(bytes.TrimSuffix(text, []byte{0}), &said))
	if said.Method != "" {
		b.events = append(b.events, said.Method)
	}
	return said
}

// open goes to a page, and waits until it's there with all that it needs.
func (b *browser) open(address string) {
	b.t.Helper()
	b.events = nil
	var went struct{ ErrorText string }
	b.call("Page.navigate", object{"url": address}, &went)
	if went.ErrorText != "" {
		b.t.Fatalf("the page doesn't open: %s", went.ErrorText)
	}
	for !slices.Contains(b.events, "Page.loadEventFired") {
		b.read("the page")
	}
}

// run runs JavaScript in the page, waits for what it promises, and puts that in to.
func (b *browser) run(js string, to any) {
	b.t.Helper()
	var said struct {
		Result           struct{ Value json.RawMessage }
		ExceptionDetails *struct {
			Text      string
			Exception struct{ Description string }
		}
	}
	b.call("Runtime.evaluate", object{"expression": js, "awaitPromise": true, "returnByValue": true}, &said)
	if e := said.ExceptionDetails; e != nil {
		b.t.Fatalf("%s %s\nin %.300s", e.Text, e.Exception.Description, js)
	}
	if to != nil {
		if err := json.Unmarshal(said.Result.Value, to); err != nil {
			b.t.Fatalf("%v: %s\nfrom %.300s", err, said.Result.Value, js)
		}
	}
}

// phone is how a phone shows pages: its width in CSS pixels (a browser that enlarges pages makes them
// narrower), the size of its text (1 is the usual one), and what it asks for.
type phone struct {
	width          int
	text           float64
	dark, contrast bool
}

func (p phone) colours() string {
	return map[bool]string{true: "at night"}[p.dark] + map[bool]string{true: " with more contrast"}[p.contrast]
}

func (b *browser) as(p phone) {
	b.t.Helper()
	b.call("Emulation.setDeviceMetricsOverride", object{"width": p.width, "height": 844, "deviceScaleFactor": 2, "mobile": true}, nil)
	scheme, contrast := "light", "no-preference"
	if p.dark {
		scheme = "dark"
	}
	if p.contrast {
		contrast = "more"
	}
	b.call("Emulation.setEmulatedMedia", object{"features": []object{{"name": "prefers-color-scheme", "value": scheme},
		{"name": "prefers-contrast", "value": contrast}}}, nil)
	b.call("Page.setFontSizes", object{"fontSizes": object{"standard": int(16 * p.text), "fixed": int(13 * p.text)}}, nil)
}

// serving has s answer on loopback while the test runs, and returns where.
func serving(t *testing.T, s *Server) string {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	must(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, l) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return "http://" + l.Addr().String()
}
