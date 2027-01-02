package doctor

import (
	"context"
	"errors"

	"github.com/eyadsibai/rimokon/core/internal/bluetooth"
	"github.com/eyadsibai/rimokon/core/internal/screen"
)

// checkBluetooth is whether this computer's sound can go over Bluetooth. Few people need that, so what's
// missing is no fault. It asks this computer's own services only, and looks for no device.
func checkBluetooth(ctx context.Context, r *Report) {
	status, said, fix := bluetoothSays(bluetooth.Ready(ctx, screen.Pactl{}))
	r.add("bluetooth", status, "this computer's sound", said, fix)
}

func bluetoothSays(why error) (status Status, said, fix string) {
	if why == nil {
		return OK, "can go to a speaker, or to a TV that takes it", ""
	}
	var lack *bluetooth.Lack
	if errors.As(why, &lack) {
		return Skip, lack.What, lack.Fix
	}
	return Skip, "not checked: " + why.Error(), ""
}
