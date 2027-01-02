//go:build linux || darwin

package plugin

import (
	"slices"
	"testing"
)

const familyNight = `"shows":[{"name":"family_night","service":"Netflix","app_only":false}],`

func TestPanelStartsAShowOnceForTwoQuickTaps(t *testing.T) {
	_, calls := useDesk(t, map[string]string{"": home(denOn, denOnly, familyNight, noSpeaker)}, []string{"open", "twice show:family_night"}, "Netflix opens. Choose family night there.")
	if got, want := asked(calls), []string{"-t =den show family_night"}; !slices.Equal(got, want) {
		t.Errorf("rimokon was asked %q, want %q", got, want)
	}
}

// Some services open only their app, where the show is to be chosen. That's said once it opens: the button has no mark
// for it.
func TestPanelsShowHasNoMarkWhenOnlyItsAppOpens(t *testing.T) {
	plain := home(denOn, denOnly, familyNight, noSpeaker)
	looks, _ := useDesk(t, map[string]string{"": plain, "-marked": with(plain, `"app_only":false`, `"app_only":true`)}, []string{"open", "see family night", "home marked"}, "family night")
	equal(t, "the panel's words", looks[3].Texts, looks[2].Texts)
}

// Another TV may not have the app. Until its status comes, the buttons of the TV before are gone, as
// the rest of what was known of it.
func TestPanelHasNoShowsOfTheTVBefore(t *testing.T) {
	looks, _ := useDesk(t, map[string]string{"": home(denOn, denBedroom, familyNight, noSpeaker), "-tv-bedroom": with(home(denOn, denBedroom, noSpeaker), `"id":"den","backend"`, `"id":"bedroom","backend"`)},
		[]string{"open", "see family night", "press device", "press device:tv:bedroom"}, "bedroom")
	if l := looks[len(looks)-1]; l.has("family night") || l.has("YouTube") {
		t.Errorf("den's show is offered for bedroom, before its status: %+v", l)
	}
}
