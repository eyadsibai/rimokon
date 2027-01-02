//go:build linux || darwin

package plugin

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The homes these tests are in, as `rimokon status --json` tells of them.
const (
	can          = `"kind_name":"LG webOS","can_cast":true,"can_keys":true,"can_level":true,`
	noTV         = `"tv":{"id":"","reachable":false,` + can + `"on":false},"tvs":[],`
	denOn        = `"tv":{"id":"den","backend":"lg","reachable":true,"on":true,` + can + `"volume":12,"app":"youtube","app_name":"YouTube","app_builtin":""},`
	denOff       = `"tv":{"id":"den","backend":"lg","reachable":false,"reason":"unreachable","on":false,` + can + `"volume":null},`
	denOnly      = `"tvs":[{"id":"den","kind":"lg","host":"d","default":true}],`
	denBedroom   = `"tvs":[{"id":"den","kind":"lg","host":"d","default":true},{"id":"bedroom","kind":"lg","host":"b"}],`
	kitchen      = `"speaker":{"id":"kitchen","kind":"sonos","kind_name":"Sonos","host":"k","reachable":true,"volume":25,"can_level":true,"playback":"PLAYING","can_play_pause":true},`
	office       = `"speaker":{"id":"office","kind":"heos","kind_name":"HEOS","host":"o","reachable":false,"volume":null,"can_level":true,"playback":"","can_play_pause":false},`
	receiver     = `"speaker":{"id":"hall","kind":"denon-avr","kind_name":"Denon/Marantz","host":"h","reachable":true,"volume":null,"can_level":false,"playback":"","can_play_pause":false,"volume_db":-34.5,"volume_minimum":false,"power":"on","input":"CD"},`
	noSpeaker    = `"speaker":{},`
	bothSpeakers = `"speakers":[{"id":"kitchen","kind":"sonos","kind_name":"Sonos","host":"k"},{"id":"office","kind":"heos","kind_name":"HEOS","host":"o"}],`
	configured   = `"setup":{"configured":true}`
)

func home(parts ...string) string { return "{" + strings.Join(parts, "") + configured + "}" }

// with is a home with something else said in it.
func with(status string, pairs ...string) string {
	changed := strings.NewReplacer(pairs...).Replace(status)
	if changed == status {
		panic("nothing to change in " + status)
	}
	return changed
}

// a cast of this computer's to den: the nth of so many videos, this far into it
func cast(state string, nth, of, at int) string {
	return fmt.Sprintf(`"cast":{"state":%q,"title":"Holiday.mp4","tv":"den","position":%d,"duration":1800,"index":%d,"count":%d,"live":false},`, state, at, nth-1, of)
}

// this computer's sound over Bluetooth, on den's own screen for it. The caster only lets it be stopped
func overBluetooth(state string) string {
	sound := with(cast(state, 1, 1, 0), "Holiday.mp4", "This computer's sound", `"live":false`, `"live":true,"kind":"desktop","stop_only":true`)
	return with(home(denOn, denBedroom, sound, noSpeaker), `"app":"youtube","app_name":"YouTube","app_builtin":""`, `"app":"com.webos.app.btspeakerapp","app_builtin":"soundShare"`)
}

