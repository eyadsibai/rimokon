package device

import "context"

// Inventory is a device's read-only observation. Empty strings and nil pointers
// mean the device did not say. Reachable requires a valid answer to a read.
type Inventory struct {
	Reachable bool
	Power     string
	App       string
	Playback  string
	Volume    *int
	Muted     *bool
}

// Power is a TV's answer to whether it's on; "" is none.
type Power string

const (
	On     Power = "on"     // its picture too, and it isn't turning off
	Dark   Power = "dark"   // on, without its picture
	Asleep Power = "asleep" // in standby, or turning off
)

// OnReader is a driver that can ask its TV whether it's on now. It asks only the TV set up, at its
// saved address, within ctx, and never discovers, wakes, pairs or has the TV show anything.
type OnReader interface {
	OnNow(ctx context.Context) Power
}

// InventoryReader is an opt-in status probe. It must use the supplied configured
// address, honor ctx, and never discover other devices, wake, launch, pair or
// update settings. A driver that cannot safely read a field leaves it unknown.
type InventoryReader interface {
	Inventory(ctx context.Context, conf Config) Inventory
}
