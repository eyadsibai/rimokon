//go:build linux || darwin

package firetv

import (
	"strconv"
	"testing"
)

// An app opens at the volume that its owner gave it, where the Fire TV can be told one. Elsewhere it opens at the
// volume there is, and a line says why (#789). One above the limit of right now keeps the app closed.
func TestAnAppsStartupVolume(t *testing.T) {
	const at = "[volume_limits]\ntimezone = 'UTC'\n[volume_limits.tv.den]\napp_startup = {'com.netflix.ninja' = 20}\n"
	until := func(most int) string {
		level := strconv.Itoa(most)
		return "quiet_hours = [{from = '00:00', to = '12:00', max = " + level + "}, {from = '12:00', to = '00:00', max = " + level + "}]\n"
	}
	const plugged = "the TV doesn't say its volume: the Fire TV doesn't know the volume: the TV or soundbar it's plugged into plays the sound. vol up and vol down work"
	for name, c := range map[string]struct {
		tv     map[string]any
		limit  string
		unset  string // why the volume stays as it is
		level  int
		closed bool
	}{
		"a stick":                        {tv: nil, unset: plugged, level: -1},
		"a stick, within a limit":        {tv: nil, limit: until(50), unset: plugged, level: -1},
		"a stick, above the limit":       {tv: nil, limit: until(15), closed: true, level: -1},
		"a set with Fire OS 5":           {tv: map[string]any{"fire_os": 5, "kind": "set"}, unset: plugged, level: -1},
		"a set with Fire OS 6":           {tv: map[string]any{"fire_os": 6, "kind": "set", "volume": 4, "max_volume": 60}, level: 20},
		"a set with Fire OS 6, louder":   {tv: map[string]any{"fire_os": 6, "kind": "set", "volume": 31, "max_volume": 60}, level: 20},
		"Fire OS 6, within a limit":      {tv: map[string]any{"fire_os": 6, "kind": "set", "volume": 4, "max_volume": 60}, limit: until(50), unset: "volume limit is 50 right now; this output has no safely bounded volume increase", level: 4},
		"Fire OS 6, down within a limit": {tv: map[string]any{"fire_os": 6, "kind": "set", "volume": 31, "max_volume": 60}, limit: until(50), level: 20},
		"a set with Fire OS 7":           {tv: map[string]any{"fire_os": 7, "kind": "set", "volume": 4, "max_volume": 60}, level: 20},
		"a set with Fire OS 8":           {tv: map[string]any{"fire_os": 8, "kind": "set", "volume": 4, "max_volume": 60}, limit: until(50), level: 20},
		"a set with Fire OS 14":          {tv: map[string]any{"fire_os": 14, "kind": "set", "volume": 4, "max_volume": 60}, level: 20},
		"Fire OS 14, within a limit":     {tv: map[string]any{"fire_os": 14, "kind": "set", "volume": 4, "max_volume": 60}, limit: until(50), unset: "volume limit is 50 right now; this output has no safely bounded volume increase", level: 4},
		"a set, above the limit":         {tv: map[string]any{"fire_os": 7, "kind": "set", "volume": 4, "max_volume": 60}, limit: until(15), closed: true, level: 4},
		"its loudest is quieter":         {tv: map[string]any{"fire_os": 7, "kind": "set", "volume": 4, "max_volume": 15}, unset: "this Fire TV's volume goes from 0 to 15", level: 4},
	} {
		t.Run(name, func(t *testing.T) {
			h := newTV(t, c.tv)
			h.settings(at + c.limit)
			before := h.tv.State()
			r := h.Run("rimokon", "app", "netflix")
			switch {
			case c.closed:
				r.Want(1, "", "rimokon: volume limit is 15 right now\n")
			case c.unset != "":
				r.Want(0, "launched Netflix\n", "rimokon: warning: opened Netflix, but couldn't set its startup volume (20): "+c.unset+"\n")
			default:
				r.Want(0, "launched Netflix\n", "")
			}
			after := h.tv.State()
			if opened := after.App == "com.netflix.ninja"; opened == c.closed {
				t.Errorf("it shows %q", after.App)
			}
			if c.level < 0 {
				c.level = before.Volume
			}
			if after.Volume != c.level {
				t.Errorf("the volume was %d and is %d, want %d", before.Volume, after.Volume, c.level)
			}
		})
	}
}