// What the bar and its panel show in each of these homes, one after the other in the same widget, so that nothing of
// the one before stays. Every word fits its place, in English and in Arabic.
func TestPanelSaysHowThingsAre(t *testing.T) {
	const tv, off, play, shown, speaker = "󰔂", "󰠺", "󰻏", "󰍺", "󰓃"
	den := home(denOn, denOnly, noSpeaker)
	homes := []struct {
		name, status string
		says         []string // in the panel
		stops, not   string   // what can be pressed, and what shows but can't be
		icon         string   // and whether it's lit
		lit          bool
		tip          string
	}{
		{"on", den, []string{"den", "LG webOS · On · YouTube", "TV speakers", "12"},
			"power volume display remote cast setup refresh", "", tv, true, "den · On · YouTube · TV speakers 12"},
		{"home-screen", with(den, `"app":"youtube","app_name":"YouTube","app_builtin":""`, `"app":"tv","app_name":"Live TV","app_builtin":"liveTv"`),
			[]string{"LG webOS · On · Live TV"}, "power volume display remote cast setup refresh", "", tv, true, "den · On · Live TV · TV speakers 12"},
		{"sound-share", with(den, `"app":"youtube","app_name":"YouTube","app_builtin":""`, `"app":"com.webos.app.btspeakerapp","app_builtin":"soundShare"`),
			[]string{"LG webOS · On · Sound Share (Bluetooth speaker)"}, "power volume display remote cast setup refresh", "", tv, true,
			"den · On · Sound Share (Bluetooth speaker) · TV speakers 12"},
		{"level-unsaid", with(den, `"volume":12`, `"volume":null`), []string{"TV speakers", "—"}, "power volume display remote cast setup refresh", "", tv, true, "den · On · YouTube"},
		{"casting", home(denOn, denBedroom, cast("paused", 1, 3, 4), noSpeaker), []string{"LG webOS · On · casting", "Holiday", "Paused · 0:04 / 30:00"},
			"device power title play next volume display move remote cast setup refresh", "previous", tv, true, "den · On · casting · Holiday · TV speakers 12"},
		{"casting-on", home(denOn, denOnly, cast("paused", 1, 3, 3725), noSpeaker), []string{"Paused · 30:00 / 30:00"},
			"power title previous play next volume display remote cast setup refresh", "", tv, true, "den · On · casting · Holiday · TV speakers 12"},
		{"casting-last", home(denOn, denOnly, cast("paused", 3, 3, 4), noSpeaker), nil,
			"power title previous play volume display remote cast setup refresh", "next", tv, true, "den · On · casting · Holiday · TV speakers 12"},
		{"casting-one", home(denOn, denOnly, cast("playing", 1, 1, 4), noSpeaker), []string{"Holiday"},
			"power title play volume display remote cast setup refresh", "", play, true, "den · On · casting · Holiday · TV speakers 12"},
		{"casting-waits-to-jump", home(denOn, denOnly, with(cast("paused", 1, 1, 3725), `1800`, `7200,"jump_waits":true`), noSpeaker), []string{"Paused · goes on from 1:02:05"},
			"power title play volume display remote cast setup refresh", "", tv, true, "den · On · casting · Holiday · TV speakers 12"},
		{"casting-starts", home(denOn, denOnly, cast("preparing", 1, 1, 0), noSpeaker), []string{"Holiday"},
			"power title volume display remote cast setup refresh", "play", play, true, "den · On · casting · Holiday · TV speakers 12"},
		{"casting-a-song", home(denOn, denOnly, with(cast("paused", 1, 1, 4), "Holiday.mp4", `A <b>song</b>","artist":"Some <i>people</i>`), noSpeaker), []string{"󰝚", "A <b>song</b> · Some <i>people</i>"},
			"power title play volume display remote cast setup refresh", "", tv, true, "den · On · casting · A ‹b›song‹/b› · Some ‹i›people‹/i› · TV speakers 12"},
		{"casting-live", home(denOn, denBedroom, with(cast("playing", 1, 1, 61), "Holiday.mp4", "The harbour's radio", `"live":false`, `"live":true`), noSpeaker), []string{"The harbour's radio", "Playing"},
			"device power title play volume display remote cast setup refresh", "", play, true, "den · On · casting · The harbour's radio · TV speakers 12"},
		{"only-stops", overBluetooth("playing"), []string{"This computer's sound", "Playing", "󰓛"},
			"device power title stop volume display remote cast setup refresh", "", play, true, "den · On · casting · This computer's sound · TV speakers 12"},
		{"only-stops-yet", overBluetooth("preparing"), []string{"This computer's sound", "Starting…", "󰓛"},
			"device power title stop volume display remote cast setup refresh", "", play, true, "den · On · casting · This computer's sound · TV speakers 12"},
		{"casting-elsewhere", home(denOn, denOnly, with(cast("playing", 1, 3, 4), `"den"`, `"bedroom"`), noSpeaker), []string{"LG webOS · On · YouTube"},
			"power volume display remote cast setup refresh", "", tv, true, "den · On · YouTube · TV speakers 12"},
		{"its-app-plays", with(den, `"volume":12`, `"volume":12,"playing":{"app":"YouTube","title":"Sea <b>shells</b>","state":"paused","position":65}`),
			[]string{"Sea <b>shells</b>", "Paused · 1:05"}, "power title play volume display remote cast setup refresh", "", tv, true,
			"den · On · YouTube · Sea ‹b›shells‹/b› · TV speakers 12"},
		{"plex-plays", with(den, `"app_name":"YouTube"`, `"app_name":"Plex"`, `"volume":12`, `"volume":12,"playing":{"app":"cdp-30","title":"Dune (2021)","state":"paused","position":3723,"duration":9300}`),
			[]string{"Dune (2021)", "Paused · 1:02:03 / 2:35:00"}, "power title play volume display remote cast setup refresh", "", tv, true,
			"den · On · Plex · Dune (2021) · TV speakers 12"},
		{"it-loads", with(den, `"app_name":"YouTube"`, `"app_name":"Plex"`, `"volume":12`, `"volume":12,"playing":{"app":"cdp-30","title":"Dune (2021)","state":"buffering","position":3723,"duration":9300}`),
			[]string{"Dune (2021)", "Loading… · 1:02:03 / 2:35:00"}, "power title play volume display remote cast setup refresh", "", play, true,
			"den · On · Plex · Dune (2021) · TV speakers 12"},
		{"an-ad", with(den, `"volume":12`, `"volume":12,"playing":{"app":"YouTube","title":"Sea shells","state":"ad","position":7,"duration":15}`),
			[]string{"Sea shells", "An ad is playing"}, "power title play volume display remote cast setup refresh", "", play, true,
			"den · On · YouTube · Sea shells · TV speakers 12"},
		{"its-speaker", home(denOn, denOnly, kitchen), []string{"kitchen", "25"}, "power volume display remote cast setup refresh", "", tv, true, "den · On · YouTube · kitchen 25"},
		{"muted", home(denOn, denOnly, with(kitchen, `"volume":25`, `"volume":25,"muted":true`)), []string{"kitchen", "Muted"},
			"power volume display remote cast setup refresh", "", tv, true, "den · On · YouTube · kitchen Muted"},
		{"its-speaker-lost", home(denOn, denOnly, office), []string{"office", "Not answering"}, "power display remote cast setup refresh", "volume", tv, true,
			"den · On · YouTube · office not found"},
		{"off", home(denOff, denOnly, noSpeaker), []string{"LG webOS · Off or away"}, "power display remote cast setup refresh", "", off, false, "den · Off or away"},
		{"off-at-home", home(denOff, denOnly, kitchen), []string{"LG webOS · Off", "kitchen", "25"}, "power volume display remote cast setup refresh", "", off, false, "den · Off · kitchen 25"},
		{"standby", home(with(denOff, `"reachable":false,"reason":"unreachable"`, `"reachable":true`), denOnly, noSpeaker), []string{"LG webOS · In standby"},
			"power display remote cast setup refresh", "", off, false, "den · In standby"},
		{"screen-off", with(den, `"volume":12`, `"volume":12,"screen_off":true`), []string{"LG webOS · On · screen off", "Screen off, sound on"},
			"power volume screen display remote cast setup refresh", "", tv, true, "den · On · screen off · TV speakers 12"},
		{"to-sleep", with(den, `"volume":12`, `"volume":12,"sleep_in":1900`), []string{"Cancel"},
			"power volume sleep display remote cast setup refresh", "", tv, true, "den · On · YouTube · TV speakers 12 · Off in 32 min"},
		{"extended", home(denOn, denOnly, noSpeaker, `"screen":{"active":true,"mode":"stream","layout":"extend","streaming":true},`), []string{"An extra display"},
			"power volume display remote cast setup refresh", "", shown, true, "den · On · YouTube · TV speakers 12 · TV screen extended"},
		{"mirrors", home(denOn, denOnly, noSpeaker, `"screen":{"active":true,"mode":"stream","layout":"mirror","output":"DP-1","streaming":false},`),
			[]string{"Mirrors DP-1", "Waiting for Moonlight on the TV"}, "power volume display remote cast setup refresh", "", shown, true,
			"den · On · YouTube · TV speakers 12 · TV screen mirroring · connecting"},
		{"on-the-cable", with(den, `"can_cast":true`, `"can_cast":false`, `"can_level":true`, `"can_level":false`, `"volume":12`, `"volume":null`, "LG webOS", "HDMI-CEC"),
			[]string{"HDMI-CEC · On · YouTube", "TV speakers"}, "power volume remote setup refresh", "", tv, true, "den · On · YouTube"},
		{"not-paired", with(den, `"can_level"`, `"paired":false,"reason":"not_paired","can_level"`), []string{"LG webOS · Not paired", "The TV asks whether Rimokon may control it. Accept that on the TV.", "Pair the TV"},
			"power needs volume display remote cast setup refresh", "", tv, false, "den · Not paired · TV speakers 12"},
		{"not-paired-and-off", home(with(denOff, `"reason":"unreachable"`, `"paired":false,"reason":"not_paired"`), denOnly, noSpeaker), []string{"LG webOS · Not paired", "Pair the TV"},
			"power needs display remote cast setup refresh", "", off, false, "den · Not paired"},
		{"speaker", home(noTV, kitchen), []string{"kitchen", "Sonos · Playing", "Volume", "25"}, "play volume remote setup refresh", "", speaker, true, "kitchen · 25"},
		{"speaker-unsure", home(noTV, with(kitchen, "PLAYING", "")), []string{"kitchen", "Sonos"}, "play pause volume remote setup refresh", "", speaker, true, "kitchen · 25"},
		{"speaker-lost", home(noTV, office), []string{"office", "HEOS · Not answering"}, "remote setup refresh", "volume", speaker, false, "office · Not answering"},
		{"receiver", home(noTV, receiver), []string{"hall", "Denon/Marantz · On · CD", "Volume", "-34.5 dB"}, "power volume remote setup refresh", "", speaker, true, "hall · -34.5 dB"},
		{"receiver-low", home(noTV, with(receiver, `-34.5,"volume_minimum":false`, `null,"volume_minimum":true`)), []string{"Min"}, "power volume remote setup refresh", "", speaker, true, "hall · Min"},
		{"receiver-silent", home(noTV, with(receiver, `"volume_db":-34.5`, `"volume_db":null`)), []string{"—"}, "power volume remote setup refresh", "", speaker, true, "hall"},
		{"receiver-standby", home(noTV, with(receiver, `"power":"on"`, `"power":"standby"`)), []string{"Denon/Marantz · In standby"}, "power volume remote setup refresh", "", speaker, true, "hall · -34.5 dB"},
		{"grouping", home(noTV, with(kitchen, `"can_level"`, `"can_group":true,"can_level"`)), []string{"Group"}, "play volume group remote setup refresh", "", speaker, true, "kitchen · 25"},
		{"many", home(denOn, denBedroom, kitchen, bothSpeakers), []string{"den"}, "device power volume display move remote cast setup refresh", "", tv, true, "den · On · YouTube · kitchen 25"},
		{"nothing", `{` + noTV + noSpeaker + `"setup":{"configured":false}}`, []string{"Rimokon", "No TV or speaker set up yet", "Set up",
			"Looks for compatible TVs and speakers on your network and pairs the ones you pick."}, "needs refresh", "", off, false, "No TV or speaker set up yet · open the panel to set one up"},
		{"old", with(den, can, ""), []string{"Rimokon", "Older than this widget", "Update Rimokon"}, "needs refresh", "", off, false, "Rimokon is older than this widget · open the panel to update it"},
	}
	for _, language := range []string{"en", "ar"} {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			// Twice: what the bar alone says, and then the panel. The widget stays with a speaker for as long as there's no
			// TV, so one comes in between
			statuses, steps, at := map[string]string{"": den, "-language": language}, []string{}, map[string][]int{}
			for _, first := range []string{"rest", "open"} {
				steps = append(steps, first)
				for _, h := range homes {
					statuses["-"+h.name] = h.status
					if strings.Contains(h.status, noTV) {
						steps = append(steps, "home on")
					}
					steps = append(steps, "home "+h.name)
					at[h.name] = append(at[h.name], len(steps))
				}
			}
			looks, _ := useDesk(t, statuses, steps, "")
			for _, h := range homes {
				bar, l := looks[at[h.name][0]], looks[at[h.name][1]]
				if got := strings.Join(l.Stops, " "); got != h.stops {
					t.Errorf("%s: can press %q, want %q", h.name, got, h.stops)
				}
				if got := strings.Join(l.Off, " "); got != h.not {
					t.Errorf("%s: shows %q that can't be pressed, want %q", h.name, got, h.not)
				}
				if len(l.Over) > 0 {
					t.Errorf("%s: %q lie over something else", h.name, l.Over)
				}
				if len(l.Cut) > 0 {
					t.Errorf("%s: no room for %q", h.name, l.Cut)
				}
				if ragged := append(bar.Ragged, l.Ragged...); len(ragged) > 0 {
					t.Errorf("%s: %q aren't read from where reading begins", h.name, ragged)
				}
				if l.Icon != h.icon || l.Lit != h.lit {
					t.Errorf("%s: the icon is %q, lit %t; want %q, %t", h.name, l.Icon, l.Lit, h.icon, h.lit)
				}
				if l.Tip != "" {
					t.Errorf("%s: the icon says %q over the open panel", h.name, l.Tip)
				}
				if language == "en" && (!l.has(h.says...) || bar.Tip != h.tip) {
					t.Errorf("%s: says %q and %q; want %q and %q", h.name, l.Texts, bar.Tip, h.says, h.tip)
				}
				if slices.ContainsFunc(l.Texts, func(w string) bool { return strings.HasPrefix(w, "panel.") || strings.HasPrefix(w, "service.") }) {
					t.Errorf("%s: a word without its %s: %q", h.name, language, l.Texts)
				}
			}
		})
	}
}

