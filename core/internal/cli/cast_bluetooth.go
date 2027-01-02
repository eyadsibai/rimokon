package cli

import (
	"context"
	"os"

	"github.com/eyadsibai/rimokon/core/internal/caster"
)

// castsOverBluetooth has this computer's sound go over Bluetooth, to the TV that the command means, or to the
// device that it names. A name is that TV's only when the TV was named too (-t).
func (b *rimokon) castsOverBluetooth(ctx context.Context, args []string) int {
	name, err := caster.BluetoothName(args)
	if err != nil {
		return b.usage(err.Error())
	}
	if name != "" && !b.explicitTVSet {
		os.Setenv("RIMOKON_TV", "")
	}
	if args[0] != "play" {
		args = append([]string{"play"}, args...)
	}
	return b.runCast(ctx, "", args...)
}
