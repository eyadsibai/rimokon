//go:build go1.25

package mpris

import (
	"context"
	"io"
	"testing"
	"testing/synctest"
	"time"
)

// A call's Pause that is long on its way, to a TV that answers slowly, doesn't come after somebody's own key. It's
// given up when that key goes. One of another remote goes at once.
func TestALatePauseDoesntComeAfterSomebodysKey(t *testing.T) {
	for name, press := range map[string]func(*bridge){
		"a media key": func(b *bridge) {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.press("", "sh", "-c", ":")
		},
		"another remote's key": func(b *bridge) { b.pressedElsewhere(Pressed{TV: "den", Default: true}) },
	} {
		synctest.Test(t, func(t *testing.T) {
			b := &bridge{o: Options{Stderr: io.Discard}}
			b.ctx, b.stop = context.WithCancel(t.Context())
			defer b.stop()
			c := callBegins(t, &pretendTV{now: film("playing"), reaches: 20 * time.Second})
			b.held = c.hold
			time.Sleep(time.Second)
			press(b)
			b.work.Wait()
			if late := time.Since(c.tv.began); late > time.Second+arrivesWait {
				t.Errorf("%s waited until %s", name, late)
			}
			time.Sleep(time.Minute)
			c.ends()
			t.Log(name)
			c.check(t, nil, nil)
		})
	}
}
