//go:build linux || darwin

// Package lastact checks that each TV command logs its exit status once, even
// when a signal stops it. The tests use a paired LG simulator.
package lastact

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

func TestMain(m *testing.M) { contract.Main(m, nil) }

const logFile = "state/rimokon/rimokon.log"

type home struct {
	*contract.Home
	t *testing.T
}

// newTV is a home whose current TV, living, is an LG simulator of its own, paired, with an
// empty log.
func newTV(t *testing.T) *home {
	t.Helper()
	t.Parallel()
	h := &home{Home: contract.New(t).With("TZ=UTC"), t: t}
	sim := contract.NewSim(t, func() (contract.Simulator, error) {
		return lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...)})
	})
	h.ConfigTOML("default = 'living'\n[tv.living]\nkind = 'lg'\nhost = '" + (sim.Host()) + "'\n")
	if r := h.Rimokon("tv", "status"); r.Code != 0 { // pairs
		t.Fatalf("rimokon tv status, to pair: exit %d, %q", r.Code, r.Err)
	}
	if err := os.Remove(h.Path(logFile)); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return h
}

// logLines are the log's lines, each as "<part> <level> <message>", its time taken out.
func (h *home) logLines() []string {
	h.t.Helper()
	b, err := os.ReadFile(h.Path(logFile))
	if err != nil {
		h.t.Fatal(err)
	}
	stamp := regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}\+0000 (\S+ \S+) \[\d+\] (.*)$`)
	var out []string
	for _, l := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		m := stamp.FindStringSubmatch(l)
		if m == nil {
			h.t.Fatalf("a log line that isn't one: %q", l)
		}
		out = append(out, m[1]+" "+regexp.MustCompile(` in [0-9]+[.][0-9]{2}s`).ReplaceAllString(m[2], " in T"))
	}
	return out
}

func (h *home) wantLog(want ...string) {
	h.t.Helper()
	if got := h.logLines(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		h.t.Errorf("the log is\n%q, want\n%q", got, want)
	}
	// and what the line's reason went through is gone
	if left, _ := filepath.Glob(h.Path("state/rimokon/.err.*")); len(left) > 0 {
		h.t.Errorf("left behind: %q", left)
	}
}

func TestLastAct_ATVCommandsLineOnce(t *testing.T) {
	h := newTV(t)
	h.Rimokon("play").Want(0, "", "")
	h.wantLog("rimokon INFO play: exit 0 in T")
}

func TestLastAct_ATVCommandThatFails(t *testing.T) {
	h := newTV(t)
	h.Rimokon("app", "nosuchapp").Want(1, "", "rimokon: no app matching 'nosuchapp'; see: rimokon tv apps\n")
	h.wantLog("rimokon ERROR app: exit 1 in T: no app matching '…'; see: rimokon tv apps")
}

// A SIGTERM for rimokon (the bar and the Mac app stop their pipe so), or a SIGHUP (its terminal
// closed), ends the TV's command and then rimokon by it, with its line: exit 143 or 129, and why,
// as for a Ctrl-C.
func TestLastAct_ASIGTERMOrSIGHUPEndsItWithItsLine(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			h := newTV(t)
			p := h.Start("pipe")
			h.Until("the pipe to say the TV is on", func() bool { return strings.Contains(p.Out(), `{"power": "Active"}`) })
			p.Signal(sig)
			if r := p.Wait(); r.Code != -int(sig) || r.Err != "" {
				t.Errorf("rimokon pipe, stopped: exit %d, %q", r.Code, r.Err)
			}
			h.wantLog(fmt.Sprintf("rimokon ERROR pipe: exit %d in T: stopped by a signal", 128+int(sig)))
		})
	}
}

// newSilentTV is a home whose TV, living, takes rimokon's connections and never answers: a command
// for it waits until it's stopped. accepted counts the connections.
func newSilentTV(t *testing.T) (*home, *atomic.Int32) {
	t.Helper()
	t.Parallel()
	h := &home{Home: contract.New(t).With("TZ=UTC"), t: t}
	host := contract.Loopback(t, lg.Ports...)
	accepted := &atomic.Int32{}
	for _, port := range lg.Ports[:2] { // ws and wss
		l, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				accepted.Add(1)
				t.Cleanup(func() { c.Close() })
			}
		}()
	}
	h.ConfigTOML("default = 'living'\n[tv.living]\nkind = 'lg'\nhost = '" + (host) + "'\n")
	return h, accepted
}

// Send a signal while the play command waits for an answer. Check the logged
// exit code, 130 for SIGINT, 143 for SIGTERM or 129 for SIGHUP.
func TestLastAct_AShortCommandStoppedWhileItWaits(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			h, accepted := newSilentTV(t)
			p := h.Start("play")
			h.Until("rimokon to connect to the TV", func() bool { return accepted.Load() > 0 })
			p.Signal(sig)
			if r := p.Wait(); r.Code != -int(sig) {
				t.Errorf("rimokon play, stopped: exit %d, %q", r.Code, r.Err)
			}
			h.wantLog(fmt.Sprintf("rimokon ERROR play: exit %d in T: stopped by a signal", 128+int(sig)))
		})
	}
}
