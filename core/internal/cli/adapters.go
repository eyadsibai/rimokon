package cli

import (
	"context"
	"fmt"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
)

// rimokon adapters [--json]: the HDMI-CEC adapters on this computer, one a line (its port, for
// RIMOKON_TV_<name>="cec <port>", and its type) or as JSON, as the Python cectv's find listed
// them. It needs no TV set up, and rimokon setup finds what to offer with it.

// adaptersForm says whether the words are rimokon adapters.
func adaptersForm(words []string) bool { return len(words) > 0 && words[0] == "adapters" }

// adapters runs rimokon adapters with its arguments. cec-client runs meanwhile, holding the
// adapter: a signal that ends rimokon stops it first.
func (b *rimokon) adapters(ctx context.Context, args []string) int {
	if len(args) > 1 || len(args) == 1 && args[0] != "--json" {
		fmt.Fprintln(b.stderr, naming.New+": usage: rimokon adapters [--json]")
		return 2
	}
	drv, err := device.Open(device.Config{Kind: "cec"})
	if err == nil {
		code := b.stoppably(ctx, func(ctx context.Context) int {
			err = drv.(device.OwnCommander).OwnCommand(ctx, "find", args, b.stdout)
			return 0
		})
		if code != 0 { // by a signal
			return code
		}
	}
	if err != nil {
		fmt.Fprintf(b.stderr, "%s: %v\n", naming.New, err)
		return 1
	}
	return 0
}
