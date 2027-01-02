package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/omarchy"
)

// ownCommand is "help" or "menu" for the commands that need no TV of Go's, after the settings are
// read: rimokon help (rimokon alone, -h, --help too) and rimokon menu; "" for any other.
func ownCommand(words []string) string {
	if len(words) == 0 {
		return "help"
	}
	switch words[0] {
	case "", "-h", "--help", "help":
		return "help"
	case "menu":
		return "menu"
	}
	return ""
}

// The Omarchy menu: rimokon menu [install|remove|print] puts the TV's rows into the menu's
// extensions file (or takes them out), between two markers, before the file's last line
// that ends with a closing brace; print says them.
const (
	menuBegin = "  // >>> rimokon — managed by `rimokon menu`, do not edit between the markers"
	menuEnd   = "  // <<< rimokon"
	// What v0.13 wrote: its rows run the command by its old name, so they'd do nothing any more
	oldMenuBegin = "// >>> beam-tv"
	oldMenuEnd   = "// <<< beam-tv"
)

// menuRow is one of the menu's entries; the fields left "" aren't in its JSON.
type menuRow struct{ key, icon, label, description, when, checked, action string }

func menuRows() []menuRow {
	const term = "omarchy-launch-floating-terminal-with-presentation"
	quiet := func(cmd string) string { // a command that says only how it failed, in a notification
		return `out=$(` + cmd + ` 2>&1) || omarchy-notification-send -g 󰔂 -u critical Rimokon "$(sed '$!d; s/^rimokon: //' <<<"$out")"`
	}
	return []menuRow{
		{key: "tv", icon: "󰔂", label: "TV", description: "Living-room TV, casting and the TV as a screen",
			when: "command -v rimokon >/dev/null"},
		{key: "tv.remote", icon: "󰑔", label: "Remote", when: "rimokon remote --window --check", action: quiet("rimokon remote --window")},
		{key: "tv.cast", icon: "󰐊", label: "Cast a Video", when: "rimokon cast --window --check", action: quiet("rimokon cast --window")},
		{key: "tv.on", icon: "󰐥", label: "Turn TV On", action: quiet("rimokon tv on")},
		{key: "tv.off", icon: "󰤂", label: "Turn TV Off", action: quiet("rimokon tv off")},
		{key: "tv.screen", icon: "󰍹", label: "TV as a Screen", when: "command -v sunshine >/dev/null"},
		{key: "tv.screen.extend", icon: "󰍹", label: "Extend to the TV", description: "The TV becomes an extra monitor",
			checked: "rimokon screen status --active=extend", action: quiet("rimokon screen extend")},
		{key: "tv.screen.mirror", icon: "󰍺", label: "Mirror to the TV", description: "The TV shows this screen",
			checked: "rimokon screen status --active=mirror", action: quiet("rimokon screen mirror")},
		{key: "tv.screen.off", icon: "󰶐", label: "Stop", when: "rimokon screen status --active",
			action: quiet("rimokon screen off")},
		{key: "tv.setup", icon: "󰐲", label: "Set Up a TV", description: "Look for TVs on this network and pair one",
			action: term + " rimokon setup"},
		{key: "tv.devmode", icon: "󰅩", label: "LG Developer Mode", description: "Hours left before sideloaded apps stop",
			when:   `compgen -G "${XDG_CONFIG_HOME:-$HOME/.config}/rimokon/keys/*.lg-devmode-token" >/dev/null`,
			action: term + " rimokon devmode status"},
		{key: "tv.firewall", icon: "󰒃", label: "Let the TV Through the Firewall",
			description: "Casting needs the TV to reach this machine", when: "systemctl is-active -q ufw",
			action: term + " rimokon firewall"},
	}
}

// menuLines are the rows as the menu file has them: `  "key": {...},`, as jq's tojson wrote them.
func menuLines() []string {
	var lines []string
	for _, r := range menuRows() {
		var fields []string
		for _, f := range [][2]string{{"icon", r.icon}, {"label", r.label}, {"description", r.description},
			{"when", r.when}, {"checked", r.checked}, {"action", r.action}} {
			if f[1] != "" {
				fields = append(fields, quoted(f[0])+":"+quoted(f[1]))
			}
		}
		lines = append(lines, "  "+quoted(r.key)+": {"+strings.Join(fields, ",")+"},")
	}
	return lines
}

// quoted is s as jq's tojson writes a string (jq.go)
func quoted(s string) string {
	var b strings.Builder
	jqString(&b, s)
	return b.String()
}

func menuFile() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "omarchy", "extensions", "omarchy-menu.jsonc")
}

