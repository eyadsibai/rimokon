package config

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// Apps as the sound server knows them, from PulseAudio's and PipeWire's own names for them.
var (
	zoomCall    = Recorder{Name: "ZOOM VoiceEngine", Program: "zoom"}
	teamsCall   = Recorder{Name: "Chromium input", Program: "teams-for-linux"}
	discordCall = Recorder{Name: "WEBRTC VoiceEngine", Program: "Discord"}
	firefoxCall = Recorder{Name: "Firefox", Program: "firefox-bin", ID: "org.mozilla.firefox"}
	softphone   = Recorder{Name: "My phone", Program: "my-softphone"}
)

func callsIn(t *testing.T, text string) *Calls {
	t.Helper()
	settings, err := parseTOML("config.toml", text)
	if err != nil {
		t.Fatal(err)
	}
	return settings.Copy().Calls()
}

func TestCallsAreOffUnlessTheSettingsSaySo(t *testing.T) {
	for text, on := range map[string]bool{"": false, "[calls]": false, "[calls]\npause=false": false, "[calls]\nonly=['zoom']": false, "[calls]\npause=true": true} {
		if got := callsIn(t, text).On(); got != on {
			t.Errorf("%q: on is %t", text, got)
		}
	}
}

func TestWhichAppsCountAsACall(t *testing.T) {
	quiet := Recorder{Name: "PipeWire ALSA [voxtype]", Program: "voxtype"}
	for _, test := range []struct {
		name, text string
		app        Recorder
		counts     bool
	}{
		{"any app", "", softphone, true},
		{"a browser", "", firefoxCall, true},
		{"an app that says nothing of itself", "", Recorder{}, true},
		{"dictation", "", quiet, false},
		{"a level meter, by its ID", "", Recorder{Name: "Settings", Program: "settings-app", ID: "org.gnome.VolumeControl"}, false},
		{"the recorder that Rimokon uses", "", Recorder{Name: "pw-record", Program: "pw-cat"}, false},
		{"dictation that only names", "only=['voxtype']", quiet, true},
		{"only this app", "only=['zoom']", zoomCall, true},
		{"only this app, and it's another", "only=['zoom']", firefoxCall, false},
		{"only this app, and it says nothing of itself", "only=['zoom']", Recorder{}, false},
		{"only no app is every app", "only=[]", firefoxCall, true},
		{"ignored", "ignore=['discord']", discordCall, false},
		{"another is ignored", "ignore=['discord']", zoomCall, true},
		{"ignored, and only names it too", "only=['zoom','teams']\nignore=['zoom']", zoomCall, false},
		{"the other one that only names", "only=['zoom','teams']\nignore=['zoom']", teamsCall, true},
		{"ignored by its program, and only names the app", "only=['zoom']\nignore=['program:zoom']", zoomCall, false},
		{"its name as people write it", "only=['Microsoft Teams']", teamsCall, true},
		{"an app made with Electron isn't Chromium", "ignore=['chromium']", teamsCall, true},
		{"another program", "only=['program:my-softphone']", softphone, true},
		{"another program, by the name that it gives itself", "only=['program:My phone']", softphone, true},
		{"another program, and it's only a part of a word", "only=['program:my-soft']", softphone, false},
		{"another program, after an update", "only=['program:python3.13']", Recorder{Name: "PipeWire ALSA [python3.14]", Program: "python3.14"}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := callsIn(t, "[calls]\npause=true\n"+test.text).Counts(test.app); got != test.counts {
				t.Errorf("counts: %t", got)
			}
		})
	}
	if (*Calls)(nil).Counts(quiet) || !(*Calls)(nil).Counts(zoomCall) {
		t.Error("with no settings, it isn't as with pause alone")
	}
}

