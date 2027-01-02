package web

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
	"github.com/eyadsibai/rimokon/core/internal/testguard"
)

// cutOff is a TV whose network goes before it has heard what it's told.
type cutOff struct {
	*slowTV
	net.Conn
	gate *simkit.Gate
}

func (c cutOff) Close() error { return c.Conn.Close() }

func (c cutOff) Mute(ctx context.Context, _ bool) error {
	for c.gate.Open() == 0 {
		time.Sleep(time.Millisecond)
	}
	if err := c.gate.Cut(); err != nil {
		return err
	}
	io.WriteString(c.Conn, "mute")
	<-ctx.Done()
	return ctx.Err()
}

// What a guest's press has on its way as the network goes never comes, though the network is back 3 seconds
// later: its connection has ended by then, as that of a command for the owner's press has (#760).
func TestAGuestsPressIsLostForGood(t *testing.T) {
	if !testguard.OwnNetwork(t) {
		return
	}
	var plain net.ListenConfig
	plain.SetMultipathTCP(false) // simkit.Deafen takes only TCP
	l, err := plain.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	must(t, err)
	defer l.Close()
	gate, heard := simkit.NewGate(), make(chan string, 1)
	behind := gate.Listener(l)
	go func() {
		if c, err := behind.Accept(); err == nil {
			said, _ := io.ReadAll(c)
			heard <- string(said)
		}
	}()
	s := fixedServer(t)
	_, key := pass(t, s, time.Hour, 40)
	s.connect = func(ctx context.Context, _ device.Config) (device.Session, error) {
		c, err := (&netdial.Dialer{}).DialContext(ctx, "tcp4", l.Addr().String())
		return cutOff{&slowTV{}, c, gate}, err
	}
	began := time.Now()
	if _, a := pressed(s, key, "volume", `{"mute":true}`); a.OK || a.Error != guestLate {
		t.Errorf("%+v", a)
	}
	time.Sleep(time.Until(began.Add(3 * time.Second)))
	must(t, gate.Hear())
	select {
	case said := <-heard:
		t.Errorf("the TV got %q", said)
	case <-time.After(4 * time.Second):
	}
}
