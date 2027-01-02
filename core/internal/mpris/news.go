package mpris

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/runtime"
)

// Look is what a rimokon status --json learnt of the TV, told to a rimokon mpris that runs: with
// the bar or a remote open, the TV is asked all the time already, and the player knows what
// they do as soon as they do.
type Look struct {
	Config  string    `json:"config"`            // the settings the TV is in
	Started time.Time `json:"started"`           // when the TV was asked
	Code    int       `json:"code"`              // rimokon tv status's exit code
	Text    string    `json:"text"`              // and what it prints
	Pressed *Pressed  `json:"pressed,omitempty"` // it's no look: somebody pressed a key
}

// Pressed is a play, a pause or a stop that somebody gives a TV, by another of Rimokon's remotes than the media keys.
type Pressed struct {
	TV      string `json:"tv"`
	Default bool   `json:"default"` // it's the TV that a command is for when it names none
}

const lookMax = 64 << 10

// newsSocket is where rimokon mpris listens, in the caster's private folder dir.
func newsSocket(dir string) string { return filepath.Join(dir, "mpris.sock") }

// Tell gives a look at the TV that a plain rimokon tv status is for to a rimokon mpris, if one
// runs here. It never waits for it.
func Tell(l Look) {
	dir, err := runtime.Find("cast")
	if err != nil || dir == "" {
		return
	}
	c, err := net.DialUnix("unixgram", nil, &net.UnixAddr{Name: newsSocket(dir), Net: "unixgram"})
	if err != nil {
		return // none runs, or an older one
	}
	defer c.Close()
	if text, err := json.Marshal(l); err == nil && len(text) <= lookMax {
		_ = c.SetWriteDeadline(time.Now().Add(50 * time.Millisecond)) // (one that hangs)
		_, _ = c.Write(text)
	}
}

// listen has the looks at the TV of these settings that others tell of go to heard, and pressed told of
// each key, until the connection it gives is closed. There's one rimokon mpris at a time: a socket that's there was
// left by one that was killed.
func listen(dir, config string, heard chan<- Look, pressed func(Pressed)) (*net.UnixConn, error) {
	addr := &net.UnixAddr{Name: newsSocket(dir), Net: "unixgram"}
	c, err := net.ListenUnixgram("unixgram", addr)
	if errors.Is(err, syscall.EADDRINUSE) {
		os.Remove(addr.Name)
		c, err = net.ListenUnixgram("unixgram", addr)
	}
	if err != nil {
		return nil, err
	}
	go func() {
		text := make([]byte, lookMax+1)
		for {
			n, err := c.Read(text)
			if err != nil {
				return
			}
			var l Look
			if n > lookMax || json.Unmarshal(text[:n], &l) != nil || l.Config != config {
				continue
			}
			if l.Pressed != nil {
				pressed(*l.Pressed)
				continue
			}
			select {
			case heard <- l:
			default: // it's asking the TV itself, and has as many as it needs
			}
		}
	}()
	return c, nil
}
