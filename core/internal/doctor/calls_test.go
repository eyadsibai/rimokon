package doctor

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
)

// What a call on this computer does to the TV (#190): whether that's on, whether what it takes is there, which
// apps would count right now, and whether the TV says that something plays.
func TestPausingTheTVDuringACall(t *testing.T) {
	const (
		title = "pause the TV during a call"
		on    = "[calls]\npause = true\n"
		lg    = "[tv.den]\nkind = \"lg\"\nhost = \"192.0.2.7\"\n"
	)
	var (
		zoom  = config.Recorder{Name: "ZOOM VoiceEngine", Program: "zoom"}
		obs   = config.Recorder{Name: "OBS", Program: "obs"}
		other = config.Recorder{Name: "My Softphone", Program: "my-softphone"}

		isOn  = Check{"calls", OK, title, "on", ""}
		runs  = Check{"calls", OK, "rimokon mpris", "it runs", ""}
		quiet = Check{"calls", OK, "records now", "nothing; run this again during a call, to see whether that counts", ""}
		anLG  = Check{"calls", OK, "den", "says whether something plays in every app from webOS 7 on (2022), and only in YouTube before that", ""}
	)
	records := func(says string) Check {
		return Check{"calls", OK, "records now", says + "; only and ignore under [calls] say which apps count", ""}
	}
	tv := func(kind, more string) string {
		return "[tv.den]\nkind = \"" + kind + "\"\nhost = \"192.0.2.7\"\n" + more
	}
	for _, c := range []struct {
		name, conf string
		set        func(*lab)
		want       []Check
	}{
		{name: "off", conf: lg, want: []Check{{"calls", Skip, title, "off", "pause = true under [calls] in config.toml turns it on"}}},
		{name: "off, and it says so", conf: lg + "[calls]\npause = false\nonly = [\"zoom\"]\n",
			want: []Check{{"calls", Skip, title, "off", "pause = true under [calls] in config.toml turns it on"}}},
		{name: "off on a Mac", conf: lg, set: func(l *lab) { l.linux = false }},
		{name: "on a Mac", conf: lg + on, set: func(l *lab) { l.linux = false }, want: []Check{{"calls", Warn, title, "needs Linux", ""}}},
		{name: "with no TV", conf: on},

		{name: "nobody records", conf: lg + on, want: []Check{isOn, runs, quiet, anLG}},
		{name: "an app for calls, and others", conf: lg + on, set: func(l *lab) { l.records(zoom, obs, other, zoom) },
			want: []Check{isOn, runs, records("zoom (a call), obs (not a call), program:my-softphone (a call)"), anLG}},
		{name: "only and ignore", conf: lg + on + "only = [\"obs\", \"zoom\"]\nignore = [\"zoom\"]\n", set: func(l *lab) { l.records(zoom, obs, other) },
			want: []Check{isOn, runs, records("zoom (not a call), obs (a call), program:my-softphone (not a call)"), anLG}},

		{name: "no pactl", conf: lg + on, set: func(l *lab) { l.tools["pactl"] = false },
			want: []Check{isOn, runs, {"calls", Warn, "pactl", "not installed; only it says when this computer is on a call", installhint.Pactl.Hint()}, anLG}},
		{name: "no sound server", conf: lg + on, set: func(l *lab) {
			l.recording = func(context.Context) ([]config.Recorder, error) {
				return nil, errors.New("pactl can't list source-outputs: no")
			}
		}, want: []Check{isOn, runs, {"calls", Warn, "pactl", "pactl can't list source-outputs: no", "try it: pactl info"}, anLG}},
		{name: "nobody has the media keys", conf: lg + on, set: func(l *lab) { l.mediaKeys = func(context.Context) (bool, error) { return false, nil } },
			want: []Check{isOn, {"calls", Warn, "rimokon mpris", "it pauses the TV, and it doesn't run",
				"systemctl --user enable --now rimokon-mpris.service   (on Omarchy: Media keys control the TV, in the widget's settings)"}, quiet, anLG}},
		{name: "no desktop", conf: lg + on, set: func(l *lab) {
			l.mediaKeys = func(context.Context) (bool, error) { return false, errors.New("there's no session bus") }
		}, want: []Check{isOn, {"calls", Skip, "rimokon mpris", "it pauses the TV, and whether it runs can't be seen here (there's no session bus)", ""}, quiet, anLG}},

		{name: "a Samsung", conf: tv("samsung", "") + on,
			want: []Check{isOn, runs, quiet, {"calls", OK, "den", "says whether something plays in YouTube, and not in its other apps, which are left alone", ""}}},
		{name: "a TV with DLNA", conf: tv("dlna", "") + on,
			want: []Check{isOn, runs, quiet, {"calls", OK, "den", "says whether something plays in its DLNA player, and not in its own apps, which are left alone", ""}}},
		{name: "over HDMI", conf: "[tv.den]\nkind = \"cec\"\nhost = \"auto\"\n" + on,
			want: []Check{isOn, runs, quiet, {"calls", Warn, "den", "doesn't say whether its own apps play, so they're left alone", ""}}},
		{name: "an Android TV", conf: tv("androidtv", "") + on,
			want: []Check{isOn, runs, quiet, {"calls", Warn, "den",
				"says whether something plays in most apps, with network debugging on, and that's off, so its apps are left alone; what Rimokon casts is paused",
				"rimokon -t den tv adb setup"}}},
		{name: "with network debugging", conf: tv("androidtv", "adb = true\n") + on,
			want: []Check{isOn, runs, quiet, {"calls", OK, "den", "says whether something plays in most apps, with network debugging on", ""}}},
		{name: "a Fire TV", conf: tv("firetv", "") + on,
			want: []Check{isOn, runs, quiet, {"calls", OK, "den", "says whether something plays in most apps", ""}}},
		{name: "a TV away from home", conf: tv("lg", "remote = true\n") + on,
			want: []Check{isOn, runs, quiet, {"calls", OK, "den", "is away from home, so a call leaves it alone", ""}}},
		{name: "the TV of this command", conf: "default = \"den\"\n" + lg + "[tv.attic]\nkind = \"roku\"\nhost = \"192.0.2.8\"\n" + on, set: func(l *lab) { l.TV = "attic" },
			want: []Check{isOn, runs, quiet, {"calls", OK, "attic", "says whether something plays in the channels that use the Roku's own player", ""}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := newLab(t, c.conf)
			l.tools["pactl"] = true
			l.mediaKeys = func(context.Context) (bool, error) { return true, nil }
			l.records()
			if c.set != nil {
				c.set(l)
			}
			var got []Check
			for _, check := range l.Run(context.Background()).Checks {
				if check.Group == "calls" {
					got = append(got, check)
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("\n%+v, want\n%+v", got, c.want)
			}
		})
	}
}

// records has these apps record.
func (l *lab) records(apps ...config.Recorder) {
	l.recording = func(context.Context) ([]config.Recorder, error) { return apps, nil }
}
