package androidtv

import (
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
	"github.com/eyadsibai/rimokon/core/internal/testguard"
)

// The network goes while the TV listens. Nobody is told that the TV has all of it, also when the person was done
// before the connection gave up.
func TestTalk_TheNetworkGoes(t *testing.T) {
	if !testguard.OwnNetwork(t) {
		return
	}
	for _, done := range []bool{true, false} {
		gate := simkit.NewGate()
		tv, d := pairedWith(t, nil, atvremote.Options{Gate: gate})
		set(t, tv, map[string]any{"voice_mode": "accept"})
		sound, ended := make(chan []byte, 2), make(chan error, 1)
		sound <- spoken(t)
		go func() { ended <- d.Talk(bg, sound, func() {}) }()
		eventually(t, "the TV listens", func() bool { v := tv.State().Voice; return v != nil && v.Bytes > 0 })
		if err := gate.Deafen(); err != nil {
			t.Fatal(err)
		}
		sound <- spoken(t)
		if done {
			close(sound)
		}
		select {
		case err := <-ended:
			says(t, err, device.ErrUnreachable, "the connection to the TV closed")
		case <-time.After(20 * time.Second):
			t.Fatal("it goes on")
		}
	}
}