// menu is rimokon menu [install|remove|print]: what follows the action is never looked at.
func (b *rimokon) menu(args []string) int {
	action := "install" // also for an empty word, as bash's ${1:-install}
	if len(args) > 0 && args[0] != "" {
		action = args[0]
	}
	if len(args) > 1 {
		return b.die("usage: rimokon menu [install|remove]")
	}
	if action == "print" {
		fmt.Fprintln(b.stdout, strings.Join(menuLines(), "\n"))
		return 0
	}
	if action != "install" && action != "remove" {
		return b.die("usage: rimokon menu [install|remove]")
	}
	file := menuFile()
	if action == "remove" {
		text, err := os.ReadFile(file)
		if err != nil || !hasMenu(string(text)) {
			fmt.Fprintln(b.stdout, "the Omarchy menu has no TV entries")
			return 0
		}
	}
	if _, err := os.Stat(file); err == nil {
		if target, err := filepath.EvalSymlinks(file); err == nil && syscall.Access(target, 2) != nil { // (W_OK)
			return b.die(file + " isn't writable (managed by another tool?); add the rows from: rimokon menu print")
		}
	}
	if err := writeMenu(file, action == "install"); err != nil {
		var said menuRefused
		if errors.As(err, &said) {
			return b.die(file + string(said))
		}
		return b.die(err.Error())
	}
	if action == "install" {
		fmt.Fprintln(b.stdout, "added a TV submenu to the Omarchy menu")
	} else {
		fmt.Fprintln(b.stdout, "removed the TV entries from the Omarchy menu")
	}
	return 0
}

// menuRefused is what's wrong with the menu file, said after its name.
type menuRefused string

func (m menuRefused) Error() string { return string(m) }

// endsWithBrace is a line that ends with a closing brace (and blanks after it).
var endsWithBrace = lazy.Pattern(`}[ \t\v\f\r]*$`)

// writeMenu writes the menu file without the TV's rows, and with them before its last line
// that ends with a brace when install. A link stays one: what it points at is written, in one
// step, with its mode kept.
func writeMenu(file string, install bool) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		return err
	}
	if st, err := os.Stat(file); err != nil || st.Size() == 0 {
		if err := os.WriteFile(file, []byte("{\n}\n"), 0o666); err != nil {
			return err
		}
	}
	text, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	lines, err := strippedMenu(string(text))
	if err != nil {
		return err
	}
	last := -1
	for i, l := range lines {
		if endsWithBrace.MatchString(l) {
			last = i
		}
	}
	if last < 0 {
		return menuRefused(" doesn't end with a closing } — fix it, then try again")
	}
	out := append([]string{}, lines[:last]...)
	if install {
		out = append(append(append(out, menuBegin), menuLines()...), menuEnd)
	}
	out = append(out, lines[last:]...)
	return omarchy.Replace(file, strings.Join(out, "\n")+"\n")
}

// menuState is how the TV's rows are in the menu file: "" when there are none, "there", or "old"
// when they aren't the rows this version of Rimokon writes.
func menuState(file string) string {
	text, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	if strings.Contains(string(text), "\n"+menuBegin+"\n"+strings.Join(menuLines(), "\n")+"\n"+menuEnd+"\n") {
		return "there"
	}
	if hasMenu(string(text)) {
		return "old"
	}
	return ""
}

// menuClosing returns the closing marker for a block opened on this line.
// Text inside a label or action belongs to the user.
func menuClosing(line string) string {
	switch {
	case line == strings.TrimSpace(menuBegin):
		return strings.TrimSpace(menuEnd)
	case line == oldMenuBegin || strings.HasPrefix(line, oldMenuBegin+" — managed by "):
		return oldMenuEnd
	}
	return ""
}

func hasMenu(text string) bool {
	for line := range strings.Lines(text) {
		if menuClosing(strings.TrimSpace(line)) != "" {
			return true
		}
	}
	return false
}

// Remove only whole blocks. An unmatched marker could cost the user the rest of the menu.
func strippedMenu(text string) ([]string, error) {
	var kept []string
	var end string
	const broken = menuRefused(" has mismatched TV menu markers. Fix them, then try again")
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		marker := strings.TrimSpace(line)
		if closing := menuClosing(marker); closing != "" {
			if end != "" {
				return nil, broken
			}
			end = closing
		} else if marker == strings.TrimSpace(menuEnd) || marker == oldMenuEnd {
			if end != marker {
				return nil, broken
			}
			end = ""
		} else if end == "" {
			kept = append(kept, line)
		}
	}
	if end != "" {
		return nil, broken
	}
	for len(kept) > 0 && kept[len(kept)-1] == "" {
		kept = kept[:len(kept)-1]
	}
	return kept, nil
}
