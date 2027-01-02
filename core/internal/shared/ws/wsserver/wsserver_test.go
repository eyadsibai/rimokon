package wsserver

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/ws"
)

// A request that Upgrade takes is a WebSocket for both ends, and ends for both.
func TestUpgradeIsAWebSocket(t *testing.T) {
	ended := make(chan error, 1)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := Upgrade(w, r, 1000)
		if err != nil {
			ended <- err
			return
		}
		for {
			text, err := c.Recv()
			if err != nil {
				ended <- err
				return
			}
			c.Send("you said " + text)
		}
	}))
	defer s.Close()
	c, err := ws.Dial(context.Background(), "ws"+strings.TrimPrefix(s.URL, "http")+"/word")
	if err != nil {
		t.Fatal(err)
	}
	c.Send("hello")
	if got, err := c.Recv(); got != "you said hello" || err != nil {
		t.Fatalf("%q, %v", got, err)
	}
	c.Close(time.Second)
	if err := <-ended; err != ErrEnded {
		t.Errorf("the server's end: %v", err)
	}
}

// A message as long as the most it takes ends the connection: a window can't fill the memory.
func TestUpgradeBoundsAMessage(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := Upgrade(w, r, 1000); err == nil {
			for err == nil {
				_, err = c.Recv()
			}
		}
	}))
	defer s.Close()
	c, err := ws.Dial(context.Background(), "ws"+strings.TrimPrefix(s.URL, "http"))
	if err != nil {
		t.Fatal(err)
	}
	c.Send(strings.Repeat("x", 1000))
	if got, err := c.Recv(); err == nil {
		t.Errorf("it's still there, and said %q", got)
	}
}

// What isn't a handshake is told so, and its connection stays HTTP's.
func TestUpgradeRefusesWhatIsNoHandshake(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := Upgrade(w, r, 0); err == nil {
			c.Drop()
		}
	}))
	defer s.Close()
	good := map[string]string{"Upgrade": "websocket", "Connection": "keep-alive, Upgrade", "Sec-WebSocket-Version": "13",
		"Sec-WebSocket-Key": "dGhlIHNhbXBsZSBub25jZQ=="}
	for _, tc := range []struct{ name, method, header, value string }{
		{"a page's request", "GET", "Upgrade", ""},
		{"no upgrade in Connection", "GET", "Connection", "keep-alive"},
		{"an old version", "GET", "Sec-WebSocket-Version", "8"},
		{"no key", "GET", "Sec-WebSocket-Key", ""},
		{"a short key", "GET", "Sec-WebSocket-Key", "c2hvcnQ="},
		{"a key that isn't base64", "GET", "Sec-WebSocket-Key", "***"},
		{"a post", "POST", "Upgrade", "websocket"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(tc.method, s.URL, nil)
			if err != nil {
				t.Fatal(err)
			}
			for name, value := range good {
				req.Header.Set(name, value)
			}
			if req.Header.Set(tc.header, tc.value); tc.value == "" {
				req.Header.Del(tc.header)
			}
			res, err := http.DefaultTransport.RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if body, _ := io.ReadAll(res.Body); res.StatusCode != http.StatusBadRequest {
				t.Errorf("%s %s", res.Status, body)
			}
		})
	}
}