// Without a program there's one thing to do: install it. What's known of a TV from before doesn't show.
func TestPanelWithoutRimokon(t *testing.T) {
	looks, _ := useDesk(t, map[string]string{"": home(denOn, denOnly, noSpeaker), "-not-yet": ""}, []string{"open", "see Install Rimokon", "key Escape"},
		"Rimokon isn't installed yet · open the panel to install it")
	if l := looks[2]; !l.has("Rimokon", "Not installed yet", "This widget needs the rimokon program. A terminal opens and installs it.") || !slices.Equal(l.Stops, []string{"needs", "refresh"}) || l.Lit {
		t.Errorf("without the program: %+v", l)
	}
}

// Rimokon uninstalled while the widget runs: it says so, whatever was being asked for.
func TestPanelNoticesThatRimokonIsGone(t *testing.T) {
	for name, steps := range map[string][]string{"by itself": {"key r"}, "on a press": {"press power"}, "on the volume": {"key +"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			looks, _ := useDesk(t, map[string]string{"": home(denOn, denOnly, noSpeaker)}, append(append([]string{"open", "see den", "idle", "away"}, steps...), "see Not installed yet", "rest"), "Install Rimokon")
			if l := looks[len(looks)-1]; !l.has("Rimokon", "Not installed yet") || !slices.Equal(l.Stops, []string{"needs", "refresh"}) {
				t.Errorf("once it's gone: %+v", l)
			}
		})
	}
}

