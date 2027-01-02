//go:build linux || darwin

package web

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/roku"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// guestRoku is a guest at w for a Roku, which is behind the gate.
func guestRoku(t *testing.T, w *remote) (*roku.Sim, *simkit.Gate, guest) {
	t.Helper()
	gate := simkit.NewGate()
	r, err := roku.Start(roku.Options{Host: contract.Loopback(t), Port: roku.FreePort, SSDPPort: roku.FreePort, Gate: gate})
	must(t, err)
	t.Cleanup(func() { gate.Release(); r.Close() })
	w.ConfigTOML(fmt.Sprintf("default = 'living'\n[tv.living]\nkind = 'roku'\nhost = %q\napi_port = %d\nmac = '02:00:00:00:00:40'\n", r.Host(), r.Port()))
	w.start(startWeb{})
	return r, gate, w.guest("1h", 40)
}

// A guest's press on a Roku that hangs is given up like any other, and doesn't come later (#760).
func TestAGuestsPressOnARokuThatHangs(t *testing.T) {
	w := newRemote(t)
	w.Home = w.Without("RIMOKON_TEST_KEY_WAIT")
	r, gate, g := guestRoku(t, w)
	press := func(key string) object { return g.does("key", object{"key": key}) }
	w.Until("a first key", func() bool { return press("left")["ok"] == true }) // (a slow computer)
	gate.Hold(simkit.Both)
	began, told := time.Now(), make(chan object, 1)
	go func() { told <- press("up") }()
	var said object
	select {
	case said = <-told:
		gate.Release()
	case <-time.After(3500 * time.Millisecond): // more than a press has, also one that waits for its connection
		gate.Release()
		said = <-told
	}
	if took := time.Since(began); said["ok"] != false || took > 8*time.Second {
		t.Errorf("the guest is told %v after %v", said, took)
	}
	w.Until("the next key", func() bool { return press("down")["ok"] == true })
	if got := r.State().Keys; slices.Contains(got, "Up") {
		t.Errorf("the Roku got %q", got)
	}
}

// A Roku never says how loud it is, and its mute key turns the sound on as well as off.
func TestAGuestOnARoku(t *testing.T) {
	r, _, g := guestRoku(t, newRemote(t))

	status := g.does("status", object{})["data"].(object)
	for name, want := range (object{"answers": true, "can_keys": true, "can_media": true, "can_level": false, "volume": nil}) {
		equals(t, status[name], want)
	}
	for _, body := range []object{{"step": "up"}, {"mute": true}, {"mute": false}} {
		equals(t, g.does("volume", body)["ok"], false)
	}
	equals(t, len(r.State().Keys), 0)
	for _, key := range []string{"up", "down", "left", "right", "ok", "back"} {
		equals(t, g.does("key", object{"key": key})["ok"], true)
	}
	equals(t, g.does("volume", object{"step": "down"})["ok"], true)
	for _, cmd := range []string{"rew", "ff"} {
		equals(t, g.does("media", object{"cmd": cmd})["ok"], true)
	}
	for _, cmd := range []string{"stop", "pause"} { // it has no stop, and nothing is playing
		equals(t, g.does("media", object{"cmd": cmd})["ok"], false)
	}
	equals(t, r.State().Keys, []string{"Up", "Down", "Left", "Right", "Select", "Back", "VolumeDown", "Rev", "Fwd"})
}
