package mpris

import "testing"

// A key for another TV than the one with what the call paused is nothing to the call.
func TestWhichTVsKeyEndsACallsSay(t *testing.T) {
	den, hall := Pressed{TV: "den", Default: true}, Pressed{TV: "hall"}
	for name, c := range map[string]struct {
		cast castState
		own  string // the TV it's for, when that's not the default one
		key  Pressed
		ends bool
	}{
		"the default TV's app, and its key":               {nil, "", den, true},
		"the default TV's app, and another TV's key":      {nil, "", hall, false},
		"a cast on the default TV, and its key":           {castState{"state": "paused", "tv": "den"}, "", den, true},
		"a cast on another TV, and that one's key":        {castState{"state": "paused", "tv": "hall"}, "", hall, true},
		"a cast on another TV, and the default one's key": {castState{"state": "paused", "tv": "hall"}, "", den, false},
		"a cast on several TVs":                           {castState{"state": "paused", "group": []any{}}, "", hall, true},
		"a cast on speakers, and the default TV's key":    {castState{"state": "paused", "speakers": []any{"kitchen"}}, "", den, false},
		"a cast that has ended, and the default TV's key": {castState{"state": "idle", "tv": "hall"}, "", den, true},
		"a TV of its own, and its key":                    {nil, "hall", hall, true},
		"a TV of its own, and the default one's key":      {nil, "hall", den, false},
		"a cast on another TV than its own, and its key":  {castState{"state": "paused", "tv": "den"}, "hall", den, true},
	} {
		b := &bridge{o: Options{TV: c.own}, cast: c.cast, held: newHold(nil)}
		b.pressedElsewhere(c.key)
		if b.held.isTaken() != c.ends || b.pressedAt.IsZero() == c.ends {
			t.Errorf("%s: somebody has the say now: %t, and a key was pressed: %t; want %t", name, b.held.isTaken(), !b.pressedAt.IsZero(), c.ends)
		}
	}
}
