package qthost

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
	"github.com/eyadsibai/rimokon/core/internal/shared/ws/wsserver"
)

// door is where the window comes in: a port that only this computer reaches, and only until the window is there. It
// opens once, for whoever says the word, which is in a file that only this user can read.
type door struct {
	listener net.Listener
	server   *http.Server
	word     string
	used     atomic.Bool
	window   chan *wsserver.Conn
}

func newDoor() (*door, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("no word for the window: %w", err)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("no port for the window: %w", err)
	}
	d := &door{listener: l, word: hex.EncodeToString(b), window: make(chan *wsserver.Conn, 1)}
	rimokonlog.NoteSecret(d.word)
	d.server = &http.Server{Handler: d, ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 16 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	go d.server.Serve(l)
	return d, nil
}

func (d *door) address() string { return d.listener.Addr().String() }

// close closes the port. The window's connection isn't the server's any more, and stays.
func (d *door) close() { d.server.Close() }

func (d *door) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	why := ""
	switch word := strings.TrimPrefix(r.URL.Path, "/"); {
	case len(r.Header.Values("Origin")) > 0: // a browser names the page that asks. Qt's WebSocket has no page
		why = "a website asked for it"
	case r.Host != d.address(): // a page can reach this port by a name of its own, which a browser takes for that page's
		why = "it was asked for by another name"
	case subtle.ConstantTimeCompare([]byte(word), []byte(d.word)) != 1:
		why = "the word was wrong"
	case !d.used.CompareAndSwap(false, true):
		why = "the word was used already"
	}
	if why != "" {
		rimokonlog.LogSafe("window", "WARN", "a connection to the window's bridge was refused: "+why, "")
		http.Error(w, "this is for Rimokon's own window", http.StatusForbidden)
		return
	}
	if s, err := wsserver.Upgrade(w, r, 0); err == nil {
		d.window <- s
	}
}