// A speaker that was picked and is out of the settings: it says so, with nothing to press for it and the way to the others.
func TestPanelOfASpeakerNoLongerSetUp(t *testing.T) {
	onlyOffice := `"speakers":[{"id":"office","kind":"heos","kind_name":"HEOS","host":"o"}],`
	looks, calls := useDesk(t, map[string]string{"": home(noTV, kitchen, bothSpeakers), "-after-that": home(noTV, office, onlyOffice), "-office": home(noTV, with(office, `"reachable":false,"volume":null`, `"reachable":true,"volume":18`), onlyOffice)},
		[]string{"open", "see kitchen", "home after-that", "key + m", "idle", "press device", "press device:speaker:office"}, "18")
	if l := looks[3]; !l.has("kitchen", "Sonos · No longer set up", "Pick another one above, or set this one up again.") || l.has("Not answering") || !slices.Equal(l.Stops, []string{"device", "setup", "refresh"}) || len(l.Off) > 0 {
		t.Errorf("a speaker that's gone: %+v", l)
	}
	if got := asked(calls); len(got) != 0 {
		t.Errorf("rimokon was asked %q", got)
	}
}

// A status that fails is said in the widget's own words: what rimokon wrote may name what nobody else should see.
func TestPanelSaysWhenRimokonCannotTell(t *testing.T) {
	for code, want := range map[string]string{"1": "rimokon status failed", "2": "Rimokon can't read its settings. Run rimokon doctor to see why."} {
		looks, _ := useDesk(t, map[string]string{"": "{}", "-fails": code}, []string{"open"}, want)
		if l := looks[1]; slices.ContainsFunc(l.Texts, func(w string) bool { return strings.Contains(w, "private") }) || !slices.Equal(l.Stops, []string{"setup", "refresh"}) {
			t.Errorf("exit %s: %+v", code, l)
		}
	}
}

// Whoever comes from an older version updates the program first, and then its settings get their new place: the panel says
// one after the other, each with the one button that does it, and nothing of the step before stays.
func TestPanelHelpsAnOlderVersionAlong(t *testing.T) {
	den := home(denOn, denOnly, noSpeaker)
	looks, calls := useDesk(t, map[string]string{"": with(den, can, ""), "-now": den, "-wrong": "2",
		"-old-folder": "2 rimokon: your settings are still in ~/.config/beam; run: rimokon settings move"},
		[]string{"open", "see Update Rimokon", "breaks wrong", "see Rimokon can't read its settings. Run rimokon doctor to see why.", "breaks old-folder", "see Move my settings",
			"press needs", "idle", "open", "home now"}, "den")
	if l := looks[4]; l.has("Update Rimokon") || !slices.Equal(l.Stops, []string{"setup", "refresh"}) {
		t.Errorf("settings that can't be read: %+v", l)
	}
	if l := looks[6]; !l.has("Rimokon", "Settings from an older version", "Your settings and pairings are still in a folder with the old name. A terminal opens and moves them.") ||
		l.has("Update Rimokon") || !slices.Equal(l.Stops, []string{"needs", "refresh"}) || l.Lit {
		t.Errorf("settings in the old place: %+v", l)
	}
	if l := looks[8]; l.Open || l.Tip != "Your settings are from an older version · open the panel to move them" {
		t.Errorf("the bar, for settings in the old place: %+v", l)
	}
	if got, want := asked(calls), []string{"terminal: rimokon settings move"}; !slices.Equal(got, want) {
		t.Errorf("asked for %q, want %q", got, want)
	}
	if l := looks[10]; l.has("Move my settings") || !l.can("power", "remote") {
		t.Errorf("once they're moved: %+v", l)
	}
}

