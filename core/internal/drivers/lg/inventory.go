package lg

import (
	"context"
	"io"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
)

// The renderer and webOS share the row's deadline. Either can answer alone.
func (d *Driver) Inventory(ctx context.Context, _ device.Config) device.Inventory {
	renderer := make(chan dlna.Inventory, 1)
	go func() { renderer <- dlna.ReadInventory(ctx, d.conf.host) }()
	power, app := d.inventoryPeek(ctx)
	st := <-renderer
	return device.Inventory{
		Reachable: power != "" || app != "" || st.Playback != "" || st.Volume != nil || st.Muted != nil,
		Power:     power, App: app, Playback: st.Playback, Volume: st.Volume, Muted: st.Muted,
	}
}

// Use peekTV's quiet read, but only with this configured TV's own key.
// A host override must never supply another TV's key or move a pairing.
func (d *Driver) inventoryPeek(ctx context.Context) (string, string) {
	tv, key, wait := d.quietly(ctx)
	if tv == nil {
		return "", ""
	}
	return peekWithRegistration(ctx, tv, wait, true, true, func() error {
		return tv.registerSavedKey(ctx, pair.Path("lg", d.conf.name, clientKey), key)
	})
}

// quietly is the TV set up, its own key and how long it may be asked; nil when it can't be asked
// without a pairing prompt.
func (d *Driver) quietly(ctx context.Context) (tv *TV, key string, wait time.Duration) {
	path := pair.Path("lg", d.conf.name, clientKey)
	if ctx.Err() != nil || d.conf.host == "" || strings.ContainsAny(d.conf.host, "/@?#") || !keyRecentlyTaken(path, d.conf.host) {
		return nil, "", 0
	}
	key, ok := pair.Load(path)
	if !ok || key == "" {
		return nil, "", 0
	}
	wait = 3 * time.Second
	if deadline, ok := ctx.Deadline(); ok {
		wait = min(wait, time.Until(deadline))
	}
	if wait <= 0 {
		return nil, "", 0
	}
	return &TV{conf: d.conf, host: d.conf.host, port: d.port, say: io.Discard}, key, wait
}

// OnNow is what the TV says of its power (device.OnReader).
func (d *Driver) OnNow(ctx context.Context) device.Power {
	tv, key, wait := d.quietly(ctx)
	if tv == nil || d.conf.elsewhere() {
		return ""
	}
	said := make(chan device.Power, 1)
	peekWithRegistration(ctx, tv, wait, false, false, func() error {
		if err := tv.registerSavedKey(ctx, pair.Path("lg", d.conf.name, clientKey), key); err != nil {
			return err
		}
		p, err := tv.call("ssap://com.webos.service.tvpower/power/getPowerState", nil)
		if err == nil {
			said <- powerSaid(p)
		}
		return err
	})
	select {
	case power := <-said:
		return power
	default:
		return ""
	}
}

// powerSaid reads getPowerState's answer. A TV on its way to another state names that in "processing",
// while it still says Active.
func powerSaid(p *jsonv.Object) device.Power {
	state := jsonv.Str(p.Get("state"))
	switch {
	case state == "Active Standby", state == "Suspend", state == "Power Off", powerOn(state) && jsonv.Truthy(p.Get("processing")):
		return device.Asleep
	case state == "Screen Off":
		return device.Dark
	case powerOn(state):
		return device.On
	}
	return ""
}
