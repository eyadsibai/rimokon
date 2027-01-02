package roku

import (
	"cmp"
	"context"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// Inventory asks the Roku at the saved address whether it's on and what's open. Another Roku there isn't this one's
// answer. One whose settings keep its apps to itself is on all the same.
func (d *Driver) Inventory(ctx context.Context, conf device.Config) device.Inventory {
	s, err := d.endpointAt(conf.Host)
	if err != nil {
		return device.Inventory{}
	}
	defer s.Close()
	r, err := s.readReceiver(ctx)
	if err != nil {
		return device.Inventory{}
	}
	out := device.Inventory{Reachable: true, Power: "standby"}
	if !r.On() {
		return out
	}
	out.Power = "on"
	if app, err := s.Foreground(ctx); err == nil {
		out.App = cmp.Or(app.ID, "home")
	}
	return out
}