// A computer's updates bring a new Rimokon, and not the widget that goes with it: the panel's last row says so, and a
// terminal renews it. Rimokon is asked when the panel opens, and not each time. Whatever keeps it from telling is no word of that.
func TestPanelIsOlderThanRimokon(t *testing.T) {
	const old, row = "  ! widget   on the bar, but older than this Rimokon (0.6.0, and 0.7.0 is out)\n", "Rimokon has a newer widget"
	den := home(denOn, denOnly, noSpeaker)
	looks, calls := useDesk(t, map[string]string{"": den, "-widget": old}, []string{"open", "see " + row, "key Escape", "open", "see den", "key Down Down Down Down Down Down Down Down Return"}, "")
	if l := looks[2]; !l.has("Update") || l.Stops[len(l.Stops)-1] != "renew" {
		t.Errorf("with a newer one: %+v", l)
	}
	if got, want := strings.Count(calls, "omarchy status widget\n"), 1; got != want {
		t.Errorf("for a panel that opened twice, rimokon was asked %d times, want %d", got, want)
	}
	if got, want := asked(calls), []string{"terminal: rimokon omarchy install widget"}; !slices.Equal(got, want) {
		t.Errorf("asked for %q, want %q", got, want)
	}
	for name, statuses := range map[string]map[string]string{"its own": {"": den}, "no answer": {"": den, "-widget": ""}} {
		if looks, calls := useDesk(t, statuses, []string{"open", "see den", "idle"}, ""); looks[3].has(row) || !strings.Contains(calls, "omarchy status widget\n") {
			t.Errorf("%s: %+v, after %q", name, looks[3], calls)
		}
	}
}

// The words of the rows under each other begin at the same place, also of the one row that's only to be read.
func TestRowsLineUp(t *testing.T) {
	const schedule, display, move = "󰥔", "󰍹", "󰓡"
	status := with(home(denOn, denBedroom, noSpeaker), `"volume":12`, `"volume":12,"schedule":{"command":"off","at":"2031-02-03T22:41:00"}`)
	for _, language := range []string{"en", "ar"} {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			looks, _ := useDesk(t, map[string]string{"": status, "-language": language}, []string{"open", "see den"}, "")
			l := looks[2]
			if !l.has(schedule, display, move) {
				t.Fatalf("not all three rows are there: %q", l.Texts)
			}
			starts := func(icon string) float64 { return l.Starts[l.Texts[slices.Index(l.Texts, icon)+1]] }
			if starts(schedule) != starts(display) || starts(display) != starts(move) || starts(move) == 0 {
				t.Errorf("the schedule's words begin at %v, the display's at %v and the move's at %v", starts(schedule), starts(display), starts(move))
			}
		})
	}
}

// The volume is read as everything else, as in Omarchy's own panels: mute first, then quieter and louder, and the slider is
// filled from where the reading begins.
func TestTheVolumeGrowsTheWayItsRead(t *testing.T) {
	const quiet, minus, plus = "󰕿", "󰍴", "󰐕"
	for _, language := range []string{"en", "ar"} {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			looks, calls := useDesk(t, map[string]string{"": home(denOn, denBedroom, noSpeaker), "-language": language}, []string{"open", "see den", "slide 0.2", "idle"}, "")
			if at := looks[2].Starts; !looks[2].has(quiet, minus, plus) || at[quiet] >= at[minus] || at[minus] >= at[plus] {
				t.Errorf("mute, quieter and louder are at %v, %v and %v", at[quiet], at[minus], at[plus])
			}
			if got, want := asked(calls), []string{"-t =den vol 20"}; !slices.Equal(got, want) {
				t.Errorf("a click on the slider's first fifth asks for %q, want %q", got, want)
			}
		})
	}
}

// The arrow keys get to everything that can be pressed, in turn from the top, and to nothing that can't.
func TestArrowKeysReachEverything(t *testing.T) {
	full := with(home(denOn, denBedroom, cast("paused", 2, 3, 4), kitchen, bothSpeakers, `"shows":[{"name":"family_night","service":"Netflix"},{"name":"cartoons","service":"YouTube"}],`),
		`"volume":12`, `"volume":12,"sleep_in":1900`)
	for _, language := range []string{"en", "ar"} {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			looks, _ := useDesk(t, map[string]string{"": full, "-alone": home(noTV, with(kitchen, "PLAYING", "")), "-language": language},
				[]string{"open", "see Holiday", "walk", "press device", "walk", "press device", "press display", "walk", "press display", "press move", "walk", "home alone", "walk"}, "")
			for _, at := range []int{3, 5, 8, 11, 13} {
				l := looks[at]
				want := slices.Clone(l.Stops)
				if !slices.Equal(slices.Sorted(slices.Values(l.Walked)), slices.Sorted(slices.Values(want))) {
					t.Errorf("look %d: the keys reach %q, of %q", at, l.Walked, want)
				}
			}
		})
	}
}

