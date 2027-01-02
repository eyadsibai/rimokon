package androidtv

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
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
		tv, d := aListener(t, atvremote.Options{Gate: gate})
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

// A Ctrl-C while the sound can't get to the TV, and this computer keeps no more of it: it ends about as soon as ever, and
// doesn't wait until the connection is given up.
func TestTalk_StoppedWithoutTheNetwork(t *testing.T) {
	if !testguard.OwnNetwork(t) {
		return
	}
	gate := simkit.NewGate()
	_, d := aListener(t, atvremote.Options{Gate: gate})
	ctx, stop := context.WithCancel(bg)
	defer stop()
	sound, ended := make(chan []byte), make(chan error, 1)
	go func() { ended <- d.Talk(ctx, sound, func() {}) }()
	sound <- spoken(t)
	sound <- spoken(t) // (by then the TV listens)
	if err := gate.Deafen(); err != nil {
		t.Fatal(err)
	}
	sound <- make([]byte, 8<<20) // (far more than that)
	asked := time.Now()
	stop()
	select {
	case err := <-ended:
		if took := time.Since(asked); !errors.Is(err, context.Canceled) || took > keypress.SoundWait-time.Second {
			t.Errorf("after %v: %v", took, err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("it goes on")
	}
}
