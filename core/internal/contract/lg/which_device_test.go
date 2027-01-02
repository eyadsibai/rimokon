//go:build linux || darwin

package lg

import (
	"slices"
	"strings"
	"testing"
)

// Where several TVs are set up, a message begins with the name of the one it's about: what the TV refuses, and what its
// pipe doesn't do. The pipe goes on with the next line (#651).
func TestARefusalSaysWhichTV(t *testing.T) {
	h := newTV(t)
	h.tvs("living", tvSettings("living", "lg", h.host), tvSettings("other", "roku", "127.0.0.60"))
	h.appendConfig(tvCaps)
	h.sim.Set(to{"volume": 25, "errors": to{"ssap://system/turnOff": "401 insufficient permissions"}})
	h.Rimokon("off").Want(1, "", "rimokon: living: off failed: 401 insufficient permissions\n")
	h.wantPower("Active")

	p := h.pipe().opened()
	p.send("key VOLUMEUP", "key LEFT")
	const refused = "rimokon: living: pipe: key: volume limit is 25 right now\n"
	h.Until("the refusal", func() bool { return strings.Contains(p.Err(), refused) })
	h.Until("the key after it", func() bool { return slices.Contains(h.state().Keys, "LEFT") })
	p.CloseInput()
	p.want(0, refused)
}
