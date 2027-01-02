//go:build linux || darwin

package plugin

import (
	"slices"
	"strings"
	"testing"
)

// A key that's bound to the widget (omarchy-shell eyad.rimokon volumeUp) is pressed by somebody who looks at the TV, or at
// another window: what it did shows on Omarchy's on-screen display, as for the computer's own keys, and why it couldn't in
// a notification. While the panel is open that says it.

func TestKeysSayWhatTheyDid(t *testing.T) {
	playing := home(denOn, denOnly, cast("playing", 2, 3, 4), noSpeaker)
	cable := with(home(denOn, denOnly, noSpeaker), `"can_level":true`, `"can_level":false`, `"volume":12`, `"volume":null`)
	onlyKitchen := home(noTV, kitchen, bothSpeakers)
	nothingSetUp := `{` + noTV + noSpeaker + `"setup":{"configured":false}}`
	for _, c := range []struct {
		name   string
		more   map[string]string
		status string
		calls  string // what's asked, one after the other
		want   []string
	}{
		{"the volume", nil, playing, "volumeUp volumeDown", []string{"shown: -i 󰔂 -m 17 · den", "shown: -i 󰔂 -m 12 · den"}},
		{"mute", nil, playing, "toggleMute", []string{"shown: -i volume-muted -m Muted · den"}},
		{"the sound again", nil, with(playing, `"volume":12`, `"volume":12,"muted":true`), "toggleMute", []string{"shown: -i 󰔂 -m 12 · den"}},
		{"the sound again, of one that says no level", nil, with(cable, `"volume":null`, `"volume":null,"muted":true`), "toggleMute", []string{"shown: -i 󰔂 -m Sound on · den"}},
		{"what plays", nil, playing, "playPause next previous", []string{"shown: -i media-pause -m Holiday", "shown: -i media-next -m den", "shown: -i media-previous -m den"}},
		{"what takes a while", nil, playing, "togglePower", []string{"shown: -i 󰔂 -m Turning the TV off… · den"}},
		{"a scene", nil, playing, "scene:movie", []string{"shown: -i 󰔂 -m Scene: movie… · den"}},
		{"the display", nil, playing, "mirrorScreen", []string{"shown: -i 󰔂 -m Mirroring to the TV… · den"}},
		{"one that says no level", nil, cable, "volumeUp volumeDown toggleMute", []string{"shown: -i 󰝝 -m den", "shown: -i 󰝞 -m den", "shown: -i volume-muted -m den"}},
		{"a speaker", map[string]string{"-kitchen": onlyKitchen}, onlyKitchen, "volumeUp", []string{"shown: -i 󰓃 -m 30 · kitchen"}},
		{"nothing plays", nil, home(denOn, denOnly, noSpeaker), "playPause", []string{"shown: -i 󰝛 -m Nothing is playing · den"}},
		{"what can't be paused", nil, overBluetooth("playing"), "playPause", []string{"notified: -g 󰔂 Rimokon To pause this computer's sound, pause it in the app that plays it"}},
		{"in Arabic", map[string]string{"-language": "ar"}, playing, "volumeUp toggleMute", []string{"shown: -i 󰔂 -m \u200f\u206817\u2069 · \u2068den\u2069", "shown: -i volume-muted -m \u200f\u2068مكتوم\u2069 · \u2068den\u2069"}},
		{"it can't", map[string]string{"-refused": "rimokon: den didn't answer"}, playing, "volumeUp", []string{"shown: -i 󰔂 -m 17 · den", "notified: -g 󰔂 Rimokon den didn't answer"}},
		{"it did, but not all of it", map[string]string{"-warns": "rimokon: warning: opened Netflix, but couldn't set its startup volume (20): the TV doesn't say its volume"}, playing, "scene:movie",
			[]string{"shown: -i 󰔂 -m Scene: movie… · den", "notified: -g 󰔂 Rimokon opened Netflix, but couldn't set its startup volume (20): the TV doesn't say its volume"}},
		{"markup in what it says", map[string]string{"-refused": "rimokon: no <b>den</b>"}, playing, "toggleMute", []string{"shown: -i volume-muted -m Muted · den", "notified: -g 󰔂 Rimokon no ‹b›den‹/b›"}},
		{"nothing is set up", nil, nothingSetUp, "volumeUp togglePower", []string{"notified: -g 󰔂 Rimokon No TV or speaker set up yet · open the panel to set one up"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			statuses := map[string]string{"": c.status}
			for name, status := range c.more {
				statuses[name] = status
			}
			steps := []string{"rest"}
			for _, call := range strings.Fields(c.calls) {
				steps = append(steps, "call "+strings.ReplaceAll(call, ":", " "), "idle", "rest")
			}
			if _, calls := useDesk(t, statuses, steps, ""); !slices.Equal(told(calls), c.want) {
				t.Errorf("the desktop was given %q, want %q", told(calls), c.want)
			}
		})
	}
}

