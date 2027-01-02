//go:build linux || darwin

package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// panelLook is what the panel shows, when it's open: its texts, its buttons by their words and its
// switches. Said is what the last of its shortcuts answered.
type panelLook struct {
	Open           bool
	Texts, Buttons []string
	Switches       int
	Said           string
}

func (l panelLook) has(words ...string) bool {
	return !slices.ContainsFunc(words, func(w string) bool { return !slices.Contains(l.Texts, w) && !slices.Contains(l.Buttons, w) })
}

// usePanel opens the bar's real panel, with Omarchy's own controls and a stand-in for rimokon, and
// presses these buttons in turn, each once it's there. "wheel N" is N on the bar's icon, once per
// number after it, and "middle" a middle click there. "once X" is a press of the row X, and "twice X"
// two quick ones. "call X" is the shortcut X, as Omarchy's shell calls it for a key. "see X" waits until
// X is said, "idle" until nothing that the widget started runs, and from "hurry" on every slow timer
// goes off at once. With a status "-not-yet" there's no rimokon until the terminal that the panel opens
// has run. With "-window" the remote's window can't open the first time that's checked, for this reason.
// With "-opens" it can't any more the first time that it should, and with "-dies" it doesn't come up
// that first time, for this reason, though nothing is found wrong.
// It's how the panel looks before each and at the end, when it shows last, and what the stand-in was
// asked, with the lines that it was given for the log. Only the panel's window is another: Omarchy's
// needs a desktop to be a layer of. None of this computer's own programs are in reach but a few tools,
// so never its own rimokon.
func usePanel(t *testing.T, statuses map[string]string, presses []string, last string) (looks []panelLook, calls string) {
	t.Helper()
	qs, home := widgetHome(t)
	program := "fake/rimokon"
	for name, status := range statuses {
		if name == "-not-yet" {
			program = "fake/not-yet"
		}
		write(t, filepath.Join(home, "status"+name), status, 0o600)
	}
	write(t, filepath.Join(home, "fake/omarchy-launch-floating-terminal-with-presentation"), `#!/bin/sh
printf '%s\n' "terminal: $*" >> "$HOME/calls"
[ ! -e "$HOME/fake/not-yet" ] || mv "$HOME/fake/not-yet" "$HOME/fake/rimokon"
`, 0o700)
	write(t, filepath.Join(home, program), `#!/bin/sh
printf '%s\n' "$*" >> "$HOME/calls"
case "$*" in
  "remote --window --check") if [ -e "$HOME/status-window" ]; then mv "$HOME/status-window" "$HOME/said"; cat "$HOME/said" >&2; exit 4; fi ;;
  *"remote --window") if [ -e "$HOME/status-opens" ]; then mv "$HOME/status-opens" "$HOME/status-window"; echo "rimokon: Quickshell is gone" >&2; exit 4; fi
    if [ -e "$HOME/status-dies" ]; then mv "$HOME/status-dies" "$HOME/said"; cat "$HOME/said" >&2; exit 1; fi ;;
  *"status --json") on=${2#=}; if [ "$1" = -s ]; then cat "$HOME/status-$on"
    elif [ "$1" = -t ] && [ -e "$HOME/status-tv-$on" ]; then sleep 1; cat "$HOME/status-tv-$on"; else cat "$HOME/status"; fi ;;
  *" show "*) sleep 0.5; echo "Netflix opens. Choose family night there." ;;
  *vol*|*mute*)
    if [ -e "$HOME/status-refused" ]; then cat "$HOME/status-refused" >&2; exit 1; fi
    if [ -e "$HOME/status-after" ]; then sleep 0.3; for f in "$HOME"/status "$HOME"/status-kitchen; do cat "$HOME/status-after" > "$f"; done; fi ;;
  log*) line=$(cat); printf '%s\n' "logged: $line" >> "$HOME/calls" ;;
esac
`, 0o700)
	want, err := json.Marshal(append(slices.Clone(presses), last))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, "shell/shell.qml"), `import QtQuick
import Quickshell
import "Plugin" as Plugin
ShellRoot {
  FloatingWindow {
    id: win
    implicitWidth: 420
    implicitHeight: 700
    color: "#202020"
    Plugin.Panel { id: panel; width: 40; height: 40; Component.onCompleted: open() }
  }
  property var wanted: `+string(want)+`
  property var said: ""
  function shortcut(words) {
    let shell = Array.from(panel.data).find(it => it.target === "eyad.rimokon")
    said = shell[words[0]](...words.slice(1).map(word => /^(\d+|true|false)$/.test(word) ? JSON.parse(word) : word))
  }
  function shown() {
    let all = [], add = function(item) {
      if (!item.visible) return
      all.push(item)
      for (let i = 0; i < item.children.length; i++) add(item.children[i])
    }
    add(win.contentItem)
    return all
  }
  // What isn't drawn but runs in the widget: its timers and processes
  function busy(item) {
    let found = []
    for (let i = 0; i < item.data.length; i++) {
      let it = item.data[i]
      if (it.data !== undefined) found = found.concat(busy(it))
      else if (it.running === true) found.push(it)
    }
    return found
  }
  Timer {
    id: hurry
    interval: 300; repeat: true
    onTriggered: busy(panel).filter(it => it.triggered !== undefined && it.interval >= 10000).forEach(slow => slow.triggered())
  }
  Timer {
    interval: 50; repeat: true; running: true
    onTriggered: {
      let all = shown(), buttons = all.filter(item => item.iconText !== undefined && item.text !== undefined)
      let look = { Open: panel.opened, Texts: all.filter(item => typeof item.text === "string" && item.font !== undefined).map(item => item.text),
                   Buttons: buttons.map(item => item.text), Switches: all.filter(item => item.toggled !== undefined && item.checked !== undefined).length,
                   Said: String(said || "") }
      let next = wanted[0], word = next.split(" ")[0], rest = next.slice(word.length + 1)
      let icon = all.find(item => item.wheelMoved !== undefined && item.iconComponent !== undefined)
      let row = all.find(item => item.activated !== undefined && item.label === rest)
      let button = buttons.find(item => item.text === next)
      let press = wanted.length === 1 ? look.Texts.indexOf(next) >= 0 && (() => Qt.quit())
        : word === "wheel" ? icon && (() => rest.split(" ").forEach(delta => icon.wheelMoved(Number(delta))))
        : word === "middle" ? icon && (() => icon.pressed(Qt.MiddleButton))
        : word === "once" ? row && (() => row.activated())
        : word === "twice" ? row && (() => { row.activated(); row.activated() })
        : word === "call" ? () => shortcut(rest.split(" "))
        : word === "see" ? look.Texts.indexOf(rest) >= 0 && (() => {})
        : word === "idle" ? !busy(panel).some(it => it.command !== undefined) && (() => {})
        : word === "hurry" ? () => hurry.start()
        : button && (() => button.clicked())
      if (!press) return
      console.log("LOOK " + JSON.stringify(look))
      wanted = wanted.slice(1)
      press()
    }
  }
}
`, 0o600)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, qs, "-p", filepath.Join(home, "shell"))
	cmd.Env = append(privateEnv(home, filepath.Join(home, "fake")+":"+filepath.Join(home, "tools")), "QT_QPA_PLATFORM=offscreen", "LANG=C.UTF-8")
	cmd.Dir = home
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	for _, line := range strings.Split(out.String(), "\n") {
		if _, text, ok := strings.Cut(line, "LOOK "); ok {
			var l panelLook
			if err := json.Unmarshal([]byte(strings.TrimSuffix(text, "\x1b[0m")), &l); err != nil {
				t.Fatalf("%v: %q", err, text)
			}
			looks = append(looks, l)
		}
		if strings.Contains(line, "Error") || strings.Contains(line, "non-existent") {
			t.Error(line)
		}
	}
	if err != nil || len(looks) != len(presses)+1 {
		t.Fatalf("Quickshell: %v, after %d of %q:\n%s", err, len(looks), append(slices.Clone(presses), last), out.String())
	}
	// A terminal is opened for good: it may run a moment after the panel is gone
	terminal := slices.Contains(presses, "call setup") || slices.Contains(presses, "call install")
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		log, err := os.ReadFile(filepath.Join(home, "calls"))
		if err != nil {
			t.Fatal(err)
		}
		if !terminal || strings.Contains(string(log), "terminal: ") || time.Now().After(end) {
			return looks, string(log)
		}
	}
}

