package dlna

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
	"github.com/eyadsibai/rimokon/core/internal/testguard"
)

// A remote's volume or mute key that goes over DLNA (Samsung's, with volume limits) isn't sent once the
// network is back: its connection is only made then.
func TestAKeysVolumeNeverComesLate(t *testing.T) {
	if !testguard.OwnNetwork(t) {
		return
	}
	for action, c := range map[string]struct {
		do   func(ctx context.Context, host string) error
		sent string
	}{
		"SetVolume": {func(ctx context.Context, host string) error { return SetVolume(ctx, host, 20) }, "SetVolume DesiredVolume=20"},
		"SetMute":   {func(ctx context.Context, host string) error { return SetMute(ctx, host, true) }, "SetMute DesiredMute=1"},
	} {
		t.Run(action, func(t *testing.T) {
			tv := newRenderer(t)
			tv.answer(action, "<ok/>")
			tv.described = func() {
				if err := simkit.Deafen(tv.ln); err != nil {
					t.Error(err)
				}
				time.AfterFunc(2*time.Second, func() { simkit.Hear(tv.ln) })
			}
			p := keypress.New(func(string) {}).At("key", time.Now())
			defer p.Done()
			began := time.Now()
			if err := c.do(p.In(t.Context()), tv.host); !errors.Is(err, keypress.ErrLate) || time.Since(began) > 1900*time.Millisecond {
				t.Errorf("a key's: %v after %v", err, time.Since(began))
			}
			time.Sleep(3 * time.Second)
			if got := tv.sent(); len(got) != 0 {
				t.Errorf("the TV got %q", got)
			}
			// a single command's comes when it can
			if err := c.do(t.Context(), tv.host); err != nil || !slices.Equal(tv.sent(), []string{c.sent}) {
				t.Errorf("a command's: %v, the TV got %q", err, tv.sent())
			}
		})
	}
}