// What the keys do, each once: Return tells Omarchy's key catcher two things, and only one may be done.
func TestKeysDoWhatTheySay(t *testing.T) {
	statuses := map[string]string{
		"":         with(home(denOn, denBedroom, cast("paused", 2, 3, 4), noSpeaker), `"volume":12`, `"volume":12,"sleep_in":1900`),
		"-playing": home(denOn, denBedroom, cast("playing", 2, 3, 40), noSpeaker), "-quiet": home(denOn, denBedroom, noSpeaker),
		"-tv-bedroom": with(home(denOn, denBedroom, noSpeaker), `"id":"den","backend"`, `"id":"bedroom","backend"`),
		"-sound":      overBluetooth("playing"),
	}
	for name, c := range map[string]struct {
		steps []string
		want  []string // what rimokon was asked besides its status, in turn
	}{
		"space plays":                      {[]string{"key Space", "idle"}, []string{"cast resume"}},
		"space pauses":                     {[]string{"home playing", "key Space", "idle"}, []string{"cast pause"}},
		"the first row under the name":     {[]string{"key Down Return", "idle"}, []string{"-t =den cast --window"}},
		"play, by the keys":                {[]string{"key Down Down Return", "idle"}, []string{"cast resume"}},
		"the one before":                   {[]string{"key Down Down Left Return", "idle"}, []string{"cast prev"}},
		"back to the start":                {[]string{"home playing", "key Down Down Left Return", "idle"}, []string{"cast restart"}},
		"the next one":                     {[]string{"key Down Down Right Return", "idle"}, []string{"cast next"}},
		"stop, where that's all there is":  {[]string{"home sound", "key Down Down Return", "idle"}, []string{"cast stop"}},
		"space, where there's no pause":    {[]string{"home sound", "key Space", "idle"}, nil},
		"louder, from nowhere":             {[]string{"key Right", "idle"}, []string{"-t =den vol 17"}},
		"quieter, on the volume":           {[]string{"key Down Down Down Left", "idle"}, []string{"-t =den vol 7"}},
		"mute, on the volume":              {[]string{"key Down Down Down Return", "idle"}, []string{"-t =den mute"}},
		"cancel the timer":                 {[]string{"key Down Down Down Down Return", "idle"}, []string{"-t =den tv off --cancel"}},
		"power, above the rest":            {[]string{"key Up Right Return", "idle"}, []string{"-t =den tv off"}},
		"another TV":                       {[]string{"key Up Return Down Return", "see bedroom", "idle", "key m", "idle"}, []string{"-t =bedroom mute"}},
		"another TV, by its letter":        {[]string{"key d Down Return", "see bedroom", "idle", "key m", "idle"}, []string{"-t =bedroom mute"}},
		"move it":                          {[]string{"home playing", "key Up Up Down Down Down Down Down Return Return", "idle"}, []string{"-t =den move =bedroom"}},
		"as a display":                     {[]string{"home quiet", "key Down Down Return Down Return", "idle"}, []string{"-t =den screen mirror"}},
		"return, from nowhere: the remote": {[]string{"home quiet", "see den", "key Return", "idle"}, []string{"-t =den remote --window"}},
		"o":                                {[]string{"key o", "idle"}, []string{"-t =den remote --window"}},
		"c":                                {[]string{"key c", "idle"}, []string{"-t =den cast --window"}},
		"p":                                {[]string{"key p", "idle"}, []string{"-t =den tv off"}},
		"s":                                {[]string{"key s", "idle"}, []string{"-t =den screen on"}},
		"m":                                {[]string{"key m", "idle"}, []string{"-t =den mute"}},
		"plus and minus":                   {[]string{"key + + -", "idle"}, []string{"-t =den vol 17"}},
		"a letter that's nothing":          {[]string{"key z", "idle"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, calls := useDesk(t, statuses, append([]string{"open", "see den", "idle"}, c.steps...), "")
			if got := asked(calls); !slices.Equal(got, c.want) {
				t.Errorf("rimokon was asked %q, want %q", got, c.want)
			}
		})
	}
}

// asked is what rimokon was asked to do: not how things are, and not whether the remote's window can open.
func asked(calls string) []string {
	return slices.DeleteFunc(strings.Split(strings.TrimSpace(calls), "\n"), func(call string) bool {
		return call == "mpris" || call == "" || strings.HasSuffix(call, "status --json") || strings.HasSuffix(call, "--check") || call == "omarchy status widget" || strings.HasPrefix(call, "log ") || strings.HasPrefix(call, "pressed ") ||
			strings.HasPrefix(call, "shown: ") || strings.HasPrefix(call, "notified: ")
	})
}

// told is what the desktop was given to show: on Omarchy's on-screen display, and in notifications.
func told(calls string) []string {
	return slices.DeleteFunc(strings.Split(calls, "\n"), func(call string) bool {
		return !strings.HasPrefix(call, "shown: ") && !strings.HasPrefix(call, "notified: ")
	})
}

// This computer's sound over Bluetooth is paused where it comes from, and the panel says so to who presses Space. Its one
// button stops it, and what played is gone at once, while this computer's sound is still on its way back.
func TestSoundOverBluetoothIsOnlyStopped(t *testing.T) {
	for _, c := range []struct{ language, sound, pause, stop string }{
		{"en", "This computer's sound", "To pause this computer's sound, pause it in the app that plays it", "Stop"},
		{"ar", "صوت هذا الحاسوب", "لإيقاف صوت هذا الحاسوب مؤقتًا، أوقفه مؤقتًا في التطبيق الذي يشغّله", "إيقاف"},
	} {
		t.Run(c.language, func(t *testing.T) {
			t.Parallel()
			looks, calls := useDesk(t, map[string]string{"": overBluetooth("playing"), "-language": c.language, "-long": "cast stop"},
				[]string{"open", "see " + c.sound, "idle", "key Space", "see " + c.pause, "key Down Down", "rest", "press stop", "rest"}, "")
			if l := looks[5]; len(l.Cut) > 0 || !l.can("stop") {
				t.Errorf("after a Space: %+v", l)
			}
			if l := looks[7]; l.At != "stop" || l.can("play") || l.can("pause") {
				t.Errorf("its button: %+v", l)
			}
			if l := looks[9]; l.can("stop") || l.has(c.sound) {
				t.Errorf("while it's being stopped: %+v", l)
			}
			if got := asked(calls); !slices.Equal(got, []string{"cast stop"}) {
				t.Errorf("rimokon was asked %q", got)
			}
			if got := told(calls); len(got) > 0 {
				t.Errorf("with the panel open the desktop was given %q", got)
			}
		})
	}
}

