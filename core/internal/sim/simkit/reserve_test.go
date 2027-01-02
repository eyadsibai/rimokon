//go:build linux || darwin

package simkit

import (
	"errors"
	"net"
	"strconv"
	"syscall"
	"testing"
)

// A closed port refuses whoever connects, also right after somebody listened there, and it can be opened again.
func TestReserve(t *testing.T) {
	l, err := Listen("127.0.0.1", 0)
	if err != nil {
		t.Fatal(err)
	}
	where := l.Addr().String()
	refused := func() {
		t.Helper()
		if c, err := net.Dial("tcp4", where); !errors.Is(err, syscall.ECONNREFUSED) {
			t.Errorf("who connects gets %v, %v", c, err)
		}
	}
	c, err := net.Dial("tcp4", where)
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	theirs.Close() // this end closes first, so the connection still stands there for a minute
	c.Close()
	l.Close()
	_, text, _ := net.SplitHostPort(where)
	port, _ := strconv.Atoi(text)
	shut, at, err := Reserve("127.0.0.1", port)
	if err != nil || at != port {
		t.Fatalf("port %d: %v", at, err)
	}
	refused()
	shut.Close()
	if l, err = Listen("127.0.0.1", port); err != nil {
		t.Fatal(err)
	}
	l.Close()

	shut, at, err = Reserve("127.0.0.1", 0)
	if err != nil || at == 0 {
		t.Fatalf("any port: %d, %v", at, err)
	}
	defer shut.Close()
	where = net.JoinHostPort("127.0.0.1", strconv.Itoa(at))
	refused()
}
