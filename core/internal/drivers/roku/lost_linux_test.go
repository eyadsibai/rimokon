package roku

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
	"github.com/eyadsibai/rimokon/core/internal/testguard"
)

// A key whose network goes right after the Roku has said who it is never comes, though the network is soon back:
// whether its own connection was still to be made, or it was on its way already.
func TestKeyOnItsWayIsLostForGood(t *testing.T) {
	if !testguard.OwnNetwork(t) {
		return
	}
	for _, c := range []struct {
		name string
		goes func(net.Listener) error
		want error
		said int // how often the remote said that it dropped a key
	}{
		{"before it's connected", func(l net.Listener) error { return simkit.Deafen(l) }, keypress.ErrLate, 1},
		{"once it's connected", takesNoData, keypress.ErrLost, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			l, err := simkit.Listen("127.0.0.1", 0)
			if err != nil {
				t.Fatal(err)
			}
			var goes atomic.Bool
			var mu sync.Mutex
			var did []string
			gate := simkit.NewGate()
			srv := &httptest.Server{Listener: gate.Listener(l), Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					mu.Lock()
					defer mu.Unlock()
					did = append(did, r.URL.Path)
					return
				}
				if goes.Swap(false) {
					if err := c.goes(l); err != nil {
						t.Error(err)
					}
				}
				io.WriteString(w, identifiedTVInfo("aa:bb:cc:dd:ee:ff"))
			})}}
			srv.Start()
			defer srv.Close()
			d := New(device.Config{Kind: "roku", Host: "127.0.0.1", Fields: map[string]string{"api_port": strconv.Itoa(l.Addr().(*net.TCPAddr).Port)}})
			s, err := d.Connect(t.Context(), device.PairNever)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			var said atomic.Int32
			presses := keypress.New(func(string) { said.Add(1) })
			defer presses.End()

			goes.Store(true)
			made := time.Now()
			p := presses.At("key", made)
			defer p.Done()
			if err := s.Key(p.In(t.Context()), "up"); !errors.Is(err, c.want) {
				t.Errorf("it ended with %v", err)
			}
			if took := time.Since(made); took > 3*time.Second {
				t.Errorf("it took %v", took)
			}
			if err := gate.Hear(); err != nil {
				t.Fatal(err)
			}
			time.Sleep(4 * time.Second) // what's still on its way is sent again meanwhile
			if err := s.Key(t.Context(), "home"); err != nil {
				t.Error(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if !slices.Equal(did, []string{"/keypress/Home"}) || int(said.Load()) != c.said {
				t.Errorf("the Roku did %q, and that one was dropped was said %d times", did, said.Load())
			}
		})
	}
}

// takesNoData has the connections that l takes from now on lose all that comes on them: making one still works.
func takesNoData(l net.Listener) error {
	raw, err := l.(syscall.Conn).SyscallConn()
	if err != nil {
		return err
	}
	var ferr error
	err = raw.Control(func(fd uintptr) {
		ferr = syscall.AttachLsf(int(fd), []syscall.SockFilter{
			{Code: syscall.BPF_LD | syscall.BPF_W | syscall.BPF_LEN}, // the whole segment: TCP's header is 60 bytes at most
			{Code: syscall.BPF_JMP | syscall.BPF_JGT | syscall.BPF_K, K: 60, Jt: 1},
			{Code: syscall.BPF_RET | syscall.BPF_K, K: 0xffffffff},
			{Code: syscall.BPF_RET | syscall.BPF_K},
		})
	})
	return errors.Join(err, ferr)
}
