package cli

import (
	"context"
	"os"
	"slices"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dbus"
)

// openWindow opens one of the app's windows. What goes wrong is said on stderr. Nobody reads that when the desktop ran
// the command, for its menu or a key: then the desktop shows a notice, so that a click never does nothing (#162).
func (b *rimokon) openWindow(ctx context.Context, window string, args []string) int {
	code := b.startWindow(ctx, window, args)
	if code != 0 && !slices.Contains(args, "--check") && unread(os.Stderr) {
		command := map[string]string{"palette": "rimokon palette"}[window]
		if command == "" {
			command = "rimokon " + window + " --window"
		}
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		_ = dbus.Notice(ctx, "Rimokon's "+window+" window didn't open", "To see why, and what to do, run this in a terminal: "+command) // or there's nobody to tell
	}
	return code
}

// unread says whether nobody sees what's written to f: it's closed, /dev/null, or a socket, as the journal's is. A
// terminal, a pipe and a file have a reader.
func unread(f *os.File) bool {
	info, err := f.Stat()
	if err != nil {
		return true
	}
	nothing, err := os.Stat(os.DevNull)
	return info.Mode()&os.ModeSocket != 0 || err == nil && os.SameFile(info, nothing)
}
