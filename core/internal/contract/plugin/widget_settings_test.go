//go:build linux || darwin

package plugin

import "testing"

// What can be set for the widget in Omarchy's settings. A note stands under the name of what the panel controls, and only
// there. And the icon may hide while nothing answers, as away from home: it's back as soon as something does.
func TestANoteAndAnIconThatHides(t *testing.T) {
	const tip = "den · On · YouTube · TV speakers 12"
	here := home(denOn, denOnly, noSpeaker)
	looks, _ := useDesk(t, map[string]string{"": here, "-here": here, "-away": home(denOff, denOnly, noSpeaker)}, []string{
		`set {"title":"upstairs"}`, "open", "see upstairs · LG webOS · On · YouTube", "key Escape", "home away", `set {"hideWhenUnreachable":true}`, "home here"}, tip)
	if l := looks[2]; !l.has("den") {
		t.Errorf("the note took the name's place: %+v", l)
	}
	if l := looks[4]; l.Open || l.Tip != tip {
		t.Errorf("the icon with a note: %+v, want it to say %q", l, tip)
	}
	if l := looks[5]; l.Icon != "󰠺" || l.Lit {
		t.Errorf("nothing answers, and nothing is set to hide: %+v", l)
	}
	if l := looks[6]; l.Icon != "" {
		t.Errorf("nothing answers, and the icon is still there: %+v", l)
	}
	if l := looks[7]; l.Icon != "󰔂" || !l.Lit {
		t.Errorf("the TV answers again: %+v", l)
	}
}

// How often the widget asks how things are: as it's set to, from 10 s to 10 minutes, and every 5 s while a panel is open.
// While nothing answers it asks less and less often, and while nobody can see the bar not at all.
func TestHowOftenTheWidgetAsks(t *testing.T) {
	t.Parallel()
	s := startService(t, folders()[0])
	const seconds = "timers().filter(it => it.repeat).map(it => it.interval / 1000)"
	every := func(when string, want ...int) {
		t.Helper()
		s.is(when+"; "+seconds, append([]int{}, want...))
	}
	every("0", 30)
	for set, want := range map[string]int{"60": 60, "1": 10, "9999": 600, `"45"`: 45, `"often"`: 30} {
		every("service.settings = ({refreshIntervalSec: "+set+"})", want)
	}
	every("service.settings = ({})", 30)
	every("service.panelOpened(true)", 5)
	every("service.panelOpened(true); service.panelOpened(false)", 5) // one on another monitor is still open
	every("service.panelOpened(false)", 30)
	every("service.unseen = true")
	every("service.unseen = false", 30)

	s.statusComes(map[string]any{"reachable": false, "on": false})
	s.is(seconds+".every(it => it > 30)", true)
	for range 6 {
		s.comes()
	}
	every("0", 300)
	every("service.settings = ({refreshIntervalSec: 600})", 600)
	every("service.panelOpened(true)", 5)
	every("service.panelOpened(false); service.settings = ({})", 300)
	s.statusComes(map[string]any{"reachable": true, "on": true})
	every("0", 30)
}
