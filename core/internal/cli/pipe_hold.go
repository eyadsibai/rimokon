package cli

import (
	"context"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// A key that a remote holds down through Rimokon's own pipe (pipe.go).

// holdLimit is how long a key stays down if nothing lets it go.
var holdLimit = 30 * time.Second

// readyLine is the pipe's first line once it takes commands.
func readyLine(s device.Session) string {
	o := jsonv.NewObject().Set("ready", true).Set("keyboard", false)
	if k, ok := s.(device.InfoKeyer); ok && !k.InfoKey() {
		o.Set("info", false)
	}
	if l, ok := s.(device.LongPresser); ok {
		var names []any
		for _, k := range l.LongPressKeys() {
			names = append(names, string(k))
		}
		o.Set("hold_keys", names)
	}
	return jsonv.Dumps(o, false)
}

// heldKey is the key that's down, if one is.
type heldKey struct {
	device.Held
	name    string
	expires <-chan time.Time
}

// press holds name down. Whatever was held has been let go by then.
func (h *heldKey) press(ctx context.Context, l device.LongPresser, name string) error {
	held, err := l.KeyDown(ctx, device.Key(name))
	if err != nil {
		return err
	}
	*h = heldKey{held, name, time.After(holdLimit)}
	return nil
}

// is says whether name is the key that's down.
func (h *heldKey) is(name string) bool { return h.Up != nil && strings.EqualFold(h.name, name) }

// letGo lets go of it, if one is.
func (h *heldKey) letGo() error {
	up := h.Up
	*h = heldKey{}
	if up == nil {
		return nil
	}
	return up()
}
