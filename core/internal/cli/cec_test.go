package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/commandlist"
	"github.com/eyadsibai/rimokon/core/internal/device"
)

// notHere is a driver that doesn't work on this system (HDMI-CEC off Linux).
type notHere struct{ device.Driver }

func (notHere) Supported() error { return errors.New("needs Linux") }

// Off Linux, every command of an HDMI-CEC TV says it needs Linux before anything else: not that the TV
// can't open apps, nor that a command isn't known, nor its usage. Only its help is shown, and rimokon
// status goes on.
func TestWhereATVWorksComesFirst(t *testing.T) {
	cec, err := device.Open(device.Config{Kind: "cec", Name: "desk", Host: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		o    op
		rest []string
		code int
		says string
	}{
		{opApp, []string{"x"}, 1, "rimokon: needs Linux\n"},
		{opTVUnknown, []string{"dance"}, 1, "rimokon: needs Linux\n"},
		{opVol, []string{"loud"}, 1, "rimokon: needs Linux\n"},
		{opKey, nil, 1, "rimokon: needs Linux\n"},
		{opTVStatus, nil, 1, "rimokon: needs Linux\n"},
		{opAppsAll, nil, 1, "rimokon: needs Linux\n"},
		{opTVHelp, nil, 0, ""},
	} {
		var out, errOut bytes.Buffer
		cmd := &command{rimokon: &rimokon{stdout: &out, stderr: &errOut}, kind: "cec", drv: notHere{cec}}
		code := cmd.dispatch(context.Background(), c.o, c.rest, nil)
		if code != c.code || errOut.String() != c.says {
			t.Errorf("op %d %q: exit %d, %q", c.o, c.rest, code, errOut.String())
		}
		if (c.o == opTVHelp) != strings.Contains(out.String(), "rimokon tv find") {
			t.Errorf("op %d %q: out %q", c.o, c.rest, out.String())
		}
	}
	// rimokon status says it itself, with the rest of its lines, and exits 0
	t.Setenv("PATH", t.TempDir())
	cmd := &command{rimokon: &rimokon{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}, kind: "cec", drv: notHere{cec}}
	if code := cmd.dispatch(context.Background(), opStatus, nil, nil); code != 0 {
		t.Errorf("rimokon status: exit %d", code)
	}
}

// rimokon tv help is selected by kind.
func TestTVHelpKinds(t *testing.T) {
	run := func(config string, args ...string) (int, string, string) {
		sandbox(t, config)
		var out, errOut bytes.Buffer
		b := &rimokon{stdout: &out, stderr: &errOut}
		return b.run(context.Background(), append([]string{"tv"}, args...)), out.String(), errOut.String()
	}
	if code, out, err := run("[tv.den]\nkind = 'dlna'\nhost = '127.250.250.250'\n", "--help"); code != 0 || out != commandlist.Text(dlnaHelp) || err != "" {
		t.Errorf("dlna: exit %d, %q, %q", code, out, err)
	}
	if code, out, err := run("[tv.den]\nkind = 'cec'\nhost = 'auto'\n", "--help"); code != 0 || !strings.Contains(out, "over HDMI-CEC") {
		t.Errorf("cec: exit %d, %q, %q", code, out, err)
	}
	if code, out, err := run("[tv.den]\nkind = 'androidtv'\nhost = '192.0.2.1'\n", "--help"); code != 0 || err != "" ||
		!strings.Contains(out, "adb = true") || !strings.Contains(out, "api_port and pair_port fields") {
		t.Errorf("rimokon: exit %d, %q, %q", code, out, err)
	}
	if code, out, err := run("", "--help"); code != 0 || out == "" || strings.Contains(out, "over HDMI-CEC") {
		t.Errorf("none set up: exit %d, %q, %q", code, out, err)
	}
}

// Each driver that only works somewhere says so through device.Supporter.
func TestCECIsASupporter(t *testing.T) {
	drv, err := device.Open(device.Config{Kind: "cec", Host: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := drv.(device.Supporter); !ok {
		t.Error("cec: off Linux, dispatch wouldn't say it needs Linux")
	}
	if _, ok := drv.(device.OwnCommander); !ok {
		t.Error("cec: rimokon adapters has no find")
	}
}

// rimokon adapters runs even with broken settings or no TV, and checks arguments first.
func TestAdapters(t *testing.T) {
	sandbox(t, "RIMOKON_TV=gone\nRIMOKON_TV_desk=\"cec auto\"\nX=$HOME\n") // not plain settings
	t.Setenv("PATH", t.TempDir())                                          // no cec-client
	run := func(args ...string) (int, string) {
		var out, errOut bytes.Buffer
		b := &rimokon{stdout: &out, stderr: &errOut}
		code := b.run(context.Background(), args)
		if out.Len() != 0 {
			t.Errorf("%q: said %q", args, out.String())
		}
		return code, errOut.String()
	}
	for _, args := range [][]string{{"adapters"}, {"adapters", "--json"}, {"-t", "nosuch", "adapters"}} {
		// off Linux it says it needs Linux
		if code, err := run(args...); code != 1 || !strings.HasPrefix(err, "rimokon: cec-client isn't installed.") &&
			!strings.HasPrefix(err, "rimokon: HDMI-CEC needs Linux") {
			t.Errorf("%q: exit %d, %q", args, code, err)
		}
	}
	for _, args := range [][]string{{"adapters", "x"}, {"adapters", "--json", "x"}, {"adapters", "--json", "--json"}} {
		if code, err := run(args...); code != 2 || err != "rimokon: usage: rimokon adapters [--json]\n" {
			t.Errorf("%q: exit %d, %q", args, code, err)
		}
	}
	sandbox(t, "[tv.desk]\nkind = 'cec'\nhost = 'auto'\n")
	t.Setenv("PATH", t.TempDir())
	if code, err := run("desk", "adapters", "x"); code != 2 || err != "rimokon: usage: rimokon adapters [--json]\n" {
		t.Errorf("desk adapters: exit %d, %q", code, err)
	}
}

// A write to a child that has ended raises a SIGPIPE too, which isn't one for rimokon: only a
// stdout or stderr nobody reads ends it.
func TestAPipeNobodyReads(t *testing.T) {
	broken := func() *os.File {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		r.Close()
		t.Cleanup(func() { w.Close() })
		return w
	}
	for name, c := range map[string]struct {
		write func(b *rimokon, child io.Writer) io.Writer
		sig   int
	}{
		"a child's": {func(_ *rimokon, child io.Writer) io.Writer { return child }, 0},
		"stdout":    {func(b *rimokon, _ io.Writer) io.Writer { return b.stdout }, int(syscall.SIGPIPE)},
		"stderr":    {func(b *rimokon, _ io.Writer) io.Writer { return b.stderr }, int(syscall.SIGPIPE)},
	} {
		t.Run(name, func(t *testing.T) {
			out, errs := broken(), broken()
			b := &rimokon{stdout: out, stderr: errs}
			var ended bool
			code := b.stoppably(context.Background(), func(ctx context.Context) int {
				w := c.write(b, broken())
				for range 3 { // after the first too, a write fails and kills nothing
					if _, err := w.Write([]byte("x")); !errors.Is(err, syscall.EPIPE) {
						t.Fatalf("the write: %v", err)
					}
				}
				time.Sleep(50 * time.Millisecond) // a SIGPIPE wrongly taken for rimokon's has come by now
				ended = ctx.Err() != nil
				return 7
			})
			want := 7
			if c.sig != 0 {
				want = 128 + c.sig
			}
			if code != want || ended != (c.sig != 0) || b.endBy != 0 {
				t.Errorf("exit %d, ended %v, to end by %v; want exit %d", code, ended, b.endBy, want)
			}
			if b.stdout != io.Writer(out) || b.stderr != io.Writer(errs) {
				t.Error("stdout and stderr aren't put back")
			}
		})
	}
}

// A write that fails for any other reason is the command's to say, not a reader that has gone.
func TestAnotherWriteErrorIsntAReaderGone(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	w.Close()
	b := &rimokon{stdout: w, stderr: io.Discard}
	code := b.stoppably(context.Background(), func(ctx context.Context) int {
		if _, err := b.stdout.Write([]byte("x")); err == nil || errors.Is(err, syscall.EPIPE) {
			t.Errorf("the write: %v", err)
		}
		if ctx.Err() != nil {
			t.Error("told to stop")
		}
		return 7
	})
	if code != 7 {
		t.Errorf("exit %d, want the command's own", code)
	}
}

// explain says so too, with the command's exit code, whatever the command is (dispatch's order).
func TestExplainWhereATVWorks(t *testing.T) {
	was := supportedHere
	t.Cleanup(func() { supportedHere = was })
	supportedHere = func(kind string) error {
		if kind == "cec" {
			return errors.New("needs Linux")
		}
		return nil
	}
	sandbox(t, "default = 'desk'\n[tv.desk]\nkind = 'cec'\nhost = 'auto'\n[tv.den]\nkind = 'dlna'\nhost = '127.250.250.250'\n")
	for _, c := range []struct {
		args string
		code int
		says bool
	}{
		{"app x", 1, true},
		{"vol 5", 1, true},
		{"off", 1, true},
		{"key up", 1, true},
		{"tv dance", 1, true},
		{"tv screen off", 1, true},
		{"status", 0, false},    // says it itself, and exits 0
		{"tv --help", 0, false}, // its help is shown everywhere
		{"apps --all", 1, true}, // the TV would be asked
		{"notify hi", 2, false}, // an LG TV's alone, refused before any driver is asked
		{"-t den vol 5", 0, false},
	} {
		var out bytes.Buffer
		b := &rimokon{stdout: &out, stderr: &bytes.Buffer{}}
		if code := b.explain(strings.Fields(c.args), ""); code != c.code || strings.Contains(out.String(), "needs Linux") != c.says {
			t.Errorf("explain %s: exit %d, %q", c.args, code, out.String())
		}
	}
}
