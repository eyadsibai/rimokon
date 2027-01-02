package samsung

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	simtv "github.com/eyadsibai/rimokon/core/internal/sim/samsung"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
	"github.com/eyadsibai/rimokon/core/internal/testguard"
)

// A key held down over a network that goes: the driver against the simulated TV, for which the system drops
// every packet.

type holder struct {
	t    *testing.T
	tv   *simtv.Sim
	gate *simkit.Gate
	*session
	p *keypress.Presses
}

func aHolder(t *testing.T) holder {
	t.Helper()
	fresh(t, "")
	t.Setenv("BEAM_TEST_KEY_WAIT", "1")
	gate := simkit.NewGate()
	tv, err := simtv.Start(simtv.Options{Gate: gate})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tv.Close() })
	if err := tv.Set(map[string]any{"record_key_actions": true}); err != nil {
		t.Fatal(err)
	}
	h := holder{t, tv, gate, connect(t, New(device.Config{Kind: "samsung", Host: tv.Host()}).(*Driver)), keypress.New(func(string) {})}
	if on, err := h.PowerOn(h.p.In(t.Context())); !on || err != nil { // and its connection is open
		t.Fatal(on, err)
	}
	return h
}

func (h holder) hold(ctx context.Context) (device.Held, error) {
	press := h.p.At("hold", time.Now())
	defer press.Done()
	return h.KeyDown(press.In(ctx), "RIGHT")
}

// got waits for the TV to have had these, and no more.
func (h holder) got(want ...string) {
	h.t.Helper()
	var got []string
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		got = nil
		for _, a := range h.tv.State().KeyActions {
			got = append(got, a.Command+" "+a.Key)
		}
		if len(got) >= len(want) {
			break
		}
	}
	if !slices.Equal(got, want) {
		h.t.Errorf("the TV got %q, want %q", got, want)
	}
	if device.SignalsHeld() {
		h.t.Error("a signal still waits for the key")
	}
}

// The TV hangs up as it's asked whether it still answers (awake.go), and has nothing of the key: that goes on the next
// connection.
func TestAHoldAsTheTVHangsUp(t *testing.T) {
	h := aHolder(t)
	before := len(h.tv.State().Clients)
	time.Sleep(heardNow + 50*time.Millisecond) // a TV that said something just now isn't asked
	h.gate.Hold(simkit.Both)
	type pressed struct {
		device.Held
		err error
	}
	down := make(chan pressed, 1)
	go func() { held, err := h.hold(t.Context()); down <- pressed{held, err} }()
	time.Sleep(100 * time.Millisecond) // it's asked by then
	h.gate.Drop()
	h.gate.Release()
	held := <-down
	if held.err != nil {
		t.Fatal(held.err)
	}
	if err := held.Up(); err != nil {
		t.Error(err)
	}
	h.got("Press KEY_RIGHT", "Release KEY_RIGHT")
	if n := len(h.tv.State().Clients) - before; n != 1 {
		t.Errorf("%d more connections, want 1", n)
	}
}

// The TV never has the press, and hears that the key is up on the next connection: it might have had it.
func TestAPressThatIsLostIsLetGo(t *testing.T) {
	if !testguard.OwnNetwork(t) {
		return
	}
	h := aHolder(t)
	if err := h.gate.Deafen(); err != nil {
		t.Fatal(err)
	}
	if held, err := h.hold(t.Context()); !errors.Is(err, device.ErrUnreachable) || held.Up != nil {
		t.Errorf("held with %v", err)
	}
	h.got("Release KEY_RIGHT")
	h.gate.Hear()
	h.got("Release KEY_RIGHT")
}

// The network of the connection is gone when the key is let go, and another connection can be made.
func TestALostReleaseGoesOnAnotherConnection(t *testing.T) {
	if !testguard.OwnNetwork(t) {
		return
	}
	for name, stopped := range map[string]bool{"let go": false, "its remote is stopped": true} {
		t.Run(name, func(t *testing.T) {
			h := aHolder(t)
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			held, err := h.hold(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err := h.gate.Deafen(); err != nil {
				t.Fatal(err)
			}
			if stopped {
				stop()
			}
			if err := held.Up(); err != nil {
				t.Error(err)
			}
			h.got("Press KEY_RIGHT", "Release KEY_RIGHT")
			if err := held.Up(); err != nil { // once is enough
				t.Error(err)
			}
			h.got("Press KEY_RIGHT", "Release KEY_RIGHT")
		})
	}
}

// rimokon key --hold is stopped once nothing reaches the TV any more: that the key may still be down is more than that
// it was stopped.
func TestAStoppedHoldSaysThatTheKeyMayBeDown(t *testing.T) {
	if !testguard.OwnNetwork(t) {
		return
	}
	h := aHolder(t)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- h.d.HoldKey(ctx, "RIGHT", time.Minute) }()
	for end := time.Now().Add(5 * time.Second); len(h.tv.State().KeyActions) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the key was never pressed")
		}
	}
	h.gate.Hold(simkit.Both)
	defer h.gate.Release()
	if err := h.gate.Deafen(); err != nil {
		t.Fatal(err)
	}
	stop()
	if err := <-done; !errors.Is(err, device.ErrStillHeld) {
		t.Errorf("it said %v", err)
	}
}

// Nothing reaches the TV for a while: that's said soon, and the key is let go as soon as the TV answers again,
// whatever asks it.
func TestAKeyIsLetGoOnceTheTVIsBack(t *testing.T) {
	if !testguard.OwnNetwork(t) {
		return
	}
	for name, next := range map[string]func(h holder) error{
		"the poll":     func(h holder) error { _, err := h.PowerOn(h.p.In(t.Context())); return err },
		"another key":  func(h holder) error { return h.Key(h.p.In(t.Context()), "LEFT") },
		"another hold": func(h holder) error { held, err := h.hold(t.Context()); return errors.Join(err, held.Up()) },
	} {
		t.Run(name, func(t *testing.T) {
			h := aHolder(t)
			held, err := h.hold(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			h.gate.Hold(simkit.Both)
			if err := h.gate.Deafen(); err != nil {
				t.Fatal(err)
			}
			began := time.Now()
			if err := held.Up(); !errors.Is(err, device.ErrStillHeld) {
				t.Errorf("it said %v", err)
			}
			if took := time.Since(began); took > 8*time.Second {
				t.Errorf("that took %v", took)
			}
			h.got("Press KEY_RIGHT")
			h.gate.Release()
			h.gate.Hear()
			if err := next(h); err != nil {
				t.Fatal(err)
			}
			want := []string{"Press KEY_RIGHT", "Release KEY_RIGHT"}
			if name == "another hold" {
				want = append(want, want...)
			}
			h.got(want...)
			if keys := h.tv.State().Keys; name == "another key" && !slices.Equal(keys, []string{"KEY_RIGHT", "KEY_LEFT"}) {
				t.Errorf("the TV got %q", keys)
			}
		})
	}
}
