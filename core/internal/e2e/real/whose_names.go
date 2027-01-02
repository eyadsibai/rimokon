//go:build linux || darwin

package real

import (
	"context"
	"fmt"
	"io"
	"time"
)

// namesArg has the program only print what the TV at an address names, as whose_video does with an LG. So whoever
// has a Samsung, or an Android TV that plays over DLNA, can say how theirs answers (#824).
const namesArg = "--what-it-names"

// whatItNames asks the TV twice a second and prints each change, until ctx is over. It sends the TV nothing else.
func whatItNames(ctx context.Context, host string, out io.Writer) error {
	r := &runner{root: "/nowhere"}
	r.selection.TV.Host = host
	player, err := r.findPlayer(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "This is what the TV says is on it, each time that changes. Ctrl-C ends it.")
	n := &onScreen{r: r, player: player, began: time.Now()}
	for printed := 0; ctx.Err() == nil; r.pause(ctx, 500*time.Millisecond) {
		n.look(ctx)
		for ; printed < len(n.said); printed++ {
			fmt.Fprintf(out, "%.1f s: %s\n", n.said[printed].at.Seconds(), n.said[printed].text(r))
		}
	}
	return nil
}
