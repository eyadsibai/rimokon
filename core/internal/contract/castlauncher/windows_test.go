//go:build linux || darwin

package castlauncher

import (
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// A window follows the cast with rimokon cast watch and fills its lists with videos and thumbs: no TV is
// needed, and no program called cast.
func TestWhatAWindowAsksTheCaster(t *testing.T) {
	t.Parallel()
	for name, settings := range map[string]string{
		"no TV": "", "a TV": "default = 'box'\n[tv.box]\nkind = 'dlna'\nhost = '127.0.0.9'\n", "its TV gone": "[tv.den]\nkind = 'dlna'\nhost = '127.0.0.9'\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := contract.New(t).With("RIMOKON_TV=box")
			h.ConfigTOML(settings)
			h.Rimokon("cast", "videos").Want(0, "[]\n", "")
			h.Rimokon("cast", "thumbs").Want(0, "", "")
			p := h.Start("cast", "watch")
			h.Until("the state", func() bool { return strings.HasSuffix(p.Out(), "\n") })
			if !strings.HasPrefix(p.Out(), `{"state": "idle"`) {
				t.Errorf("cast watch says %q", p.Out())
			}
			// The window ends it, and nothing of it stays: not one that it started, with the window's pipe open
			p.Signal(syscall.SIGTERM)
			h.Within(20*time.Second, "its end", p.Ended)
			h.Rimokon("cast", "quit").Want(0, "", "")
		})
	}
}

// A cast goes on when its TV is taken out of the settings, and a button for it is pressed by an app that
// still has that TV in RIMOKON_TV. What starts a cast needs the TV, and so does a command for that TV.
func TestACastsButtonsWithoutTheTVTheyreFor(t *testing.T) {
	t.Parallel()
	h := contract.New(t).With("RIMOKON_TV=gone")
	h.ConfigTOML("default = 'box'\n[tv.box]\nkind = 'dlna'\nhost = '127.0.0.9'\n")
	h.Stub("cast", `echo "$RIMOKON_TV: $*"`)
	for _, words := range []string{"pause", "resume", "toggle", "seek +30", "sub-offset +1", "next", "prev", "jump 2", "restart",
		"remove 1", "move 1 2", "clear", "stop", "status", "status --json", "quit", "resync"} {
		h.Rimokon(append([]string{"cast"}, strings.Fields(words)...)...).Want(0, "gone: "+words+"\n", "")
	}
	const gone = "rimokon: no TV called 'gone' (known: box)\n"
	h.Rimokon("cast", "film.mkv").Want(2, "", gone)
	h.Rimokon("cast", "add", "film.mkv").Want(2, "", gone)
	h.Rimokon("-t", "gone", "cast", "pause").Want(2, "", gone)
	h.Without("RIMOKON_TV").Rimokon("cast", "pause").Want(0, "box: pause\n", "")
}