const (
	panelKitchen = `"speaker":{"id":"kitchen","kind":"sonos","host":"k","reachable":true,"volume":25,"playback":"PLAYING","can_play_pause":true}`
	panelOffice  = `"speaker":{"id":"office","kind":"heos","host":"o","reachable":false,"volume":null,"playback":"","can_play_pause":false}`
	panelRest    = `"speakers":[{"id":"kitchen","kind":"sonos","host":"k"},{"id":"office","kind":"heos","host":"o"}],"setup":{"configured":true}`
	panelNoTV    = `"tv":{"id":"","reachable":false},"tvs":[],`
	panelTV      = `"tv":{"id":"den","backend":"lg","reachable":true,"on":true,"volume":12},"tvs":[{"id":"den","kind":"lg","host":"d","default":true}],`
)

func TestPanelShowsSoundShareWithoutGuessingAConnection(t *testing.T) {
	tv := strings.Replace(panelTV, `"volume":12`, `"volume":12,"app":"com.webos.app.btspeakerapp","app_builtin":"soundShare"`, 1)
	looks, _ := usePanel(t, map[string]string{"": "{" + tv + `"speaker":{},` + panelRest + "}"}, nil, "TV ON · SOUND SHARE (BLUETOOTH SPEAKER)")
	if !looks[0].has("TV ON · SOUND SHARE (BLUETOOTH SPEAKER)") {
		t.Fatalf("foreground label: %v", looks[0].Texts)
	}
}

