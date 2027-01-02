//go:build linux || darwin

package keypress

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
	"github.com/eyadsibai/rimokon/core/internal/testguard"
)

// line is a connection to a TV with its Link, read as a driver does, and what the TV got.
type line struct {
	t     *testing.T
	link  *Link
	conn  net.Conn
	tv    net.Conn
	came  <-chan string
	ended <-chan struct{}
}

func open(t *testing.T) line {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	conn, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	tv, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	came, ended := make(chan string, 10), make(chan struct{})
	link := NewLink(conn)
	go func() {
		for s := bufio.NewScanner(tv); s.Scan(); {
			came <- s.Text()
		}
	}()
	go func() {
		conn.Read(make([]byte, 1))
		link.End()
		conn.Close()
		close(ended)
	}()
	t.Cleanup(func() { conn.Close(); tv.Close() })
	return line{t, link, conn, tv, came, ended}
}

// The answer to a numbered line waits until the TV has what it sent, or the connection has ended.
func TestArrived(t *testing.T) {
	if !testguard.OwnNetwork(t) {
		return
	}
	t.Setenv("RIMOKON_TEST_KEY_WAIT", "1")
	l, p := open(t), New(func(string) {})
	if err := l.key(p, "UP"); err != nil {
		t.Fatal(err)
	}
	if err := l.link.Arrived(t.Context()); err != nil {
		t.Errorf("a key that arrived: %v", err)
	}
	l.network(false)
	if err := l.key(p, "DOWN"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), Wait+5*time.Second) // (as in end)
	defer cancel()
	if err := l.link.Arrived(ctx); !errors.Is(err, ErrLost) {
		t.Errorf("a key that never did: %v", err)
	}
}

func (l line) network(is bool) {
	l.t.Helper()
	f := simkit.Deafen
	if is {
		f = simkit.Hear
	}
	if err := f(l.tv); err != nil {
		l.t.Fatal(err)
	}
}

// key presses a key, and says how that went; text types.
func (l line) key(p *Presses, what string) error {
	k := p.At(what, time.Now())
	defer k.Done()
	return l.link.Send(k.In(l.t.Context()), l.write(what))
}

// write is what writes it.
func (l line) write(what string) func() error {
	return func() error {
		_, err := l.conn.Write([]byte(what + "\n"))
		return err
	}
}

func (l line) text(p *Presses, what string) {
	l.t.Helper()
	if err := l.link.Send(p.In(l.t.Context()), l.write(what)); err != nil {
		l.t.Fatal(err)
	}
}

func (l line) want(what string) {
	l.t.Helper()
	select {
	case got := <-l.came:
		if got != what {
			l.t.Fatalf("got %q, want %q", got, what)
		}
	case <-time.After(20 * time.Second):
		l.t.Fatalf("%q didn't come", what)
	}
}

func (l line) nothing(long time.Duration) {
	l.t.Helper()
	select {
	case got := <-l.came:
		l.t.Fatalf("%q came", got)
	case <-time.After(long):
	}
}

// end is the connection's, by its limit: a Mac ends one without a limit too, after 18 s.
func (l line) end(limit time.Duration) {
	l.t.Helper()
	select {
	case <-l.ended:
	case <-time.After(limit + 5*time.Second):
		l.t.Fatalf("the connection didn't end, with a limit of %v", limit)
	}
}

