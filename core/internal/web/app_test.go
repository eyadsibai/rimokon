package web

import (
	"slices"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// A TV that's off may be woken for an app, which takes longer than most commands may (#270).
func TestAnAppMayWakeItsTV(t *testing.T) {
	f, b := newFake(t)
	var given time.Duration
	b.run1 = func(argv []string, limit time.Duration, in string) (bool, string) {
		if slices.Contains(argv, "app") {
			given = limit
		}
		return f.run(argv, limit, in)
	}
	f.set("living", "", listOf("living", "netflix", true))
	shown(t, b)
	if _, err := b.app(object{"app": "netflix"}); err != nil {
		t.Fatal(err)
	}
	if given < device.AppLaunchWait {
		t.Errorf("the page gives it %v, and it may take %v", given, device.AppLaunchWait)
	}
}
