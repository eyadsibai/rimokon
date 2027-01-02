//go:build linux || darwin

package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// panelLook is what the open panel shows: its texts, its buttons by their words (the tooltip of one with
// only a picture), its switches, and where its sliders stand.
type panelLook struct {
	Texts, Buttons []string
	Chosen         []string // the buttons that stand out as chosen
	Switches       int
	Sliders        []float64
}

func (l panelLook) has(words ...string) bool {
	return !slices.ContainsFunc(words, func(w string) bool { return !slices.Contains(l.Texts, w) && !slices.Contains(l.Buttons, w) })
}

// usePanel opens the bar's real panel, with Omarchy's own controls and a stand-in for rimokon, and
// presses these buttons in turn, each once it's there. "wheel N" is N on the bar's icon, once per
// number after it, and "middle" a middle click there. "once X" is a press of the row X, and "twice X"
// two quick ones. "see X" waits until X is said, "idle" until nothing that the widget started runs,
// and from "hurry" on every slow timer goes off at once. With a status "-not-yet" there's no rimokon
// until the terminal that the panel opens has run, and with "-window" the remote's window can't open
// the first time that's checked, for this reason.
// It's how the panel looks before each and at the end, when it shows last, and what the stand-in was
// asked. Only the panel's window is another: Omarchy's needs a desktop to be a layer of. None of this
// computer's own programs are in reach but a few tools, so never its own rimokon.
func usePanel(t *testing.T, statuses map[string]string, presses []string, last string) (looks []panelLook, calls string) {
	t.Helper()
	qs, omarchy, entries := omarchyShell(t)
	ui := filepath.Join(omarchy, "shell", "Ui")
	home := contract.New(t).Dir
	link := func(from, to string) {
		t.Helper()
		if err := os.Symlink(from, to); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"shell/Ui", "fake", "tools"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link(filepath.Join(omarchy, "shell", "Commons"), filepath.Join(home, "shell/Commons"))
	link(pluginPath(), filepath.Join(home, "shell/Plugin"))
	for _, entry := range entries {
		if entry.Name() != "KeyboardPanel.qml" {
			link(filepath.Join(ui, entry.Name()), filepath.Join(home, "shell/Ui", entry.Name()))
		}
	}
	write(t, filepath.Join(home, "shell/Ui/KeyboardPanel.qml"), `import QtQuick
Item {
  property var anchorItem; property var bar; property var owner; property var focusTarget
  property bool open: false
  property real contentWidth: 0
  property real contentHeight: 0
  function fittedContentWidth(w) { return w }
  function fittedContentHeight(h, most) { return h }
  y: 40; width: contentWidth; height: contentHeight
}
`, 0o600)
	for _, tool := range []string{"sh", "cat", "sleep", "stat", "readlink", "mv"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Fatal(err)
		}
		link(path, filepath.Join(home, "tools", tool))
	}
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
  *"status --json") on=${2#=}; if [ "$1" = -s ]; then cat "$HOME/status-$on"
    elif [ "$1" = -t ] && [ -e "$HOME/status-tv-$on" ]; then sleep 1; cat "$HOME/status-tv-$on"; else cat "$HOME/status"; fi ;;
  *" show "*) sleep 0.5 ;;
  *" speaker group --json") cat "$HOME/status-group$(cat "$HOME/changes" 2>/dev/null)" ;;
  *" speaker join "*|*" speaker leave") sleep 0.3; printf x >> "$HOME/changes"
    if [ -e "$HOME/status-says" ]; then cat "$HOME/status-says" >&2; exit 1; fi ;;
  *vol*|*mute*)
    if [ -e "$HOME/status-refused" ]; then cat "$HOME/status-refused" >&2; exit 1; fi
    if [ -e "$HOME/status-after" ]; then sleep 0.3; for f in "$HOME"/status "$HOME"/status-kitchen; do cat "$HOME/status-after" > "$f"; done; fi ;;
  log*) cat >/dev/null ;;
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
      let all = shown(), named = item => item.text || item.tooltipText
      let buttons = all.filter(item => item.iconText !== undefined && item.clicked !== undefined && named(item))
      let look = { Texts: all.filter(item => typeof item.text === "string" && item.font !== undefined).map(item => item.text),
                   Buttons: buttons.map(named), Chosen: buttons.filter(item => item.selected).map(named),
                   Sliders: all.filter(item => item.maximum !== undefined && item.step !== undefined).map(item => item.value),
                   Switches: all.filter(item => item.toggled !== undefined && item.checked !== undefined).length }
      let next = wanted[0], word = next.split(" ")[0], rest = next.slice(word.length + 1)
      let icon = all.find(item => item.wheelMoved !== undefined && item.iconComponent !== undefined)
      let row = all.find(item => item.activated !== undefined && item.label === rest)
      let button = buttons.find(item => named(item) === next && item.enabled)
      let press = wanted.length === 1 ? look.Texts.indexOf(next) >= 0 && (() => Qt.quit())
        : word === "wheel" ? icon && (() => rest.split(" ").forEach(delta => icon.wheelMoved(Number(delta))))
        : word === "middle" ? icon && (() => icon.pressed(Qt.MiddleButton))
        : word === "once" ? row && (() => row.activated())
        : word === "twice" ? row && (() => { row.activated(); row.activated() })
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
		if strings.Contains(line, "eyad.rimokon") && (strings.Contains(line, "Error") || strings.Contains(line, "non-existent")) {
			t.Error(line)
		}
	}
	if err != nil || len(looks) != len(presses)+1 {
		t.Fatalf("Quickshell: %v, after %d of %q:\n%s", err, len(looks), append(slices.Clone(presses), last), out.String())
	}
	log, err := os.ReadFile(filepath.Join(home, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	return looks, string(log)
}

const (
	panelKitchen = `"speaker":{"id":"kitchen","kind":"sonos","kind_name":"Sonos","host":"k","reachable":true,"volume":25,"can_level":true,"playback":"PLAYING","can_play_pause":true}`
	panelOffice  = `"speaker":{"id":"office","kind":"heos","kind_name":"HEOS","host":"o","reachable":false,"volume":null,"can_level":true,"playback":"","can_play_pause":false}`
	panelRest    = `"speakers":[{"id":"kitchen","kind":"sonos","kind_name":"Sonos","host":"k"},{"id":"office","kind":"heos","kind_name":"HEOS","host":"o"}],"setup":{"configured":true}`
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
	if !looks[0].has("SPEAKER", "SONOS · PLAYING") || !slices.Equal(looks[0].Sliders, []float64{25}) || looks[0].has("Play") {
		t.Errorf("a Sonos that plays: %+v", looks[0])
	}
	if l := looks[2]; l.has("Play") || l.has("Pause") || !l.has("HEOS") {
		t.Errorf("a HEOS that doesn't answer: %+v", l)
	}
	contains(t, calls, "-s =kitchen sonos pause\n", "-s =office status --json\n")
	excludes(t, calls, "-t ", " tv ", "screen")
}

// A speaker that others could play along with has a button for who does, and they join and leave there (#264).
func TestPanelGroupsSpeakers(t *testing.T) {
	group := func(others string, mates ...string) string {
		var rows []string
		for _, m := range mates {
			name, is, _ := strings.Cut(m, " ")
			rows = append(rows, fmt.Sprintf(`{"id":%q,"with":%t,"can_join":%t}`, name, is == "along", is != "off"))
		}
		return `{"speaker":"kitchen","kind":"sonos","speakers":[` + strings.Join(rows, ",") + `],"others":[` + others + `]}`
	}
	home := "{" + panelNoTV + strings.Replace(panelKitchen, `"can_level":true`, `"can_level":true,"can_group":true`, 1) + "," + panelRest + "}"
	statuses := map[string]string{"": home, "-kitchen": home, "-group": group("", "den along", "guest_room apart", "attic off"),
		"-groupx": group(`"Bath","Hall"`, "den along", "guest_room along"), "-groupxx": group("", "den off")}
	const leave, others = "Take kitchen out of the group", "Also playing along: Bath, Hall"
	looks, calls := usePanel(t, statuses, []string{"Group", "guest room", leave}, "No other speaker is there to play along")
	if l := looks[0]; l.has("Play along with kitchen") || l.has("den") || slices.Contains(l.Chosen, "Group") {
		t.Errorf("nobody asked, and it shows the group: %+v", l)
	}
	if l := looks[1]; !l.has("Play along with kitchen", "den", "guest room", leave) || l.has("attic") || l.has(others) ||
		!slices.Equal(l.Chosen, []string{"kitchen", "Group", "den"}) {
		t.Errorf("den plays along: %+v", l)
	}
	if l := looks[2]; !l.has(others) || !slices.Equal(l.Chosen, []string{"kitchen", "Group", "den", "guest room"}) {
		t.Errorf("both play along: %+v", l)
	}
	if l := looks[3]; l.has("den") || slices.Contains(l.Chosen, "Group") {
		t.Errorf("nobody's there, and it shows a group: %+v", l)
	}
	const ask = "-s =kitchen speaker group --json\n"
	asked := func(calls, want string) {
		t.Helper()
		var got string
		for _, call := range strings.SplitAfter(calls, "\n") {
			if strings.Contains(call, " speaker ") {
				got += call
			}
		}
		if got != want {
			t.Errorf("it asked %q, want %q", got, want)
		}
	}
	asked(calls, ask+"-s =guest_room speaker join =kitchen\n"+ask+"-s =kitchen speaker leave\n"+ask)

	// One that fails has its own words shown, with what the speakers say of it after that
	const refusal = "rimokon: den said yes, and it's still in the group"
	statuses["-says"] = refusal + "\n"
	if looks, calls = usePanel(t, statuses, []string{"Group", "den"}, others); !looks[2].has(refusal, "den", "guest room", leave) {
		t.Errorf("den didn't leave: %+v", looks[2])
	}
	asked(calls, ask+"-s =den speaker leave\n"+ask)

	// A kind that takes no playback has the button too
	quiet := strings.Replace(home, `"can_play_pause":true`, `"can_play_pause":false`, 1)
	looks, _ = usePanel(t, map[string]string{"": quiet, "-kitchen": quiet, "-group": statuses["-group"]}, []string{"Group"}, leave)
	if looks[0].has("Pause") || looks[0].has("Play") || !slices.Contains(looks[1].Chosen, "Group") {
		t.Errorf("a speaker without playback, and its group: %+v", looks)
	}
	statuses[""], statuses["-kitchen"] = strings.Replace(home, `"can_group":true`, `"can_group":false`, 1), strings.Replace(home, `"can_group":true,`, "", 1)
	if looks, _ = usePanel(t, statuses, []string{"kitchen"}, "SPEAKER"); looks[0].has("Group") || looks[1].has("Group") {
		t.Errorf("there's no other speaker to play along, and a Group button: %+v", looks)
	}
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

// A receiver goes by its own name, with the level that it says: in dB, which no slider can set, so it has a
// button for each way. What doesn't say its level shows none, and never 0.
func TestPanelOfAReceiver(t *testing.T) {
	receiver := func(db, minimum string) string {
		return `"speaker":{"id":"hall","kind":"denon-avr","kind_name":"Denon/Marantz","host":"h","reachable":true,"volume":null,"can_level":false,` +
			`"volume_db":` + db + `,"volume_minimum":` + minimum + `,"playback":"","can_play_pause":false},`
	}
	home := func(tv, speaker string) string { return "{" + tv + speaker + panelRest + "}" }
	looks, calls := usePanel(t, map[string]string{"": home(panelTV, receiver("-34.5", "false")), "-after": home(panelTV, receiver("-34", "false"))},
		[]string{"Volume up"}, "-34.0 dB")
	if l := looks[0]; !l.has("DENON/MARANTZ", "-34.5 dB", "Volume down", "Mute (m)") || l.has("0") || len(l.Sliders) != 0 {
		t.Errorf("a receiver at -34.5 dB: %+v", l)
	}
	contains(t, calls, "-t =den vol up\n")
	for _, c := range []struct{ name, status, level string }{
		{"at its lowest", home(panelTV, receiver("null", "true")), "Min"},
		{"a receiver that doesn't say", home(panelTV, receiver("null", "false")), "—"},
		{"a TV that doesn't say", home(strings.Replace(panelTV, `"volume":12`, `"volume":null,"can_level":true`, 1), ""), "—"},
	} {
		looks, _ := usePanel(t, map[string]string{"": c.status}, nil, "TV ON")
		if l := looks[0]; !l.has(c.level) || l.has("0") {
			t.Errorf("%s: %+v, want %s", c.name, l, c.level)
		}
	}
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
