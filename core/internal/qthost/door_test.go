package qthost

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"runtime"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/ws"
)

func openDoor(t *testing.T) *door {
	t.Helper()
	d, err := newDoor()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.close)
	return d
}

// knock asks for the window's connection as a browser or another program would, and says how that was answered.
func knock(t *testing.T, d *door, path, host string, headers ...string) int {
	t.Helper()
	c, err := net.Dial("tcp", d.address())
	if err != nil {
		t.Error(err) // not Fatal: two may knock at once
		return 0
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\n"+
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n", path, host)
	for _, h := range headers {
		fmt.Fprintf(c, "%s\r\n", h)
	}
	fmt.Fprint(c, "\r\n")
	res, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Error(err)
		return 0
	}
	defer res.Body.Close()
	return res.StatusCode
}

// Nobody gets in but the window: not with another word, not from a website, and not by another name of this computer.
// Whoever tries doesn't take the window's place. The word works once.
func TestTheDoorOpensOnceForTheWord(t *testing.T) {
	d := openDoor(t)
	right := "/" + d.word
	_, port, _ := net.SplitHostPort(d.address())
	for _, tc := range []struct {
		name, path, host string
		headers          []string
	}{
		{"no word", "/", d.address(), nil},
		{"a wrong word", "/" + d.word[1:] + "0", d.address(), nil},
		{"half of it", right[:10], d.address(), nil},
		{"the word and more", right + "/", d.address(), nil},
		{"a website", right, d.address(), []string{"Origin: https://example.com"}},
		{"a page of this computer's", right, d.address(), []string{"Origin: http://" + d.address()}},
		{"a page that hides where it's from", right, d.address(), []string{"Origin: null"}},
		{"a website whose name leads here", right, "example.com:" + port, nil},
		{"this computer's other name", right, "localhost:" + port, nil},
	} {
		if code := knock(t, d, tc.path, tc.host, tc.headers...); code != http.StatusForbidden {
			t.Errorf("%s: HTTP %d", tc.name, code)
		}
	}
	if code := knock(t, d, right, d.address()); code != http.StatusSwitchingProtocols {
		t.Fatalf("the window: HTTP %d", code)
	}
	if code := knock(t, d, right, d.address()); code != http.StatusForbidden {
		t.Errorf("the word worked twice: HTTP %d", code)
	}
	(<-d.window).Drop()
	if n := len(d.window); n != 0 {
		t.Errorf("%d more windows", n)
	}
}

// The port is this computer's own, and closed once the window is in. The window stays.
func TestTheDoorIsThisComputersAndCloses(t *testing.T) {
	d := openDoor(t)
	if at := d.listener.Addr().(*net.TCPAddr); !at.IP.IsLoopback() {
		t.Errorf("it listens at %s", at)
	}
	if runtime.GOOS == "linux" { // another address of this computer: 127.0.0.2 would do if it listened at all of them
		_, port, _ := net.SplitHostPort(d.address())
		if c, err := net.Dial("tcp", net.JoinHostPort("127.0.0.2", port)); err == nil {
			c.Close()
			t.Error("it answers at another address too")
		}
	}
	c, err := ws.Dial(context.Background(), "ws://"+d.address()+"/"+d.word)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Abort()
	w := <-d.window
	d.close()
	if c, err := net.Dial("tcp", d.address()); err == nil {
		c.Close()
		t.Error("the port is still open")
	}
	w.Send("still here")
	if got, err := c.Recv(); got != "still here" {
		t.Errorf("the window got %q, %v", got, err)
	}
}

// Two that know the word and come at once: one of them gets in.
func TestTheDoorLetsOneOfTwoIn(t *testing.T) {
	d := openDoor(t)
	codes := make(chan int, 2)
	for range 2 {
		go func() { codes <- knock(t, d, "/"+d.word, d.address()) }()
	}
	if a, b := <-codes, <-codes; a+b != http.StatusSwitchingProtocols+http.StatusForbidden {
		t.Errorf("HTTP %d and %d", a, b)
	}
}