func TestPanelInAHomeWithOnlySpeakers(t *testing.T) {
	looks, calls := usePanel(t, map[string]string{
		"": "{" + panelNoTV + panelKitchen + "," + panelRest + "}", "-kitchen": "{" + panelNoTV + panelKitchen + "," + panelRest + "}",
		"-office": "{" + panelNoTV + panelOffice + "," + panelRest + "}",
	}, []string{"Pause", "office"}, "NOT ANSWERING")
	for i, l := range looks {
		if l.Switches != 0 || !l.has("Remote (Enter)", "Speaker controls", "kitchen", "office") {
			t.Errorf("look %d: %+v", i, l)
		}
	}
	if !looks[0].has("SPEAKER", "SONOS · PLAYING") || looks[0].has("Play") {
		t.Errorf("a Sonos that plays: %+v", looks[0])
	}
	if l := looks[2]; l.has("Play") || l.has("Pause") || !l.has("HEOS") {
		t.Errorf("a HEOS that doesn't answer: %+v", l)
	}
	contains(t, calls, "-s =kitchen sonos pause\n", "-s =office status --json\n")
	excludes(t, calls, "-t ", " tv ", "screen")
}

func TestPanelPicksASpeakerBesideATV(t *testing.T) {
	looks, calls := usePanel(t, map[string]string{
		"": "{" + panelTV + `"speaker":{},` + panelRest + "}", "-kitchen": "{" + panelTV + panelKitchen + "," + panelRest + "}",
	}, []string{"kitchen", "Pause", "den"}, "TV ON")
	tv := func(l panelLook) bool { return l.Switches > 0 && l.has("Touchpad, keys, typing, casting") }
	if !tv(looks[0]) || tv(looks[1]) || looks[1].Switches != 0 || !looks[1].has("SPEAKER", "Speaker controls") || !tv(looks[3]) {
		t.Errorf("the TV, the speaker and the TV again: %+v", looks)
	}
	contains(t, calls, "-s =kitchen status --json\n", "-s =kitchen sonos pause\n")
	excludes(t, calls, "vol ", "mute", " tv ")
}

// omarchyShell is where Quickshell and Omarchy are, with what's in its shell's Ui folder. Without
// them the test is skipped, so one that keeps a record asks before its first subtest.
func omarchyShell(t *testing.T) (qs, omarchy string, ui []os.DirEntry) {
	t.Helper()
	qs, err := exec.LookPath("qs")
	omarchy = os.Getenv("OMARCHY_PATH")
	if omarchy == "" {
		omarchy = "/usr/share/omarchy"
	}
	ui, uiErr := os.ReadDir(filepath.Join(omarchy, "shell", "Ui"))
	needQML(t, err == nil && uiErr == nil, "needs Quickshell and Omarchy's shell")
	return qs, omarchy, ui
}
