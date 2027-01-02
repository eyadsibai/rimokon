package doctor

import (
	"errors"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/bluetooth"
)

// What this computer lacks for sound over Bluetooth is no fault of it, and comes with what to do.
func TestBluetoothSays(t *testing.T) {
	for _, c := range []struct {
		why       error
		status    Status
		said, fix string
	}{
		{nil, OK, "can go to a speaker, or to a TV that takes it", ""},
		{bluetooth.ErrOff, Skip, "Bluetooth is off on this computer", "turn it on, then try again"},
		{bluetooth.ErrNoAdapter, Skip, "this computer has no Bluetooth adapter", ""},
		{errors.New("the bus is gone"), Skip, "not checked: the bus is gone", ""},
	} {
		if status, said, fix := bluetoothSays(c.why); status != c.status || said != c.said || fix != c.fix {
			t.Errorf("%v: %v, %q, %q", c.why, status, said, fix)
		}
	}
}