// Left and right go where the eye sees them go. In Arabic the volume grows to the left, and what's after the name is left of
// it. Only the keys that play look the same in every language: the next video is on the right.
func TestArrowKeysInArabic(t *testing.T) {
	status := home(denOn, denBedroom, cast("paused", 2, 3, 4), noSpeaker)
	looks, calls := useDesk(t, map[string]string{"": status, "-loud": with(status, `"volume":12`, `"volume":30`), "-language": "ar"}, []string{
		"open", "see Holiday", "idle", "key Left", "idle", "key Down Down Right", "key Return", "idle", "key Up Up Up Left", "rest",
		"home loud", "see 30", "key Down Down Down Right", "idle"}, "")
	if got, want := asked(calls), []string{"-t =den vol 17", "cast next", "-t =den vol 25"}; !slices.Equal(got, want) {
		t.Errorf("rimokon was asked %q, want %q", got, want)
	}
	if at := looks[10].At; at != "power" {
		t.Errorf("left of the name is %q, want power: %+v", at, looks[8:12])
	}
}

// Escape closes what opened last, and the highlight is back where that came from.
func TestEscapeClosesTheListThenThePanel(t *testing.T) {
	looks, _ := useDesk(t, map[string]string{"": home(denOn, denBedroom, noSpeaker)},
		[]string{"open", "see den", "key d", "key Escape", "key Escape", "rest", "open", "rest"}, "")
	if l := looks[3]; !l.can("device:tv:bedroom") || l.At != "device:tv:den" {
		t.Errorf("the list: %+v", l)
	}
	if l := looks[4]; !l.Open || l.can("device:tv:bedroom") || l.At != "device" {
		t.Errorf("after the first Escape: %+v", l)
	}
	if looks[5].Open {
		t.Error("the second Escape leaves the panel open")
	}
	if l := looks[len(looks)-1]; !l.Open || l.At != "" {
		t.Errorf("opened again, nothing is lit yet: %+v", l)
	}
}

// Something the highlight is on goes away: the keyboard goes on from what's there now.
func TestTheHighlightStaysWhenItsRowGoes(t *testing.T) {
	looks, _ := useDesk(t, map[string]string{"": with(home(denOn, denOnly, noSpeaker), `"volume":12`, `"volume":12,"sleep_in":1900`), "-awake": home(denOn, denOnly, noSpeaker)},
		[]string{"open", "see den", "key Down Down", "home awake"}, "")
	if before, after := looks[3].At, looks[4].At; before != "sleep" || after != "display" {
		t.Errorf("the highlight goes from %q to %q, want from sleep to display", before, after)
	}
}

// The mouse on the icon and in the panel.
func TestTheMouse(t *testing.T) {
	status := map[string]string{"": home(denOn, denBedroom, cast("paused", 2, 3, 4), noSpeaker), "-tv-bedroom": with(home(denOn, denBedroom, noSpeaker), `"id":"den","backend"`, `"id":"bedroom","backend"`)}
	looks, calls := useDesk(t, status, []string{"rest", "click", "see Holiday", "idle", "press play", "idle", "press next", "idle", "press device", "press device:tv:bedroom", "see bedroom", "idle",
		"press remote", "idle", "rest", "click", "rest", "click", "rest"}, "")
	if got, want := asked(calls), []string{"cast resume", "cast next", "-t =bedroom remote --window"}; !slices.Equal(got, want) {
		t.Errorf("rimokon was asked %q, want %q", got, want)
	}
	if looks[0].Open || !looks[3].Open || looks[15].Open || !looks[17].Open || looks[19].Open {
		t.Errorf("open: %t, after a click %t, with the remote %t, after a click %t and after another %t", looks[0].Open, looks[3].Open, looks[15].Open, looks[17].Open, looks[19].Open)
	}
}

// How things are is asked every half minute, and when somebody opens the panel, points at the icon or right-clicks it. Once,
// however many monitors there are; and not at all while nobody can look.
func TestOnlyAskedWhileSomebodyLooks(t *testing.T) {
	status := home(denOn, denOnly, noSpeaker)
	count := func(steps ...string) (statuses, players int) {
		_, calls := useDesk(t, map[string]string{"": status, "-bars": "2"}, steps, "")
		return strings.Count(calls, "status --json\n"), strings.Count(calls, "mpris\n")
	}
	if n, players := count("rest", "rest", "rest", "rest"); n != 1 || players != 1 {
		t.Errorf("two bars in two seconds: %d statuses and %d media players, want one of each", n, players)
	}
	if n, _ := count("lock", "rest", "hurry", "rest", "rest", "rest"); n > 1 {
		t.Errorf("behind the lock screen it asks %d times", n)
	}
	if n, _ := count("lock", "rest", "unlock", "rest"); n != 2 {
		t.Errorf("unlocked, it has asked %d times, want once more", n)
	}
	if n, _ := count("rest", "right", "rest"); n != 2 {
		t.Errorf("after a right click it has asked %d times, want 2", n)
	}
}

