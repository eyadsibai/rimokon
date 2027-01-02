//go:build linux || darwin

package plugin

import (
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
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

// A clip on YouTube may wait for the TV, and for somebody who chooses an account there. Once it plays that's over, and the
// panel doesn't say it any more.
func TestPanelSaysNothingOfAWaitThatsOver(t *testing.T) {
	waited := youtube.Waking + "\n" + youtube.Waiting + "\n"
	for prints, left := range map[string]string{waited: "family night", waited + "It plays from the start.\n": "It plays from the start."} {
		looks, _ := useDesk(t, map[string]string{"": home(denOn, denOnly, familyNight, noSpeaker), "-prints": prints},
			[]string{"open", "press show:family_night", "asked -t =den show family_night", "idle"}, left)
		for _, text := range looks[len(looks)-1].Texts {
			if strings.Contains(text, "waiting for") || strings.Contains(text, "turning it on") {
				t.Errorf("of %q it says %q", prints, text)
			}
		}
	}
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

// An app opens, but its startup volume couldn't be set (#789). The panel says so where it says why something failed, to
// the end and not in the colour of that, and it's no notification then.
func TestPanelSaysWhatAShowWarnsOf(t *testing.T) {
	const why = "opened Netflix, but couldn't set its startup volume (30): at zero the size of a volume step is unknown; set a level once by hand or remove the limit for this device"
	looks, calls := useDesk(t, map[string]string{"": home(denOn, denOnly, familyNight, noSpeaker), "-warns": "rimokon: warning: " + why, "-refused": "rimokon: den didn't answer"},
		[]string{"open", "press show:family_night", "see " + why, "key m"}, "den didn't answer")
	said, refused := looks[2], looks[len(looks)-1]
	if !said.has("Netflix opens. Choose family night there.") || slices.Contains(said.Alarming, why) || len(said.Cut) > 0 || len(said.Faint) > 0 {
		t.Errorf("with a warning: %+v", said)
	}
	if !slices.Contains(refused.Alarming, "den didn't answer") || refused.has(why) {
		t.Errorf("with a refusal after it: %+v", refused)
	}
	if got := told(calls); len(got) > 0 {
		t.Errorf("the desktop was given %q", got)
	}
}
