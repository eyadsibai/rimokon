package cli

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/mpris"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
)

// anyKeyDriver is a TV that takes any key.
type anyKeyDriver struct{ answeringDriver }

func (anyKeyDriver) Connect(context.Context, device.PairMode) (device.Session, error) {
	return keysTV{did: new([]string)}, nil
}

// pausing is a remote in which somebody presses Pause, and leaves it.
type pausing struct{}

func (pausing) Remote(ctx context.Context, _ *os.File, _ io.Writer) error {
	keypress.Pressed(ctx, "PAUSE")
	return nil
}

// keysTold is which keys this player was told of since the last time.
func keysTold(t *testing.T, player *net.UnixConn) (keys []mpris.Pressed) {
	t.Helper()
	mpris.Tell(mpris.Look{Text: "the end"})
	player.SetReadDeadline(time.Now().Add(20 * time.Second))
	for b := make([]byte, 1<<16); ; {
		n, err := player.Read(b)
		if err != nil {
			t.Fatal(err)
		}
		var l mpris.Look
		if err := json.Unmarshal(b[:n], &l); err != nil {
			t.Fatal(err)
		}
		if l.Text == "the end" {
			return keys
		}
		if l.Pressed == nil || l.Config != config.ConfigFile() {
			t.Fatalf("it told %+v", l)
		}
		keys = append(keys, *l.Pressed)
	}
}

// Somebody's play, pause and stop are told to the media keys' program, by whichever of Rimokon's remotes they come,
// with the TV that they're for (#190). No other key is.
func TestKeysForWhatPlaysAreTold(t *testing.T) {
	player := listeningPlayer(t)
	t.Setenv(config.AddressVariable("lg"), "") // (the tests' own seal)
	settings := config.NewDict()
	settings.Set("BEAM_TV", "den")
	settings.Set("BEAM_TV_den", "lg 127.0.0.1")
	settings.Set("BEAM_TV_hall", "lg 127.0.0.2")
	on := func(tv string) *command {
		return &command{beam: &beam{settings: settings, stdout: io.Discard, stderr: io.Discard}, tv: tv, kind: "lg", drv: anyKeyDriver{answeringDriver{answering{info: device.Info{Kind: "lg"}}}}}
	}
	inPipe := func(c *command, line string) {
		presses := keypress.New(func(string) {})
		c.pressedIn(presses)
		lines, stop := presses.Lines(strings.NewReader(line))
		defer stop()
		<-lines
	}
	for _, c := range []struct {
		what string
		does func(*command)
		keys int
	}{
		{"rimokon pause", func(c *command) { c.media(t.Context(), "pause") }, 1},
		{"rimokon ff", func(c *command) { c.media(t.Context(), "ff") }, 0}, // the TV says that it's at another place
		{"rimokon key right play", func(c *command) { c.key(t.Context(), []string{"right", "play"}) }, 1},
		{"rimokon key up", func(c *command) { c.key(t.Context(), []string{"up"}) }, 0},
		{"rimokon key", func(c *command) { c.key(t.Context(), nil) }, 0},
		{"a remote's pipe: key PAUSE", func(c *command) { inPipe(c, "key PAUSE\n") }, 1},
		{"a remote's pipe: hold PLAY", func(c *command) { inPipe(c, "hold PLAY\n") }, 1},
		{"a remote's pipe: key UP", func(c *command) { inPipe(c, "key UP\n") }, 0},
		{"a remote's pipe: text PAUSE", func(c *command) { inPipe(c, "text PAUSE\n") }, 0},
		{"the remote in a terminal", func(c *command) { c.runRemote(t.Context(), pausing{}) }, 1},
	} {
		for tv, isDefault := range map[string]bool{"den": true, "hall": false} {
			c.does(on(tv))
			if got, want := keysTold(t, player), slices.Repeat([]mpris.Pressed{{TV: tv, Default: isDefault}}, c.keys); !slices.Equal(got, want) {
				t.Errorf("%s: told %v, want %v", c.what, got, want)
			}
		}
	}
}
