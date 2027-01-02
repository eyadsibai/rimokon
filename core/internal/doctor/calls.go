package doctor

import (
	"context"
	"slices"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/calls"
	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
)

// checkCalls is about pausing the TV while this computer is on a call: whether that's on, and what it takes.
// The TV isn't asked.
func (d *Doctor) checkCalls(ctx context.Context, r *Report, settings *config.Dict) {
	add := func(status Status, title, detail, fix string) { r.add("calls", status, title, detail, fix) }
	const title = "pause the TV during a call"
	rules := settings.Calls()
	switch {
	case rules.On() && !d.linux:
		add(Warn, title, "needs Linux", "")
		return
	case !rules.On():
		if d.linux {
			add(Skip, title, "off", "pause = true under [calls] in config.toml turns it on")
		}
		return
	}
	add(OK, title, "on", "")

	switch runs, err := d.mediaKeys(ctx); {
	case err != nil:
		add(Skip, "rimokon mpris", "it pauses the TV, and whether it runs can't be seen here ("+err.Error()+")", "")
	case !runs:
		add(Warn, "rimokon mpris", "it pauses the TV, and it doesn't run",
			"systemctl --user enable --now rimokon-mpris.service   (on Omarchy: Media keys control the TV, in the widget's settings)")
	default:
		add(OK, "rimokon mpris", "it runs", "")
	}

	if !d.which(calls.Tool) {
		add(Warn, calls.Tool, "not installed; only it says when this computer is on a call", installhint.Pactl.Hint())
	} else if apps, err := d.recording(ctx); err != nil {
		add(Warn, calls.Tool, err.Error(), "try it: "+calls.Tool+" info")
	} else {
		add(OK, "records now", whoRecords(rules, apps), "")
	}

	if tv, err := config.ResolveTV(d.TV, settings); err == nil && tv != nil {
		d.saysPlaying(add, tv)
	}
}

// recording are the apps that record from a microphone now.
func recording(ctx context.Context) ([]config.Recorder, error) {
	apps, _, err := calls.Recording(ctx, func(config.Recorder) bool { return true })
	return apps, err
}

// whoRecords names these apps as the settings do, and says which of them are a call.
func whoRecords(rules *config.Calls, apps []config.Recorder) string {
	var said []string
	for _, app := range apps {
		says := app.Setting() + " (not a call)"
		if rules.Counts(app) {
			says = app.Setting() + " (a call)"
		}
		if !slices.Contains(said, says) { // an app may have several streams
			said = append(said, says)
		}
	}
	if said == nil {
		return "nothing; run this again during a call, to see whether that counts"
	}
	return strings.Join(said, ", ") + "; only and ignore under [calls] say which apps count"
}

// saysPlaying is about the TV that the media keys are for: only what's known to play is paused.
func (d *Doctor) saysPlaying(add func(status Status, title, detail, fix string), tv *config.Dict) {
	name, about := tv.Value("name"), device.About(tv.Value("kind"))
	casts := ""
	if about.Casts() {
		casts = "; what Rimokon casts is paused"
	}
	switch {
	case d.path(tv.Value("host"), tv.Value("remote")).Remote():
		add(OK, name, "is away from home, so a call leaves it alone", "")
	case about.TellsPlay == "":
		add(Warn, name, "doesn't say whether its own apps play, so they're left alone"+casts, "")
	case about.NetworkDebugging && !config.FlagOn(tv.Value("adb")):
		add(Warn, name, "says whether something plays "+about.TellsPlay+", and that's off, so its apps are left alone"+casts,
			"rimokon -t "+name+" tv adb setup")
	default:
		add(OK, name, "says whether something plays "+about.TellsPlay, "")
	}
}
