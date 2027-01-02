package cli

import (
	"slices"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/mpris"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/demomode"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
)

// A rimokon mpris that runs here pauses what plays during a call (#190). Whoever plays, pauses or stops it
// meanwhile has the say from then on, by whichever of Rimokon's remotes: it's told of their keys, as a TV that
// was paused already says nothing of another pause.

// playKeys are the keys that say what becomes of what plays. (Any other changes what the TV says of it.)
var playKeys = []string{"PLAY", "PAUSE", "PLAYPAUSE", "STOP"}

// pressed is for keys that somebody gives the TV.
func (c *command) pressed(keys ...string) { c.tellsKeys()(keys...) }

// pressedIn is for those that a remote will give its pipe, in lines such as key PAUSE.
func (c *command) pressedIn(presses *keypress.Presses) {
	tell := c.tellsKeys()
	presses.Seen(func(line string) {
		if cmd, key, _ := strings.Cut(strings.TrimSpace(line), " "); cmd == "key" || cmd == "hold" {
			tell(key)
		}
	})
}

// tellsKeys tells of the play keys among those that this TV gets. Nothing is told of a TV at an address that
// isn't its own, nor of the demo's.
func (c *command) tellsKeys() func(keys ...string) {
	if c.tv == "" || config.OtherAddress(or(c.kind, config.DefaultKind)) != "" || demomode.Active() != nil {
		return func(...string) {}
	}
	look := mpris.Look{Config: config.ConfigFile(), Pressed: &mpris.Pressed{TV: c.tv, Default: c.tv == c.savedTV()}}
	return func(keys ...string) {
		if slices.ContainsFunc(keys, func(key string) bool { return slices.Contains(playKeys, strings.ToUpper(key)) }) {
			mpris.Tell(look)
		}
	}
}
