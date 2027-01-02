//go:build linux || darwin

package contract

import (
	"context"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
)

// Away says of the device whose table is the settings' last that it's reached over a remote route (#191),
// with these lines there too.
func (h *Home) Away(more ...string) {
	h.t.Helper()
	path := h.Path("config", "rimokon", "config.toml")
	saved, err := os.ReadFile(path)
	h.must(err)
	h.ConfigTOML(strings.TrimRight(string(saved), "\n") + "\nremote = true\n" + strings.Join(append(more, ""), "\n"))
}

// SomebodyThere is what a command says before it pairs a TV away from home. At home it doesn't.
const SomebodyThere = "Somebody has to be at the TV: it asks there before it lets this computer in, or shows a code to type here.\n"

// HomeAndAway runs do for a device at home, and for the same one away from home (Away).
func HomeAndAway(t *testing.T, do func(t *testing.T, away bool)) {
	for name, away := range map[string]bool{"at home": false, "away": true} {
		t.Run(name, func(t *testing.T) { do(t, away) })
	}
}

// Within fails the test unless do ends before the limit.
func Within(t testing.TB, limit time.Duration, do func()) {
	t.Helper()
	began := time.Now()
	do()
	if took := time.Since(began); took >= limit {
		t.Errorf("it took %s, not less than %s", took.Round(10*time.Millisecond), limit)
	}
}

// Way is another address for a simulator, Host. What the device says gets through at once, unless it's Late.
type Way struct {
	Host string

	mu      sync.Mutex
	late    time.Duration // for the answer to what's sent next; 0 once that's sent
	from    []int         // the ports it's late from: every one when there are none
	arrives chan struct{} // closed when what the device says gets through
}

// Far is a Way to the simulator at host, at these ports.
func Far(t testing.TB, host string, ports ...int) *Way {
	t.Helper()
	if OneLoopback() {
		t.Skip(TwoSimulators)
	}
	w := &Way{Host: Loopback(t, ports...), arrives: make(chan struct{})}
	close(w.arrives)
	for _, port := range ports {
		l, err := net.Listen("tcp", net.JoinHostPort(w.Host, strconv.Itoa(port)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go w.carry(l, host, port)
	}
	return w
}

// Late has nothing come back from the device for d once something is sent to it again, as when a packet is lost
// on the way: from these ports, or from any.
func (w *Way) Late(d time.Duration, from ...int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.late, w.from, w.arrives = d, from, make(chan struct{})
}

// with runs do when what comes from port is late, or may be.
func (w *Way) with(port int, do func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.from) == 0 || slices.Contains(w.from, port) {
		do()
	}
}

func (w *Way) sent(port int) {
	w.with(port, func() {
		if w.late > 0 {
			arrives := w.arrives
			time.AfterFunc(w.late, func() { close(arrives) })
			w.late = 0
		}
	})
}

func (w *Way) through(port int) {
	arrives := make(chan struct{})
	close(arrives)
	w.with(port, func() { arrives = w.arrives })
	<-arrives
}

func (w *Way) carry(l net.Listener, host string, port int) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go w.between(c, host, port)
	}
}

func (w *Way) between(c net.Conn, host string, port int) {
	defer c.Close()
	device, err := netdial.Dialer{}.DialContext(context.Background(), "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return
	}
	defer device.Close()
	go func() {
		io.Copy(toDevice{w, port, device}, c)
		device.(*net.TCPConn).CloseWrite()
	}()
	b := make([]byte, 64<<10)
	for {
		n, err := device.Read(b)
		w.through(port)
		if n > 0 {
			if _, err := c.Write(b[:n]); err != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

type toDevice struct {
	w      *Way
	port   int
	device io.Writer
}

func (d toDevice) Write(b []byte) (int, error) {
	d.w.sent(d.port)
	return d.device.Write(b)
}
