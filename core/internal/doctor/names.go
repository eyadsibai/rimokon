package doctor

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/omarchy"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// The group of what an older Rimokon left behind by the name that it had. Nothing is said of what has the new one.
// (checkOldUnits has the commands that are gone.)
const oldNames = "old names"

// ownUnits are Rimokon's own systemd units as they were called until v0.13.0, and as they are now. (A timer has a
// service beside it.)
var ownUnits = [][2]string{{"beam-mpris.service", "rimokon-mpris.service"}, {"lgtv-devmode-renew.timer", "rimokon-devmode-renew.timer"}}

// userUnits is where the systemd units of the person's own are.
func userUnits() string { return filepath.Join(filepath.Dir(config.ConfigDir()), "systemd", "user") }

// unitFiles are the files of a unit and of those that go by the same name, and the links that turn it on.
func unitFiles(unit string) (files []string) {
	for _, in := range []string{"", "*.wants"} {
		for _, kind := range []string{".service", ".timer"} {
			found, _ := filepath.Glob(filepath.Join(escapeGlob(userUnits()), in, stem(unit)+kind))
			files = append(files, found...)
		}
	}
	return files
}

func stem(unit string) string { return strings.TrimSuffix(unit, filepath.Ext(unit)) }

// checkOwnUnits is about Rimokon's units that were turned on or copied by an old name. systemd says nothing of it:
// the package's file is gone, and it passes over a link that leads nowhere.
func (d *Doctor) checkOwnUnits(r *Report) {
	for _, unit := range ownUnits {
		old, now := unit[0], unit[1]
		files := unitFiles(old)
		if files == nil {
			continue
		}
		for i, file := range files {
			files[i] = textfmt.ShellQuote(file)
		}
		fix := "systemctl --user stop " + old + "; rm " + strings.Join(files, " ") + "; "
		if source := filepath.Join(filepath.Dir(d.exe), "..", "..", "examples", "systemd"); isFile(filepath.Join(source, now)) { // a checkout's
			fix += "cp " + textfmt.ShellQuote(source) + "/" + stem(now) + ".* " + textfmt.ShellQuote(userUnits()) + "/; "
		}
		r.add(oldNames, Warn, old, "the systemd unit is called "+now+" now", fix+"systemctl --user daemon-reload; systemctl --user enable --now "+now)
	}
}

// checkOldTimers is about sleep timers set before the update. What one runs finds no record of it (sleeptimer).
func checkOldTimers(r *Report) {
	run := os.Getenv("XDG_RUNTIME_DIR")
	if run == "" {
		return
	}
	found, _ := filepath.Glob(filepath.Join(escapeGlob(run), "systemd", "transient", "beam-sleep-*.timer"))
	for _, unit := range found {
		name := filepath.Base(unit)
		r.add(oldNames, Warn, name, "the sleep timer was set before the update, and won't turn the TV off",
			"systemctl --user stop "+name+"; set it again: rimokon tv off --in 45m")
	}
}

// checkAgent is checkOwnUnits for a Mac, where the weekly renewal is a launch agent that the person put there.
func checkAgent(r *Report) {
	const old, now = "tv.beam.devmode-renew", "io.github.eyadsibai.rimokon.devmode-renew"
	home, _ := os.UserHomeDir()
	path := filepath.Join(home, "Library", "LaunchAgents", old+".plist")
	if _, err := os.Lstat(path); err != nil {
		return
	}
	path = textfmt.ShellQuote(path)
	r.add(oldNames, Warn, old, "the launch agent is called "+now+" now", "launchctl unload "+path+"; rm "+path+"; then put the new one there, as "+
		"https://github.com/eyadsibai/rimokon/blob/main/docs/wireless-screen.md#keeping-lg-developer-mode-alive says")
}

// checkWidget is about the bar's widget that v0.12.0 and older had.
func checkWidget(r *Report) {
	const old = "eyad.beam"
	home, _ := os.UserHomeDir()
	if _, err := os.Lstat(filepath.Join(home, ".config", "omarchy", "plugins", old)); err == nil {
		r.add(oldNames, Warn, old, "the Omarchy bar's widget is called "+omarchy.ID+" now",
			"omarchy plugin remove "+old+"; rimokon omarchy install widget")
	}
}

// checkNames is about the folders and variables.
func checkNames(r *Report) {
	for _, old := range config.OldFolders() {
		status := Warn
		if old.Stops {
			status = Fail
		}
		r.add(oldNames, status, old.Title, old.Detail, old.Fix)
	}
	if left := config.OldVariables(); left != nil {
		r.add(oldNames, Fail, "environment", left.What, left.Do)
	}
}
