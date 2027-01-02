//go:build linux || darwin

package plugin

import (
	"maps"
	"testing"
)

// A name can be longer than the panel is wide. It's cut short where its room ends, and never lies over what can be
// pressed: not in the lists that have it, and not once the power button has come beside it.
func TestALongNameKeepsToItsRoom(t *testing.T) {
	const (
		longTV      = "the_television_in_the_living_room_above_the_fireplace"
		longSpeaker = "the_soundbar_under_the_television_in_the_living_room"
		other       = "a_projector_for_the_films_that_we_watch_in_the_garden"
	)
	long := func(status string) string {
		return with(status, `"den"`, `"`+longTV+`"`, `"kitchen"`, `"`+longSpeaker+`"`, `"bedroom"`, `"`+other+`"`)
	}
	homes := map[string]string{
		"":       long(home(noTV, with(kitchen, `"can_level"`, `"can_group":true,"can_level"`), bothSpeakers)),
		"-on":    long(home(denOn, denBedroom, kitchen, bothSpeakers)),
		"-group": `{"speaker":"kitchen","kind":"sonos","speakers":[{"id":"` + other + `","with":true,"can_join":true}],"others":["` + longTV + `"]}`,
	}
	for _, language := range []string{"en", "ar"} {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			statuses := maps.Clone(homes)
			statuses["-language"] = language
			steps := []string{"open", "press group", "see a projector for the films that we watch in the garden", "home on", "press device", "rest", "press device", "press move", "rest"}
			looks, _ := useDesk(t, statuses, steps, "")
			for i, l := range looks[1:] {
				if len(l.Over) > 0 || len(l.Ragged) > 0 {
					t.Errorf("after %q: %q lie over something else, and %q aren't read from where reading begins", steps[i], l.Over, l.Ragged)
				}
			}
		})
	}
}
