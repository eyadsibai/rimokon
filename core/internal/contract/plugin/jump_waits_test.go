//go:build linux || darwin

package plugin

import "testing"

// A TV that takes no jump while it's paused goes there once it plays again (#782). Until then the panel has where it goes
// on from, in place of how far along it is. Play shows it going on from there at once, before the next status.
func TestWhatPlaysSaysThatAJumpWaits(t *testing.T) {
	t.Parallel()
	s := startService(t, folders()[0]) // the widget's alone
	casting := func(state string, waits bool) {
		s.all["cast"] = map[string]any{"state": state, "title": "Holiday.mp4", "tv": "den", "position": 200, "duration": 1800,
			"index": 0, "count": 1, "live": false, "jump_waits": waits}
		s.comes()
	}
	casting("paused", false)
	s.is("service.trackState", []string{"Paused", "3:20 / 30:00"})
	casting("paused", true)
	s.is("service.trackState", []string{"Paused", "goes on from 3:20"})
	s.holds("'cast resume'")
	s.js("service.playPause()")
	s.is("service.trackState", []string{"Playing", "3:20 / 30:00"})
	s.is("service.casting.jump_waits", false)
	s.letsGo()
	s.until("service.busy", false)
	casting("playing", true) // the TV hasn't said yet that it plays
	s.is("service.trackState", []string{"Playing", "3:20 / 30:00"})
}
