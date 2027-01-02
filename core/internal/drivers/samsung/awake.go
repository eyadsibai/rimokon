package samsung

import (
	"context"
	"encoding/binary"
	"errors"
	"sync/atomic"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
)

// Whether the TV answers on a connection that has been open for a while. Its system takes a key also
// while its programs hang, and they'd get to it whenever they're back (#760), so a remote's key goes
// only once a TV that hasn't said anything just now has answered a WebSocket Ping. A TV that has
// never answered one on this connection isn't waited for: it may not know them.

// heardNow is how long after hearing from the TV it isn't asked again.
const heardNow = 250 * time.Millisecond

type awake struct {
	heard  atomic.Int64 // when the TV last said anything, in Unix nanoseconds
	asked  uint64       // the number of the last Ping
	ponged atomic.Uint64
	news   chan struct{} // a Pong came
}

func (a *awake) hear() { a.heard.Store(time.Now().UnixNano()) }

func (a *awake) pong(payload []byte) {
	a.hear()
	if len(payload) == 8 && a.ponged.Swap(binary.BigEndian.Uint64(payload)) == 0 {
		rimokonlog.LogSafe("beam-core", "DEBUG", "samsung: the TV answers pings", "")
	}
	select {
	case a.news <- struct{}{}:
	default:
	}
}

// ask sends the next Ping.
func (c *channel) ask() error {
	c.awake.asked++
	return c.link.Ask(func() error { return c.conn.Ping(binary.BigEndian.AppendUint64(nil, c.awake.asked)) })
}

// answers waits for the TV to answer before ctx's press goes out: ErrLate when it doesn't in time.
func (c *channel) answers(ctx context.Context) error {
	a := &c.awake
	if !keypress.IsPress(ctx) || a.ponged.Load() == 0 || time.Since(time.Unix(0, a.heard.Load())) < heardNow {
		return nil
	}
	ctx, cancel := keypress.Until(ctx)
	defer cancel()
	if c.ask() != nil {
		return errClosed
	}
	for a.ponged.Load() < a.asked {
		select {
		case <-a.news:
		case <-c.done:
			return errClosed
		case <-ctx.Done():
			if err := context.Cause(ctx); errors.Is(err, keypress.ErrLate) {
				return err
			}
			return &remoteErr{device.ErrNoAnswer, "Connection timed out"}
		}
	}
	return nil
}
