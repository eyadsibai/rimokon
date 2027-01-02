package dlnatv

import (
	"context"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
)

func (d *Driver) Inventory(ctx context.Context, conf device.Config) device.Inventory {
	host := conf.Host
	if d.known != nil {
		var err error
		if host, err = d.where(ctx, false); err != nil {
			return device.Inventory{} // another device's answer isn't this one's
		}
	}
	st := dlna.ReadInventory(ctx, host)
	return device.Inventory{
		Reachable: st.Playback != "" || st.Volume != nil || st.Muted != nil,
		Playback:  st.Playback, Volume: st.Volume, Muted: st.Muted,
	}
}