// One key after the other while the first still runs: said, and not done.
func TestAKeyWhileAnotherStillRuns(t *testing.T) {
	_, calls := useDesk(t, map[string]string{"": home(denOn, denOnly, noSpeaker), "-long": "tv off"}, []string{"rest", "call togglePower", "rest", "call scene movie", "rest"}, "")
	if got, want := told(calls), []string{"shown: -i 󰔂 -m Turning the TV off… · den", "shown: -i 󰔟 -m Turning the TV off still running…"}; !slices.Equal(got, want) {
		t.Errorf("the desktop was given %q, want %q", got, want)
	}
	if got := asked(calls); !slices.Equal(got, []string{"-t =den tv off"}) {
		t.Errorf("rimokon was asked %q", got)
	}
}

// The panel shows it itself, and a key that's held down does more than can be shown: the last of it is.
func TestKeysAreShownOnce(t *testing.T) {
	status := home(denOn, denOnly, noSpeaker)
	_, calls := useDesk(t, map[string]string{"": status, "-refused": "rimokon: den didn't answer"}, []string{"open", "see den", "call volumeUp", "idle", "see den didn't answer", "call toggleMute", "idle"}, "")
	if got := told(calls); len(got) > 0 {
		t.Errorf("with the panel open the desktop was given %q", got)
	}
	_, calls = useDesk(t, map[string]string{"": status}, []string{"rest", wheel("120", 12), "idle", "rest"}, "")
	if got := told(calls); len(got) > 4 || len(got) == 0 || got[len(got)-1] != "shown: -i 󰔂 -m 36 · den" {
		t.Errorf("for a wheel that turns a lot the desktop was given %q", got)
	}
}

// Whoever watches this computer on the TV touches nothing here: no screensaver and no lock meanwhile. A cast goes on
// behind a lock screen, so that keeps it awake only for who wants it.
func TestTheComputerStaysAwakeForTheTV(t *testing.T) {
	den := home(denOn, denOnly, noSpeaker)
	display := home(denOn, denOnly, noSpeaker, `"screen":{"active":true,"mode":"stream","layout":"extend","output":"DP-1","streaming":true},`)
	for _, c := range []struct {
		name, status, settings string
		want                   bool
	}{
		{"nothing of it", den, "{}", false},
		{"a display", display, "{}", true},
		{"a display, for who doesn't want it", display, `{"stayAwake":false}`, false},
		{"a cast", home(denOn, denOnly, cast("playing", 1, 1, 4), noSpeaker), "{}", false},
		{"a cast, for who wants it", home(denOn, denOnly, cast("playing", 1, 1, 4), noSpeaker), `{"stayAwakeCasting":true}`, true},
		{"a cast that's paused", home(denOn, denOnly, cast("paused", 1, 1, 4), noSpeaker), `{"stayAwakeCasting":true}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			looks, _ := useDesk(t, map[string]string{"": c.status, "-settings": c.settings}, []string{"rest", "idle", "rest"}, "")
			if got := looks[len(looks)-1].Awake; got != c.want {
				t.Errorf("awake: %t, want %t", got, c.want)
			}
		})
	}
}
