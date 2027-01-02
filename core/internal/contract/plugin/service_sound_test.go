//go:build linux || darwin

package plugin

import (
	"slices"
	"testing"
)

// The level and the mute shown are the linked speaker's, or else the TV's, and so is whether there's
// anything to turn. A level that nobody said isn't taken for 0, and a receiver, which has none that
// can be set, goes up and down by steps.
func TestWhoseSoundTheServiceShows(t *testing.T) {
	inBoth(t, func(t *testing.T, s *aService) {
		for _, c := range []struct {
			name    string
			tv      map[string]any
			speaker map[string]any
			shows   []any // the speaker's brand, can be turned, muted, the level, whether it's known and can be set
		}{
			{"a TV alone", map[string]any{"volume": 12, "muted": true}, nil, []any{false, true, true, 12, true, true}},
			{"a TV that's off", map[string]any{"on": false, "volume": nil, "muted": false}, nil, []any{false, false, false, 0, false, true}},
			{"a Sonos at the TV", map[string]any{"on": true, "volume": 12, "muted": true},
				map[string]any{"id": "arc", "kind": "sonos", "kind_name": "Sonos", "host": "a", "reachable": true, "volume": 30, "can_level": true, "muted": false},
				[]any{"Sonos", true, false, 30, true, true}},
			{"a HEOS that's muted", nil, map[string]any{"id": "bar", "kind": "heos", "kind_name": "HEOS", "host": "b", "reachable": true, "volume": 7, "can_level": true, "muted": true},
				[]any{"HEOS", true, true, 7, true, true}},
			{"a MusicCast that doesn't answer", nil, map[string]any{"id": "amp", "kind": "musiccast", "kind_name": "MusicCast", "host": "m", "reachable": false, "volume": nil, "can_level": true},
				[]any{"MusicCast", false, false, 0, false, true}},
			{"a receiver, which counts in dB", nil, map[string]any{"id": "hall", "kind": "denon-avr", "kind_name": "Denon/Marantz", "host": "h", "reachable": true, "volume": nil, "can_level": false},
				[]any{"Denon/Marantz", true, false, 0, false, false}},
		} {
			s.all["speaker"] = c.speaker
			for name, value := range c.tv {
				s.tv[name] = value
			}
			s.comes()
			if got := s.js("[service.hasSonos && service.speakerBrand, service.volumeReachable, service.muted, service.volume, service.volumeKnown, service.volumeLevel]"); got != s.json(c.shows) {
				t.Errorf("%s: %s, want %s", c.name, got, s.json(c.shows))
			}
		}
	})
}

// A command for the sound names what was controlled as it was pressed: the TV, which knows its
// speaker, or the speaker of a home without a TV. A TV that's set up by the time it runs gets none of it.
func TestTheSoundsCommandGoesWhereItWasPressed(t *testing.T) {
	inBoth(t, func(t *testing.T, s *aService) {
		s.js("service.setVolume(30)")
		s.waitFor("level", func() bool { return slices.Contains(s.lines("ran"), "-t =den vol 30") })

		if s.folder.name == "app" { // which stays on its TV until it's told to go to another
			s.js(`service.target = ""`)
		}
		tv, tvs := s.tv, s.all["tvs"]
		arc := map[string]any{"id": "arc", "kind": "sonos", "host": "h", "reachable": true, "volume": 20, "muted": false}
		s.tv = map[string]any{"id": "", "reachable": false}
		s.all["tvs"], s.all["speaker"], s.all["speakers"] = []any{}, arc, []any{arc}
		s.comes()
		s.is("service.standaloneSpeaker", "arc")
		s.holds("*mute")
		s.is("service.toggleMute(); service.muted", true)
		s.tv, s.all["tvs"], s.all["speaker"] = tv, tvs, map[string]any{}
		s.says()
		s.is("service.setVolume(40); service.applyStatus("+s.json(s.status())+"); service.standaloneSpeaker", "") // before the level is on its way
		s.until("waits().filter(ms => ms < 1000).length", 0)                                                      // and has waited for more of them
		s.letsGo()
		s.waitFor("level for the speaker it was set for", func() bool {
			ran := s.lines("ran")
			return slices.Contains(ran, "-s =arc mute") && slices.Contains(ran, "-s =arc vol 40")
		})
	})
}

// A mute that was refused is taken back, unless another came after it.
func TestAMuteThatWasRefusedIsTakenBack(t *testing.T) {
	inBoth(t, func(t *testing.T, s *aService) {
		const refused = "the TV is busy"
		s.answer("*mute", "stays; echo '"+refused+"' >&2; exit 1")
		s.is("service.toggleMute(); service.muted", true)
		s.letsGo()
		s.until("service.lastError", refused)
		s.is("service.muted", false)

		s.is("service.toggleMute(); service.toggleMute(); service.toggleMute(); service.muted", true)
		s.letsGo() // the first is refused, and the last is asked for
		s.waitFor("the last press", func() bool {
			ran := slices.DeleteFunc(s.ran(), func(line string) bool { return line != "mute" && line != "unmute" })
			return slices.Equal(ran, []string{"mute", "mute", "mute"})
		})
		s.is("service.muted", true)
		s.letsGo()
		s.until("service.muted", false)
	})
}
