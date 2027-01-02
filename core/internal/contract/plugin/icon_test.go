//go:build linux || darwin

package plugin

import (
	"slices"
	"strings"
	"testing"
)

// The bar's icon (#189): the wheel over it is the volume and a middle click mutes, on the linked
// speaker or the TV, as the panel's own controls do.

// iconRuns is what rimokon was asked to do to the volume by these moves on the icon, once the panel
// shows last. "-after" is how the devices are once a command ended.
func iconRuns(t *testing.T, statuses map[string]string, moves []string, last string) []string {
	t.Helper()
	_, calls := useDesk(t, statuses, append([]string{"open", "see " + firstWord(statuses[""])}, moves...), last)
	return slices.DeleteFunc(asked(calls), func(call string) bool { return !strings.Contains(call, "vol") && !strings.Contains(call, "mute") })
}

// firstWord is what the panel of a home starts with: the name of what it controls.
func firstWord(status string) string {
	if strings.Contains(status, `"tvs":[]`) {
		_, name, _ := strings.Cut(status, `"speaker":{"id":"`)
		name, _, _ = strings.Cut(name, `"`)
		return name
	}
	return "den"
}

func wheel(delta string, times int) string { return "wheel" + strings.Repeat(" "+delta, times) }

func TestTheBarIconsWheelAndMiddleClick(t *testing.T) {
	lg := func(volume string) string {
		return with(home(denOn, denOnly, noSpeaker), `"volume":12`, `"volume": `+volume)
	}
	// No level: over HDMI-CEC without an audio system
	cable := func(volume string) string {
		return with(home(denOn, denOnly, noSpeaker), `"can_level":true`, `"can_level":false`, `"volume":12`, `"volume": `+volume)
	}
	linked := func(volume string) string {
		return with(home(denOn, denOnly, kitchen), `"volume":25`, `"volume": `+volume)
	}
	only := func(volume string) string {
		return with(home(noTV, kitchen, bothSpeakers), `"volume":25`, `"volume": `+volume)
	}
	for _, c := range []struct {
		name, status, after, moves string
		want                       string // rimokon's, with a comma between
	}{
		{"a notch up", lg("12"), lg("77"), wheel("120", 1), "-t =den vol 14"},
		{"a notch down", lg("12"), lg("77"), wheel("-120", 1), "-t =den vol 10"},
		{"ten notches at once are one command", lg("12"), lg("77"), wheel("120", 10), "-t =den vol 32"},
		{"a wheel that says more than a notch each time", lg("12"), lg("77"), wheel("360", 2), "-t =den vol 16"},
		{"a touchpad's many small steps add up", lg("12"), lg("77"), wheel("15", 24), "-t =den vol 18"},
		{"a touchpad that turns round", lg("12"), lg("77"), wheel("60", 1) + strings.TrimPrefix(wheel("-60", 2), "wheel"), "-t =den vol 10"},
		{"sideways is nothing", lg("12"), lg("77"), wheel("0", 5) + " 120", "-t =den vol 14"},
		{"the linked speaker", linked("25"), linked("77"), wheel("120", 1), "-t =den vol 27"},
		{"only a speaker", only("25"), only("77"), wheel("120", 1), "-s =kitchen vol 27"},
		{"a TV that doesn't say its level", lg("null"), lg("77"), wheel("120", 1), "-t =den vol up"},
		{"no level to set, and steps that don't pile up", cable("null"), cable("77"), wheel("-120", 20), "-t =den vol down"},
		{"mute", lg("12"), lg("77"), "middle", "-t =den mute"},
		{"mute the linked speaker", linked("25"), linked("77"), "middle", "-t =den mute"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := iconRuns(t, map[string]string{"": c.status, "-kitchen": c.status, "-after": c.after}, []string{c.moves}, "77"); strings.Join(got, ",") != c.want {
				t.Errorf("rimokon was asked %q, want %q", got, c.want)
			}
		})
	}
}

// A TV that's off or a speaker that doesn't answer has no level to start from: its first notch would
// be a volume of 2. The panel's own controls are off then too.
func TestTheBarIconLeavesADeviceThatIsntThere(t *testing.T) {
	away := home(noTV, office, bothSpeakers)
	here := func(volume string) string {
		return with(home(noTV, kitchen, bothSpeakers), `"volume":25`, `"volume": `+volume)
	}
	got := iconRuns(t, map[string]string{"": away, "-office": away, "-kitchen": here("25"), "-after": here("77")},
		[]string{"wheel 120 120", "middle", "press device", "press device:speaker:kitchen", "see 25", "wheel 120"}, "77")
	if want := []string{"-s =kitchen vol 27"}; !slices.Equal(got, want) {
		t.Errorf("rimokon was asked %q, want %q", got, want)
	}
}

// A volume limit's refusal is said in the panel, once, and the level shown is the TV's again.
func TestTheBarIconAtAVolumeLimit(t *testing.T) {
	status := with(home(denOn, denOnly, noSpeaker), `"volume":12`, `"volume":24`)
	const refused = "volume may be at most 25 for den until 07:00"
	looks, calls := useDesk(t, map[string]string{"": status, "-refused": "rimokon: " + refused}, []string{"open", "see den", wheel("120", 5)}, refused)
	if got, want := asked(calls), []string{"-t =den vol 34"}; !slices.Equal(got, want) {
		t.Errorf("rimokon was asked %q, want %q", got, want)
	}
	if l := looks[len(looks)-1]; !l.has("24") {
		t.Errorf("after the refusal the panel shows %+v", l)
	}
}

// A step without a level is told when its key was pressed, so that rimokon lets it go when the TV takes too long: one
// that came late would be louder long after. A level is right whenever it comes, and waits as long as it takes.
func TestAVolumeStepSaysWhenItWasPressed(t *testing.T) {
	cable := with(home(denOn, denOnly, noSpeaker), `"can_level":true`, `"can_level":false`, `"volume":12`, `"volume":null`)
	_, calls := useDesk(t, map[string]string{"": cable, "-slow": "0.4"}, []string{"open", "see den", "key + -", "idle"}, "")
	_, steps, _ := strings.Cut(calls, "-t =den vol up\n")
	first, rest, _ := strings.Cut(steps, "\n")
	_, second, _ := strings.Cut(rest, "-t =den vol down\n")
	if first != "pressed 0 ms ago" || !strings.HasPrefix(second, "pressed ") || strings.HasPrefix(second, "pressed 0 ") {
		t.Errorf("the first step is %q and the one that waited for it %q; rimokon was asked\n%s", first, second, calls)
	}
	_, calls = useDesk(t, map[string]string{"": home(denOn, denOnly, noSpeaker)}, []string{"open", "see den", "key +", "idle", "key m", "idle"}, "")
	if strings.Contains(calls, "pressed") {
		t.Errorf("a level and mute are told of a press:\n%s", calls)
	}
}

// What's pressed while a level is on its way: only the last level follows it.
func TestOnlyTheLastOfSeveralLevelsGoes(t *testing.T) {
	_, calls := useDesk(t, map[string]string{"": home(denOn, denOnly, noSpeaker), "-held": ""},
		[]string{"open", "see den", "key +", "rest", "key +", "rest", "key +", "rest", "key +", "rest", "free", "idle"}, "")
	if got, want := asked(calls), []string{"-t =den vol 17", "-t =den vol 32"}; !slices.Equal(got, want) {
		t.Errorf("rimokon was asked %q, want %q", got, want)
	}
}
