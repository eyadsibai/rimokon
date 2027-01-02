package config

import (
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// Calls are the [calls] settings: whether the TV pauses while this computer is on a call, and which of the
// apps that record sound count as one.
type Calls struct {
	pause        bool
	only, ignore []string // an app's name in callApps, or program: and what it's called
	source       map[string]any
}

// Calls returns the [calls] settings of this snapshot, nil without any.
func (d *Dict) Calls() *Calls { return d.calls }

// On says whether the TV pauses while this computer is on a call. It's off unless the settings say so.
func (c *Calls) On() bool { return c != nil && c.pause }

// Recorder is an app that records sound on this computer, as the sound server knows it: by the name it gives
// itself, its program's file name and its ID. Any of them may be missing.
type Recorder struct{ Name, Program, ID string }

// Counts says whether this computer is on a call when r records. An app that the settings ignore never
// counts, also when only names it.
func (c *Calls) Counts(r Recorder) bool {
	if c != nil {
		switch {
		case slices.ContainsFunc(c.ignore, r.is):
			return false
		case len(c.only) > 0:
			return slices.ContainsFunc(c.only, r.is)
		}
	}
	app := r.app()
	return app == nil || !app.quiet
}

// anyProgram begins the name of an app that callApps doesn't have: its program's file name follows.
const anyProgram = "program:"

// Setting is what the [calls] settings call the app: a name of Rimokon's own, or program: and what it's called.
func (r Recorder) Setting() string {
	if app := r.app(); app != nil {
		return app.name
	}
	for _, called := range []string{r.Program, r.Name, r.ID} {
		if words(called) != nil { // (an app may have put a line break or a terminal code into its name)
			return anyProgram + textfmt.Printable(called)
		}
	}
	return anyProgram + "unknown"
}

// is says whether r is the app of a name in the settings.
func (r Recorder) is(setting string) bool {
	if called, other := strings.CutPrefix(setting, anyProgram); other {
		want := words(called)
		return holds(words(r.Program), want) || holds(words(r.Name), want) || holds(words(r.ID), want)
	}
	app := r.app()
	return app != nil && app.name == setting
}

// app is which app r is, nil for one that isn't in callApps. Its program says it best: an app made with
// Electron gives itself the name Chromium.
func (r Recorder) app() *callApp {
	for _, called := range []string{r.Program, r.ID, r.Name} {
		if app := appCalled(called); app != nil {
			return app
		}
	}
	return nil
}

// callApp is an app that [calls] can name, and what else the sound server may call it.
type callApp struct {
	name  string
	also  []string
	quiet bool // it records for something else than a call: it counts only when only names it
}

// callApps are the apps by name. An app is known by its name or another one of it as whole words, in what
// it calls itself ("ZOOM VoiceEngine"), its program ("teams-for-linux") or its ID ("org.mozilla.firefox").
var callApps = []callApp{
	// For calls
	{name: "zoom"}, {name: "teams"}, {name: "webex", also: []string{"CiscoCollabHost"}}, {name: "jitsi"},
	{name: "discord", also: []string{"DiscordPTB", "DiscordCanary", "vesktop", "legcord", "webcord"}},
	{name: "slack"}, {name: "signal"}, {name: "telegram"}, {name: "whatsapp", also: []string{"zapzap", "wasistlos"}},
	{name: "element", also: []string{"im.riot"}}, {name: "mattermost"}, {name: "zulip"}, {name: "rocketchat", also: []string{"rocket.chat"}},
	{name: "nextcloud"}, {name: "viber"}, {name: "wire"}, {name: "jami"}, {name: "linphone"}, {name: "gnome-calls", also: []string{"org.gnome.calls"}},
	{name: "mumble"}, {name: "teamspeak", also: []string{"ts3client"}}, {name: "steam", also: []string{"steamwebhelper"}},
	// Browsers, where a call is a page
	{name: "firefox"}, {name: "librewolf"}, {name: "zen"}, {name: "waterfox"}, {name: "floorp"},
	{name: "chrome"}, {name: "chromium"}, {name: "brave"}, {name: "edge", also: []string{"msedge"}}, {name: "vivaldi"}, {name: "opera"},
	{name: "epiphany"}, {name: "falkon"}, {name: "qutebrowser"},
	{name: "electron"}, // an app that runs with the computer's own Electron says no more than this
	// Dictation
	{name: "voxtype", quiet: true}, {name: "whisper", quiet: true},
	// Level meters, and what changes the microphone's sound
	{name: "pavucontrol", quiet: true}, {name: "pwvucontrol", quiet: true}, {name: "wiremix", quiet: true},
	{name: "pulsemixer", quiet: true}, {name: "easyeffects", quiet: true}, {name: "noisetorch", quiet: true}, {name: "cava", quiet: true},
	{name: "quickshell", quiet: true}, {name: "plasmashell", quiet: true},
	{name: "gnome-control-center", also: []string{"org.gnome.VolumeControl", "org.gnome.Settings"}, quiet: true},
	// Recorders. Rimokon records the voice for a search with one of them, too
	{name: "obs", also: []string{"obsproject"}, quiet: true}, {name: "audacity", quiet: true}, {name: "ffmpeg", quiet: true},
	{name: "arecord", quiet: true}, {name: "parec", also: []string{"parecord", "pacat"}, quiet: true},
	{name: "pw-record", also: []string{"pw-cat"}, quiet: true}, {name: "rimokon", quiet: true},
}

// CallApps are the names that [calls] knows, in order, and which of them count only when only names them.
func CallApps() (names []string, quiet map[string]bool) {
	quiet = map[string]bool{}
	for _, app := range callApps {
		names = append(names, app.name)
		quiet[app.name] = app.quiet
	}
	return names, quiet
}

func appCalled(called string) *callApp {
	has := words(called)
	for i, app := range callApps {
		if holds(has, words(app.name)) || slices.ContainsFunc(app.also, func(also string) bool { return holds(has, words(also)) }) {
			return &callApps[i]
		}
	}
	return nil
}

// words are a name's words in small letters, without the version at a word's end: "electron37" is electron.
func words(s string) []string {
	var out []string
	for _, word := range strings.FieldsFunc(strings.ToLower(path.Base(s)), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if word = strings.TrimRightFunc(word, unicode.IsDigit); word != "" {
			out = append(out, word)
		}
	}
	return out
}

// holds says whether want's words are in has, next to each other.
func holds(has, want []string) bool {
	for i := 0; len(want) > 0 && i+len(want) <= len(has); i++ {
		if slices.Equal(has[i:i+len(want)], want) {
			return true
		}
	}
	return false
}

// parseCalls returns the path of an invalid setting, and what to write there.
func parseCalls(value any, order map[string]int) (calls *Calls, invalid []string, hint string) {
	fields, ok := value.(map[string]any)
	if !ok {
		return nil, []string{"calls"}, ""
	}
	calls = &Calls{source: fields}
	for _, field := range orderedKeys(fields, order, "calls") {
		switch field {
		case "pause":
			if calls.pause, ok = fields[field].(bool); !ok {
				hint = "it's true or false"
			}
		case "only":
			calls.only, hint = callSettings(fields[field])
		case "ignore":
			calls.ignore, hint = callSettings(fields[field])
		default:
			return nil, []string{"calls", field}, ""
		}
		if hint != "" {
			return nil, []string{"calls", field}, hint
		}
	}
	return calls, nil, ""
}

// callSettings are the apps of a list in the settings, or what to write there instead.
func callSettings(value any) (apps []string, hint string) {
	said, ok := stringList(value)
	if !ok {
		return nil, `it's a list of apps, such as ["zoom", "firefox"]`
	}
	for i, name := range said {
		app, ok := callSetting(name)
		if !ok {
			return nil, unknownCallApp(i, name)
		}
		apps = append(apps, app)
	}
	return apps, ""
}

// callSetting is an app's name as Recorder.is compares it, from how somebody wrote it ("Microsoft Teams").
func callSetting(name string) (string, bool) {
	if called, other := strings.CutPrefix(strings.TrimSpace(name), anyProgram); other {
		return anyProgram + called, words(called) != nil
	}
	if app := appCalled(name); app != nil {
		return app.name, true
	}
	return "", false
}

// unknownCallApp is what to do about the name at i in a list. The name itself is left out where it may not be shown.
func unknownCallApp(i int, name string) string {
	which := fmt.Sprintf("the app %q", name)
	if os.Getenv(RedactSettingValuesEnv) == "1" {
		which = fmt.Sprintf("app %d of it", i+1)
	}
	return "Rimokon doesn't know " + which + "; for a call in a browser, name the browser, and for any other program " +
		"write " + anyProgram + " and its file name"
}

// hinted is a mistake in the settings that says what to write there.
func hinted(err error, hint string) error {
	if mistake, ok := err.(NotPlain); ok && hint != "" {
		mistake.Why += ": " + hint
		return mistake
	}
	return err
}
