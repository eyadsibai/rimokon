//go:build linux || darwin

package firetv

import (
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/androidkeys"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
)

// A call pauses the app that plays, and has the same one play on: by its media session, as another app may be on the
// screen. Android before 11 has no quick command for that, and gets the keys.
func TestTheAppThatPlaysIsPausedAndPlaysOn(t *testing.T) {
	code := func(key string) int { code, _ := androidkeys.Media(key); return code }
	for _, version := range []int{5, 6, 7, 8, 14} {
		t.Run(strconv.Itoa(version), func(t *testing.T) {
			tv := newTV(t, map[string]any{"fire_os": version, "app": "com.netflix.ninja",
				"playing": map[string]any{"package": "com.netflix.ninja", "title": "A Film", "state": 3, "position": 100}}, nil).pair()
			before := tv.State().Authenticated
			link, err := tv.d.FollowApp(pair.ByItself(t.Context()))
			if err != nil || link == nil {
				t.Fatal(link, err)
			}
			defer link.Close()
			says := func(state string) {
				t.Helper()
				now, err := link.Now(t.Context())
				if err != nil || now == nil || now.State != state || now.Package != "com.netflix.ninja" || now.App != "Netflix" || now.Title != "A Film" ||
					now.Position < 100*time.Second || now.Position > 110*time.Second {
					t.Errorf("it's %+v, %v; want it %s", now, err, state)
				}
			}
			says("playing")
			for _, play := range []bool{false, true} {
				if err := link.Tell(t.Context(), play); err != nil {
					t.Error(err)
				}
				says(map[bool]string{true: "playing", false: "paused"}[play])
			}
			keys := []int{code("pause"), code("play")}
			if version >= 8 {
				keys = nil
			}
			if s := tv.State(); !slices.Equal(s.Keys, keys) || s.Authenticated != before+1 || len(s.Unknown) > 0 {
				t.Errorf("keys %v, want %v; %d connections; it doesn't know %q", s.Keys, keys, s.Authenticated-before, s.Unknown)
			}
			tv.set(map[string]any{"power": "Asleep"})
			if now, err := link.Now(t.Context()); now != nil || err != nil {
				t.Errorf("off, it plays %+v, %v", now, err)
			}
			tv.set(map[string]any{"drop": true})
			if now, err := link.Now(t.Context()); !errors.Is(err, device.ErrUnreachable) {
				t.Errorf("gone, it plays %+v, %v", now, err)
			}
		})
	}
}

// Nobody asked for it, so a TV that doesn't know this computer isn't made to ask about it.
func TestFollowingAnAppDoesntPair(t *testing.T) {
	tv := newTV(t, nil, nil)
	if link, err := tv.d.FollowApp(t.Context()); link != nil || !errors.Is(err, device.ErrNotPaired) {
		t.Errorf("a link %v, %v", link, err)
	}
	if n := tv.State().Prompts; n != 0 {
		t.Errorf("the TV asked %d times", n)
	}
}