// The remote that doesn't come up, though it could: the panel is back and says why, until it's closed.
func TestPanelSaysWhyTheRemoteDidntComeUp(t *testing.T) {
	looks, _ := useDesk(t, map[string]string{"": home(denOn, denOnly, noSpeaker), "-unopened": "rimokon: the window stopped at once"},
		[]string{"open", "see den", "idle", "press remote", "idle", "rest", "rest", "key Escape", "rest", "open", "rest", "idle"}, "den")
	if l := looks[7]; !l.Open || !l.has("the window stopped at once") {
		t.Errorf("after the press: %+v", l)
	}
	if l := looks[12]; !l.Open || l.has("the window stopped at once") {
		t.Errorf("opened again: %+v", l)
	}
}

// The program behind the media keys that won't stay up is started again later and later, six times in all.
func TestMediaKeysAreTriedAgain(t *testing.T) {
	tries := func(steps ...string) int {
		_, calls := useDesk(t, map[string]string{"": home(denOn, denOnly, noSpeaker), "-no-player": "1"}, steps, "")
		return strings.Count(calls, "mpris\n")
	}
	if n := tries("rest", "rest", "rest"); n != 1 {
		t.Errorf("started %d times in a second and a half, want once", n)
	}
	if n := tries("hurry", "rest", "rest", "rest", "rest", "rest", "rest", "rest", "rest"); n != 6 {
		t.Errorf("started %d times in all, want 6", n)
	}
}

// Everything can be asked for by other programs, and key bindings, by the shell's own socket.
func TestOtherProgramsCanAsk(t *testing.T) {
	status := home(denOn, denOnly, cast("playing", 2, 3, 4), noSpeaker)
	looks, calls := useDesk(t, map[string]string{"": status, "-after": with(status, `"volume":12`, `"volume":44,"muted":true`), "-bars": "2"}, []string{"rest", "call status", "call open", "see Holiday", "call close",
		"call tvVolume den 39 true", "call status", "call volumeUp", "idle", // a level goes out once the wheel rests
		"call playPause", "idle", "call next", "idle", "call previous", "idle", "call toggleMute", "idle", "call togglePower", "idle", "call scene movie", "idle", "call mirrorScreen", "idle",
		"call remote", "idle", "call caster", "idle"}, "")
	want := []string{"-t =den vol 44", "cast pause", "cast next", "cast prev", "-t =den unmute", "-t =den tv off", "-t =den movie", "-t =den screen mirror", "-t =den remote --window --toggle", "-t =den cast --window"}
	if got := asked(calls); !slices.Equal(got, want) {
		t.Errorf("rimokon was asked %q, want %q", got, want)
	}
	if got := looks[2].Said; got != "den · On · casting · Holiday · TV speakers 12" {
		t.Errorf("the status is %q", got)
	}
	// What the remote tells of the TV's own volume shows at once
	if got := looks[7].Said; got != "den · On · casting · Holiday · TV speakers Muted" {
		t.Errorf("once the TV is muted the status is %q", got)
	}
	if looks[2].Open || !looks[4].Open || looks[6].Open {
		t.Errorf("open: %t, asked to %t, and asked to close %t", looks[2].Open, looks[4].Open, looks[6].Open)
	}
}

// In a home with only speakers nothing is ever sent to a TV, by no key and no other program.
func TestOnlySpeakersNeverATV(t *testing.T) {
	status := home(noTV, kitchen, bothSpeakers)
	_, calls := useDesk(t, map[string]string{"": status, "-kitchen": status}, []string{"open", "see kitchen", "idle", "key p s c x", "idle", "call togglePower", "call toggleScreen", "call mirrorScreen", "call toggleHeadless",
		"call caster", "idle", "key Return", "idle", "open", "press play", "idle"}, "")
	if got, want := asked(calls), []string{"-s =kitchen remote --window", "-s =kitchen sonos pause"}; !slices.Equal(got, want) {
		t.Errorf("rimokon was asked %q, want %q", got, want)
	}
}

// Every word in the panel can be read, and the highlight seen, in each of Omarchy's own themes: as it opens, with the
// highlight on the quieter words, on the one filled button, and with what went wrong in the theme's red.
func TestEverythingCanBeReadInEveryTheme(t *testing.T) {
	_, omarchy, _ := omarchyShell(t)
	themes, err := os.ReadDir(filepath.Join(omarchy, "themes"))
	if err != nil || len(themes) < 10 {
		t.Fatalf("Omarchy's themes: %d, %v", len(themes), err)
	}
	var steps, names []string
	for _, theme := range themes {
		names = append(names, theme.Name())
		steps = append(steps, "theme "+theme.Name(), "rest")
	}
	status := home(denOn, denOnly, cast("paused", 1, 3, 4), noSpeaker, `"screen":{"active":true,"mode":"stream","layout":"mirror","output":"DP-1","streaming":false},`)
	for place, c := range map[string]struct {
		more   map[string]string
		first  []string
		shown  string
		marked string
	}{
		"as it opens":                 {nil, []string{"open", "see Holiday"}, "Paused · 0:04 / 30:00", ""},
		"the highlight on words":      {nil, []string{"open", "see Holiday", "key Down"}, "Paused · 0:04 / 30:00", "title"},
		"the highlight on the button": {nil, []string{"open", "see Holiday", "key Down Down"}, "Holiday", "play"},
		"what went wrong":             {map[string]string{"-fails": "1"}, []string{"open", "see rimokon status failed"}, "rimokon status failed", ""},
	} {
		t.Run(place, func(t *testing.T) {
			t.Parallel()
			statuses := map[string]string{"": status}
			maps.Copy(statuses, c.more)
			looks, _ := useDesk(t, statuses, append(slices.Clone(c.first), steps...), "")
			for i, name := range names {
				if l := looks[len(c.first)+2*i+2]; len(l.Faint) > 0 || !l.has(c.shown) || l.At != c.marked {
					t.Errorf("%s: hard to read: %q, of %q with the highlight on %q", name, l.Faint, l.Texts, l.At)
				}
			}
		})
	}
}
