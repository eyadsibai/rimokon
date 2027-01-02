package firetv

import (
	"context"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// statusAnswer is how long the TV has to say how it is. It's a variable for the tests.
var statusAnswer = 6 * time.Second

// Status is how the TV is. One that sleeps answers, with ErrOff.
func (s *session) Status(ctx context.Context) (device.Status, error) {
	st := device.Status{Name: s.name()}
	now, err := s.all(ctx, shellTV{s, statusAnswer})
	if err != nil {
		return st, err
	}
	s.learn(ctx)
	st.Power, st.Answered.Power = now.word(), true
	if !now.on() {
		return st, device.ErrOff
	}
	st.App, st.Answered.App = now.app, now.app != ""
	// A stick that isn't muted has nothing to say about the volume
	st.Volume, st.Answered.Volume = now.sound.volume(), now.sound.level >= 0 || now.sound.muted
	st.Playing = now.playing.InFront(now.app)
	return st, nil
}

// Inventory asks the TV at the saved address how it is (device.InventoryReader): nothing is woken, asked at its screen
// or saved.
func (d *Driver) Inventory(ctx context.Context, conf device.Config) device.Inventory {
	s, err := d.openAt(ctx, conf.Host, statusWait, nil)
	if err != nil {
		return device.Inventory{}
	}
	defer s.Close()
	now, err := s.all(ctx, shellTV{s, statusAnswer})
	if err != nil {
		return device.Inventory{}
	}
	out := device.Inventory{Reachable: true, Power: now.word()}
	if !now.on() {
		return out
	}
	out.App = now.app
	if now.sound.level >= 0 {
		out.Volume = &now.sound.level
	}
	if now.sound.muteKnown {
		out.Muted = &now.sound.muted
	}
	return out
}
