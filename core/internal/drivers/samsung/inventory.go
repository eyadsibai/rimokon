package samsung

import (
	"context"
	"net/http"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

// REST status needs no pairing WebSocket. Unlike the command session, the
// inventory neither remembers another address nor treats a missing power field
// as "on".
func (d *Driver) Inventory(ctx context.Context, conf device.Config) device.Inventory {
	wait := route.Wait(conf.Host, 3*time.Second)
	reader := client(conf.Host, wait)
	reader.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	in, ok := d.readDeviceInfo(ctx, conf.Host, wait, reader)
	if !ok || !in.described {
		return device.Inventory{}
	}
	if saved := config.NormMAC(conf.Field("mac")); saved != "" {
		// The one saved may be the TV's cable's, which the info doesn't have
		if got := config.NormMAC(in.wifi()); got != "" && got != saved {
			at := macOf(conf.Host)
			if here := config.NormMAC(at); here != saved && (here != got || !d.tookAt(at)) {
				return device.Inventory{}
			}
		}
	}
	power, _ := in.dev.Get("PowerState").(string)
	out := device.Inventory{Reachable: true, Power: power}
	if power == "on" || power == "" {
		if v, err := d.volume(ctx, conf.Host); err == nil && v.Known {
			out.Volume = &v.Level
		}
	}
	return out
}
