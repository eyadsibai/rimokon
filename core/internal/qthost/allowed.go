package qthost

import (
	"fmt"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// commands are rimokon's own that the windows have run. The rest change the setup, or are for a terminal. A window that
// gets a button for another one needs its word here (cli's TestTheWindowsMayRunTheirCommands reads them).
var commands = []string{"apps", "cast", "library", "log", "move", "mute", "palette", "show", "sonos", "speaker", "status", "tv",
	"unmute", "vol", "youtube"}

// Allowed says whether the windows may have rimokon run this command.
func Allowed(command string) bool { return slices.Contains(commands, command) }

// variables are how those end that the windows set for a command: whether the TV may ask to be paired, and how long ago
// the button was pressed.
var variables = []string{"_NO_PAIRING", "_PRESS"}

// MaySet says whether the windows may set this variable for a command.
func MaySet(name string) bool {
	return slices.ContainsFunc(variables, func(end string) bool { return strings.HasSuffix(name, end) })
}

// desktopCommands are the questions the windows ask the desktop itself, by how their command line starts.
var desktopCommands = [][]string{
	{"zenity", "--file-selection"}, // GTK's file chooser
	{"hyprctl", "-j", "--batch", "getoption decoration:rounding ; getoption animations:enabled"},
}

// command is argv, ready to start, if the windows may have it run. It's found on the PATH, where the launcher puts the
// programs of the installation that opened the window first.
func (b *bridge) command(argv []string, extra map[string]string) (*exec.Cmd, error) {
	if !b.allowed(argv) {
		return nil, fmt.Errorf("the windows may not run %s", first(argv)) // not its arguments, which may hold what was typed
	}
	path, err := exec.LookPath(argv[0])
	if err != nil {
		return nil, fmt.Errorf("Process failed to start, likely because the binary could not be found: %s", first(argv)) // Quickshell's words
	}
	cmd := exec.Command(path, argv[1:]...)
	cmd.Args[0] = argv[0]
	cmd.Env = slices.Clone(b.env)
	for _, name := range slices.Sorted(maps.Keys(extra)) {
		if !MaySet(name) {
			return nil, fmt.Errorf("the windows may not set %s", name)
		}
		cmd.Env = append(cmd.Env, name+"="+extra[name])
	}
	return cmd, nil
}

func first(argv []string) string {
	if len(argv) == 0 {
		return "nothing"
	}
	return filepath.Base(argv[0])
}

func (b *bridge) allowed(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	switch argv[0] {
	case "cast":
		return true
	case "rimokon", "beam":
		word := commandWord(argv[1:])
		return Allowed(word) || b.isScene(word)
	case "sh": // a script of the app's own, by its file
		return len(argv) > 1 && filepath.Dir(argv[1]) == b.app && filepath.Ext(argv[1]) == ".sh"
	}
	return slices.ContainsFunc(desktopCommands, func(c []string) bool { return len(argv) >= len(c) && slices.Equal(argv[:len(c)], c) })
}

// commandWord is the command that rimokon's arguments have after the TV and the speaker they name.
func commandWord(args []string) string {
	for len(args) > 2 && (args[0] == "-t" || args[0] == "-s") {
		args = args[2:]
	}
	if len(args) == 0 {
		return ""
	}
	return args[0]
}
