//go:build linux || darwin

package plugin

import (
	"regexp"
	"slices"
	"strconv"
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

// What's pressed is told to its command, with how long ago, so that rimokon lets it go when the TV takes too long: a step
// that came late would be louder long after. A level is no press: it's right whenever it comes, and waits as long as it takes.
func TestAPressSaysWhenItWas(t *testing.T) {
	lg := with(home(denOn, denOnly, noSpeaker), `"volume":12`, `"volume":12,"playing":{"title":"Holiday","state":"playing"}`)
	cable := with(home(denOn, denOnly, noSpeaker), `"can_level":true`, `"can_level":false`, `"volume":12`, `"volume":null`)
	for name, c := range map[string]struct {
		statuses map[string]string
		keys     []string
		want     []string
	}{
		"steps, one after the other":    {map[string]string{"": cable, "-slow": "0.4"}, []string{"key + m"}, []string{"-t =den vol up", "-t =den tv key MUTE"}},
		"a level, mute and pause":       {map[string]string{"": lg}, []string{"key +", "idle", "key m", "idle", "key Space"}, []string{"-t =den mute", "-t =den pause"}},
		"a speaker's pause":             {map[string]string{"": home(noTV, kitchen, bothSpeakers)}, []string{"key Space"}, []string{"-s =kitchen sonos pause"}},
		"this computer's own, a cast's": {map[string]string{"": home(denOn, denOnly, cast("playing", 1, 1, 4), noSpeaker)}, []string{"key Space"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, calls := useDesk(t, c.statuses, append(append([]string{"open", "see " + firstWord(c.statuses[""])}, c.keys...), "idle"), "")
			var got []string
			for _, press := range regexp.MustCompile(`(?m)^(.+)\npressed (\d+)x1 ms ago$`).FindAllStringSubmatch(calls, -1) {
				ago, err := strconv.Atoi(press[2])
				if waited := len(got) > 0 && c.statuses["-slow"] != ""; err != nil || waited && ago < 400 || !waited && ago >= 400 {
					t.Errorf("%s is told to be from %s ms ago", press[1], press[2])
				}
				got = append(got, press[1])
			}
			if !slices.Equal(got, c.want) || strings.Count(calls, "pressed ") != len(got) {
				t.Errorf("told of a press: %q, want %q, in\n%s", got, c.want, calls)
			}
		})
	}
}

// One that came too late, and so did nothing, is said in the desktop's language. Of a speaker's, nothing is said about a
// TV: there may be none.
func TestAPressThatCameTooLate(t *testing.T) {
	lg := with(home(denOn, denOnly, noSpeaker), `"volume":12`, `"volume":12,"playing":{"title":"Holiday","state":"playing"}`)
	speaker := home(noTV, kitchen, bothSpeakers)
	for _, c := range []struct{ status, picked, key, late, language, says string }{
		{lg, "den", "m", "-t =den mute", "ar", "لم يُرسَل، التلفاز يتأخر في الاستجابة"},
		{lg, "den", "Space", "-t =den pause", "ar", "لم يُرسَل، التلفاز يتأخر في الاستجابة"},
		{speaker, "kitchen", "m", "-s =kitchen mute", "en", "kitchen didn't answer"},
		{speaker, "kitchen", "Space", "-s =kitchen sonos pause", "en", "kitchen didn't answer"},
	} {
		t.Run(c.late, func(t *testing.T) {
			t.Parallel()
			useDesk(t, map[string]string{"": c.status, "-late": c.late, "-language": c.language}, []string{"open", "see " + c.picked, "key " + c.key}, c.says)
		})
	}
}

// What's asked for while a volume command is on its way goes after it, in the order it was asked for: a level and a mute
// that wait don't take each other's place, and a mute doesn't pass a step, which would turn the sound on again.
func TestTheVolumeKeepsItsOrder(t *testing.T) {
	lg := home(denOn, denBedroom, noSpeaker)
	bedroom := with(lg, `"id":"den","backend"`, `"id":"bedroom","backend"`, `"volume":12`, `"volume":30`)
	cable := with(home(denOn, denOnly, noSpeaker), `"can_level":true`, `"can_level":false`, `"volume":12`, `"volume":null`)
	for name, c := range map[string]struct {
		status string
		steps  []string
		want   []string
	}{
		"a level, then a mute":                     {lg, []string{"key +", "rest", "key +", "rest", "key m"}, []string{"-t =den vol 17", "-t =den vol 22", "-t =den mute"}},
		"the last level, asked for after the mute": {lg, []string{"key +", "rest", "key +", "rest", "key m +", "rest"}, []string{"-t =den vol 17", "-t =den mute", "-t =den vol 27"}},
		"another TV's level": {lg, []string{"key +", "rest", "key +", "rest", "press device", "press device:tv:bedroom", "see 30", "key +", "rest"},
			[]string{"-t =den vol 17", "-t =den vol 22", "-t =bedroom vol 35"}},
		"steps, then a mute":       {cable, []string{"key + + m"}, []string{"-t =den vol up", "-t =den vol up", "-t =den tv key MUTE"}},
		"a mute between two steps": {cable, []string{"key + m -"}, []string{"-t =den vol up", "-t =den tv key MUTE", "-t =den vol down"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			statuses := map[string]string{"": c.status, "-tv-bedroom": bedroom}
			if c.status != cable { // a step that waits for long is dropped
				statuses["-held"], c.steps = "", append(c.steps, "free")
			}
			_, calls := useDesk(t, statuses, append(append([]string{"open", "see den"}, c.steps...), "idle"), "")
			if got := asked(calls); !slices.Equal(got, c.want) {
				t.Errorf("rimokon was asked %q, want %q", got, c.want)
			}
		})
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