// What doctor calls an app can be written into the settings as it is.
func TestAnAppsNameInTheSettings(t *testing.T) {
	for want, app := range map[string]Recorder{"zoom": zoomCall, "teams": teamsCall, "discord": discordCall, "firefox": firefoxCall,
		"program:my-softphone": softphone, "program:Some App": {Name: "Some App"},
		"program:زووم": {Name: "زووم"}, "program:My \"Phone\" [31m 2": {Name: "My\n\"Phone\" \x1b[31m\t2"}, "electron": {Name: "Chromium input", Program: "electron37"}} {
		if got := app.Setting(); got != want {
			t.Errorf("%+v is %q, not %q", app, got, want)
		}
		if !callsIn(t, "[calls]\nonly=['"+want+"']").Counts(app) {
			t.Errorf("only %q isn't %+v", want, app)
		}
	}
	names, _ := CallApps()
	for i, name := range names {
		if app, ok := callSetting(name); !ok || app != name || slices.Index(names, name) != i {
			t.Errorf("%q in the settings is %q, %t", name, app, ok)
		}
	}
}

func TestCallsInvalidSettings(t *testing.T) {
	for _, test := range []struct{ name, text, want string }{
		{"not a table", "calls=true", "config.toml:1: invalid or unknown TOML setting 'calls'"},
		{"unknown field", "[calls]\npause=true\nbrowser=true", "config.toml:3: invalid or unknown TOML setting 'calls.browser'"},
		{"pause isn't true or false", "[calls]\n\npause='yes'", "config.toml:3: invalid or unknown TOML setting 'calls.pause': it's true or false"},
		{"only isn't a list", "[calls]\nonly='zoom'", `config.toml:2: invalid or unknown TOML setting 'calls.only': it's a list of apps, such as ["zoom", "firefox"]`},
		{"a number in ignore", "[calls]\nignore=['zoom', 1]", "config.toml:2: invalid or unknown TOML setting 'calls.ignore': it's a list of apps"},
		{"an unknown app", "[calls]\npause=true\nonly=['zoom','zom']", `config.toml:3: invalid or unknown TOML setting 'calls.only': Rimokon doesn't know the app "zom"; ` +
			"for a call in a browser, name the browser, and for any other program write program: and its file name"},
		{"an empty name", "[calls]\nignore=['']", "config.toml:2: invalid or unknown TOML setting 'calls.ignore': Rimokon doesn't know the app"},
		{"a program with no name", "[calls]\nignore=['program:']", "config.toml:2: invalid or unknown TOML setting 'calls.ignore': Rimokon doesn't know the app"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := parseTOML("config.toml", test.text)
			if err == nil || !strings.HasPrefix(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
			if log := err.(NotPlain).ForLog(); !strings.HasSuffix(log, "of config.toml is invalid TOML") {
				t.Errorf("the log has %q", log)
			}
		})
	}
	t.Setenv(RedactSettingValuesEnv, "1")
	if _, err := parseTOML("config.toml", "[calls]\nonly=['zoom','private']"); err == nil || strings.Contains(err.Error(), "private") || !strings.Contains(err.Error(), "app 2 of it") {
		t.Errorf("where no values are shown: %v", err)
	}
}

func TestCallsStayAsTheyAreInTheSettings(t *testing.T) {
	const calls = "[calls]\npause = true # for work\nonly = ['zoom']\nignore = ['program:my-softphone']\n"
	settings, err := parseTOML("config.toml", calls)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := EncodeSettings(settings)
	if err != nil {
		t.Fatal(err)
	}
	if c := callsIn(t, encoded); !c.On() || !c.Counts(zoomCall) || c.Counts(firefoxCall) || c.Counts(softphone) {
		t.Errorf("written anew they're\n%s", encoded)
	}

	tomlHome(t)
	before := "default='den'\n[tv.den]\nkind='lg'\nhost='127.0.0.1'\n[tv.other]\nkind='lg'\nhost='127.0.0.2'\n" + calls
	write(t, ConfigFile(), before)
	if _, err := UseTV("other"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(ConfigFile())
	if want := strings.Replace(before, "'den'", "'other'", 1); err != nil || string(got) != want {
		t.Errorf("another TV as the default changed them (%v):\n%s", err, got)
	}
}