func TestLink(t *testing.T) {
	if !testguard.OwnNetwork(t) {
		return
	}
	t.Run("a key the network holds back never comes", func(t *testing.T) {
		t.Parallel()
		l, p := open(t), New(func(string) {})
		l.network(false)
		if err := l.key(p, "up"); err != nil {
			t.Fatal(err)
		}
		l.end(Wait)
		l.network(true)
		l.nothing(3 * time.Second)
		if l.link.TextLost() {
			t.Error("text was lost, it says")
		}
	})
	t.Run("text comes once the network is back, and a key made meanwhile doesn't", func(t *testing.T) {
		t.Parallel()
		var said atomic.Int32
		l, p := open(t), New(func(string) { said.Add(1) })
		l.network(false)
		l.text(p, "a")
		l.text(p, "b")
		if err := l.key(p, "up"); !errors.Is(err, ErrLate) || said.Load() != 1 {
			t.Fatalf("the key: %v, said %d times", err, said.Load())
		}
		time.Sleep(time.Second)
		l.network(true)
		l.want("a")
		l.want("b")
		for l.key(p, "down") != nil { // (a slow computer's is dropped)
		}
		l.want("down")
	})
	t.Run("a key that takes a moment to be written is limited too", func(t *testing.T) {
		t.Parallel()
		l, p := open(t), New(func(string) {})
		l.network(false)
		k := p.At("up", time.Now())
		defer k.Done()
		if err := l.link.Send(k.In(t.Context()), func() error {
			time.Sleep(100 * time.Millisecond)
			return l.write("up")()
		}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Second)
		l.network(true)
		l.nothing(3 * time.Second)
	})
	t.Run("text that's lost is known", func(t *testing.T) {
		t.Parallel()
		l, p := open(t), New(func(string) {})
		l.network(false)
		l.text(p, "a")
		began := time.Now()
		l.end(TextWait)
		if took := time.Since(began); took < TextWait || !l.link.TextLost() {
			t.Errorf("ended after %v, text lost: %v", took, l.link.TextLost())
		}
	})
	t.Run("nothing goes on a connection that has ended", func(t *testing.T) {
		t.Parallel()
		l, p := open(t), New(func(string) {})
		l.link.End() // its reader has seen the end, and has told nobody else yet
		if err := l.key(p, "up"); !errors.Is(err, ErrLost) {
			t.Errorf("the key: %v", err)
		}
		if err := l.link.Send(p.In(t.Context()), l.write("text")); !errors.Is(err, ErrLost) || !l.link.TextLost() {
			t.Errorf("the text: %v, lost: %v", err, l.link.TextLost())
		}
		l.nothing(300 * time.Millisecond)
	})
	t.Run("nor on one that the TV has ended, before its reader knows", func(t *testing.T) {
		t.Parallel()
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		conn, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		tv, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		link, p := NewLink(conn), New(func(string) {})
		key := func() error {
			k := p.At("up", time.Now())
			defer k.Done()
			return link.Send(k.In(t.Context()), func() error { _, err := conn.Write([]byte("up\n")); return err })
		}
		if err := key(); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(tv, make([]byte, 3)); err != nil {
			t.Fatal(err)
		}
		tv.Write([]byte("goodbye")) // nobody has read it yet
		tv.Close()
		for end := time.Now().Add(20 * time.Second); !netdial.HungUp(conn); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the system never knows")
			}
		}
		if err := key(); !errors.Is(err, ErrLost) {
			t.Errorf("the key: %v", err)
		}
	})
	t.Run("sound waits for the network a moment, and no longer", func(t *testing.T) {
		t.Parallel()
		l := open(t)
		l.network(false)
		if err := l.link.Sound(l.write("a word")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(SoundWait / 2)
		l.network(true)
		l.want("a word")
		if err := l.link.Arrived(t.Context()); err != nil {
			t.Fatal(err)
		}
		l.network(false)
		if err := l.link.Sound(l.write("another")); err != nil {
			t.Fatal(err)
		}
		began := time.Now()
		l.end(SoundWait)
		if took, err := time.Since(began), l.link.Arrived(t.Context()); took < SoundWait || !errors.Is(err, ErrLost) {
			t.Errorf("ended after %v, and it arrived: %v", took, err)
		}
	})
	t.Run("once a key is acknowledged, the connection may be without a network", func(t *testing.T) {
		t.Parallel()
		l, p := open(t), New(func(string) {})
		if err := l.key(p, "up"); err != nil {
			t.Fatal(err)
		}
		l.want("up")
		if err := l.link.Settled(t.Context()); err != nil {
			t.Fatal(err)
		}
		l.network(false)
		l.conn.Write([]byte("ping\n"))
		time.Sleep(3 * time.Second)
		l.network(true)
		l.want("ping")
	})
	t.Run("a single command's key isn't limited", func(t *testing.T) {
		t.Parallel()
		l := open(t)
		l.network(false)
		if err := l.link.Send(t.Context(), l.write("up")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Second)
		l.network(true)
		l.want("up")
	})
}

func TestEndedSaysLostTextOnce(t *testing.T) {
	why := errors.New("lost the connection to the TV")
	if got := Ended(why, false); got != why {
		t.Errorf("no text lost: %v", got)
	}
	got := Ended(Ended(why, true), true)
	if !errors.Is(got, why) || got.Error() != "lost the connection to the TV; what you typed last wasn't sent" {
		t.Errorf("text lost: %v", got)
	}
	if Ended(nil, true) != nil {
		t.Error("an error of none")
	}
}
