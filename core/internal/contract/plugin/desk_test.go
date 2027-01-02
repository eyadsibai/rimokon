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

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// panelLook is what's on the bar and in the panel under it.
type panelLook struct {
	Open bool   // the panel
	Icon string // the glyph on the bar
	Lit  bool   // it isn't dimmed
	Tip  string // what it says under the mouse
	// The words in the panel, and those that don't fit their place
	Texts, Cut []string
	// What can be pressed, and what shows but can't be pressed now
	Stops, Off []string
	At         string             // what the highlight is on
	Walked     []string           // after "walk": what the arrow keys got to, in turn
	Said       string             // after "call": the answer
	Faint      []string           // the words that are hard to read on what's behind them, and the highlight if it's hard to see
	Ragged     []string           // the words that don't begin on the side that's read first, or aren't read in their order
	Starts     map[string]float64 // how far each word begins from the side that's read first
	RTL        bool               // the shell is in a language that's read from the right
	Over       []string           // the words that lie over something else that can be pressed, or outside the panel
	Awake      bool               // the computer is kept from going idle
	Alarming   []string           // the words in the colour of what went wrong
}

func (l panelLook) has(words ...string) bool {
	return !slices.ContainsFunc(words, func(w string) bool { return !slices.Contains(l.Texts, w) })
}

func (l panelLook) can(stops ...string) bool {
	return !slices.ContainsFunc(stops, func(s string) bool { return !slices.Contains(l.Stops, s) })
}

// useDesk puts the widget on a bar, as Omarchy does: one service for all the bars, and a panel that's made when it
// opens. The controls are Omarchy's own; the bar, the panel's window (which needs a desktop to be a layer of) and
// rimokon are stand-ins. Then it does these things in turn, each as soon as it can be done:
//
//	open             open the panel, as a key binding does
//	press STOP       click something in the panel, by its name in PanelContent.qml
//	twice STOP       two quick clicks on it
//	key K...         press keys: Down, Return, Escape, m, ...
//	walk             go through the whole panel with the arrow keys
//	click, middle, right, over, wheel N...    the mouse on the bar's icon
//	lock, unlock     the screen
//	set JSON         the widget's settings, as Omarchy gives them to it on each bar
//	call F           ask for F as other programs do: omarchy-shell eyad.rimokon F. What it answers is a look's Said
//	home X           from now on rimokon says what the status "-X" is, and the widget has heard it
//	breaks X         from now on every status fails, as "-X" says (see "-fails")
//	away             rimokon is uninstalled
//	free             what "-held" holds back goes on
//	theme X          another of Omarchy's themes
//	see X, gone X    wait until X is there, or isn't any more
//	idle             wait until no program that the widget started runs, and no command waits for the wheel to rest
//	hurry            from now on every slow timer goes off at once
//	asked X          wait until rimokon was asked X, or a terminal was opened for it
//	rest             half a second in which nobody does anything
//
// It gives how everything looks before each (for one that waits for something: once that's there) and at the end, once
// it shows last, and what the stand-in was asked.
// The statuses are what rimokon says: "" first, and by name:
//
//	-kitchen         with -s =kitchen (or "" where that names it, and else it's not set up)
//	-tv-bedroom      with -t =bedroom
//	-after           once a volume command has gone through
//	-group, -says    who plays along with a speaker, with an x more for each change; why none can be made
//	-refused         why no volume command goes through
//	-warns           what a scene or a show says on its stderr, though it works
//	-prints          what a show prints
//	-slow, -held     how many seconds each of those takes; each waits for the step "free"
//	-long            a command that takes two seconds
//	-late            the command that the TV doesn't take in time
//	-fails           the exit code of every status, and after it why
//	-not-yet         rimokon appears only once the panel's terminal has run
//	-widget          what rimokon says of a widget that's older than itself
//	-window          why the remote's window can't open the first time that's asked
//	-no-window       why it never can
//	-gone            why it can't the first time that it should open
//	-unopened        why it doesn't come up although it could
//	-no-player       the media player ends at once with that code
//	-language        the desktop's
//	-bars            2 for two monitors
//	-settings        the widget's, as Omarchy's settings have them
//
// None of this computer's programs are in reach but a few tools, so never its own rimokon. Omarchy's on-screen display
// and its notifications are stand-ins too: what they were given is among the calls (told).
func useDesk(t *testing.T, statuses map[string]string, steps []string, last string) (looks []panelLook, calls string) {
	t.Helper()
	qs, omarchy, home := widgetHome(t)
	program, language, bars, settings := "fake/rimokon", "en", "1", "{}"
	for name, status := range statuses {
		switch name {
		case "-not-yet":
			program = "fake/not-yet"
		case "-language":
			language = status
		case "-bars":
			bars = status
		case "-settings":
			settings = status
		default:
			write(t, filepath.Join(home, "status"+name), status, 0o600)
		}
	}
	write(t, filepath.Join(home, "config/omarchy/language"), language, 0o600) // privateEnv's XDG_CONFIG_HOME
	write(t, filepath.Join(home, "fake/omarchy-launch-floating-terminal-with-presentation"), `#!/bin/sh
printf '%s\n' "terminal: $*" >> "$HOME/calls"
[ ! -e "$HOME/fake/not-yet" ] || mv "$HOME/fake/not-yet" "$HOME/fake/rimokon"
`, 0o700)
	for name, does := range map[string]string{"omarchy-osd": "shown", "omarchy-notification-send": "notified"} {
		write(t, filepath.Join(home, "fake", name), "#!/bin/sh\nprintf '"+does+": %s\\n' \"$*\" >> \"$HOME/calls\"\n", 0o700)
	}
	write(t, filepath.Join(home, program), `#!/bin/sh
printf '%s\n' "$*" ${RIMOKON_PRESS:+"pressed $RIMOKON_PRESS ms ago"} >> "$HOME/calls"
case "$*" in *"$(cat "$HOME/status-long" 2>/dev/null || echo nothing)") sleep 2 ;; esac
case "$*" in
  "omarchy status widget") if [ -e "$HOME/status-widget" ]; then cat "$HOME/status-widget"; exit 1; fi ;;
  "$(cat "$HOME/status-late" 2>/dev/null || echo nothing)") echo "rimokon: not sent, the TV is taking too long" >&2; exit 1 ;;
  *" speaker group --json") cat "$HOME/status-group$(cat "$HOME/changes" 2>/dev/null)" ;;
  *" speaker join "*|*" speaker leave") sleep 0.3; printf x >> "$HOME/changes"
    if [ -e "$HOME/status-says" ]; then cat "$HOME/status-says" >&2; exit 1; fi ;;
  "remote --window --check")
    if [ -e "$HOME/status-no-window" ]; then cat "$HOME/status-no-window" >&2; exit 4; fi
    if [ -e "$HOME/status-window" ]; then mv "$HOME/status-window" "$HOME/said"; cat "$HOME/said" >&2; exit 4; fi ;;
  *"remote --window"*)
    if [ -e "$HOME/status-gone" ]; then mv "$HOME/status-gone" "$HOME/status-window"; cat "$HOME/status-window" >&2; exit 4; fi
    if [ -e "$HOME/status-unopened" ]; then cat "$HOME/status-unopened" >&2; exit 1; fi ;;
  *"status --json") on=${2#=}
    if [ -e "$HOME/status-fails" ]; then read -r code why < "$HOME/status-fails"; echo "${why:-rimokon: a private word}" >&2; exit "$code"; fi
    if [ "$1" = -s ] && [ -e "$HOME/status-$on" ]; then cat "$HOME/status-$on"
    elif [ "$1" = -s ]; then
      case "$(cat "$HOME/status")" in *"\"id\":\"$on\""*) cat "$HOME/status" ;; *) echo "rimokon: no speaker called '$on' (known: office)" >&2; exit 2 ;; esac
    elif [ "$1" = -t ] && [ -e "$HOME/status-tv-$on" ]; then sleep 1; cat "$HOME/status-tv-$on"; else cat "$HOME/status"; fi ;;
  mpris) if [ -e "$HOME/status-no-player" ]; then exit "$(cat "$HOME/status-no-player")"; fi; exec sleep 60 ;;
  *" show "*|*" movie")
    sleep 0.5
    if [ -e "$HOME/status-warns" ]; then cat "$HOME/status-warns" >&2; fi
    case "$*" in *show*) cat "$HOME/status-prints" 2>/dev/null || echo "Netflix opens. Choose family night there." ;; esac ;;
  *vol*|*mute*)
    while [ -e "$HOME/status-held" ]; do sleep 0.1; done
    if [ -e "$HOME/status-slow" ]; then sleep "$(cat "$HOME/status-slow")"; fi
    if [ -e "$HOME/status-refused" ]; then cat "$HOME/status-refused" >&2; exit 1; fi
    if [ -e "$HOME/status-after" ]; then sleep 0.3; for f in "$HOME"/status "$HOME"/status-kitchen; do cat "$HOME/status-after" > "$f"; done; fi ;;
  log*) cat >/dev/null ;;
esac
`, 0o700)
	want, err := json.Marshal(append(slices.Clone(steps), last))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, "shell/shell.qml"), strings.NewReplacer("WANTED", string(want), "BARS", bars, "SETTINGS", settings).Replace(deskQML), 0o600)
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(40+4*len(steps))*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, qs, "-p", filepath.Join(home, "shell"))
	cmd.Env = append(privateEnv(home, filepath.Join(home, "fake")+":"+filepath.Join(home, "tools")), "QT_QPA_PLATFORM=offscreen", "LANG=C.UTF-8", "OMARCHY_PATH="+omarchy)
	cmd.Dir = home
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	// What it started (rimokon mpris) goes with it
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	for _, line := range strings.Split(out.String(), "\n") {
		if _, text, ok := strings.Cut(line, "LOOK "); ok {
			var l panelLook
			if err := json.Unmarshal([]byte(strings.TrimSuffix(text, "\x1b[0m")), &l); err != nil {
				t.Fatalf("%v: %q", err, text)
			}
			looks = append(looks, l)
		}
		if strings.Contains(line, "/Plugin/") && (strings.Contains(line, "Error") || strings.Contains(line, "non-existent") ||
			strings.Contains(line, "Unable to assign") || strings.Contains(line, "Binding loop")) {
			t.Error(line)
		}
	}
	if err != nil || len(looks) != len(steps)+1 {
		t.Fatalf("Quickshell: %v, after %d of %q:\n%s", err, len(looks), append(slices.Clone(steps), last), out.String())
	}
	if got, want := looks[0].RTL, language == "ar"; got != want {
		t.Fatalf("the shell reads from the right: %t, want %t in %q", got, want, language)
	}
	log, err := os.ReadFile(filepath.Join(home, "calls"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return looks, string(log)
}

// keyboardPanel stands in for Omarchy's window of a panel: what's in it is made when it first opens, has the
// keyboard while it's open, and is mirrored for a language that's read from the right.
const keyboardPanel = `import QtQuick
import qs.Commons as Commons
Item {
  id: root
  property var anchorItem; property var bar; property var owner; property Item focusTarget: null
  property bool open: false
  property int padding: 14
  property real contentWidth: 0
  property real contentHeight: 0
  property Component content: null
  property bool made: false
  readonly property Item loadedContent: loader.item
  readonly property real loadedContentHeight: loader.item ? loader.item.implicitHeight : 0
  function fittedContentWidth(w) { return w }
  function fittedContentHeight(h, most) { return Math.min(h, most) }
  onOpenChanged: if (open) { made = true; Qt.callLater(function() { if (focusTarget) focusTarget.forceActiveFocus() }) }
  visible: open
  y: 40; width: contentWidth; height: contentHeight
  LayoutMirroring.enabled: Commons.I18n.rightToLeft
  LayoutMirroring.childrenInherit: true
  Loader { id: loader; anchors.fill: parent; focus: true; active: root.made; sourceComponent: root.content }
}
`

const deskQML = `import QtQuick
import QtTest
import Quickshell
import Quickshell.Io
import qs.Commons as Commons
import "Plugin" as Plugin
ShellRoot {
  id: desk
  Component.onCompleted: Commons.Style.reduceMotion = true   // as for somebody without animations: nothing is half way
  QtObject {
    id: shell
    function panels() { return bars.children.filter(function(it) { return it.opened !== undefined }) }
    function serviceFor(id) { return id === "eyad.rimokon" ? service : null }
    function summon(id, payload) { if (id === "eyad.rimokon") panels()[0].open() }
    function hide(id) { if (id === "eyad.rimokon") panels().forEach(function(it) { it.close() }) }
    function toggle(id, payload) { if (id === "eyad.rimokon") panels()[0].toggle() }
  }
  QtObject {
    id: theBar
    property var shell: shell
    property color foreground: Commons.Color.foreground
    property color barForeground: Commons.Color.foreground
    property color background: Commons.Color.background
    property color urgent: Commons.Color.urgent
    property string fontFamily: "monospace"
    property string position: "top"
    property bool vertical: false
    property bool barHidden: false
    property bool sessionLocked: false
    property real barSize: 26
    property var activePopout: null
    property string tip: ""
    function showTooltip(target, text) { tip = text }
    function hideTooltip(target) {}
    function requestPopout(owner) {}
    function releasePopout(owner) {}
    function switchPanelFrom(panel, direction) { return false }
    function moduleWidgets(id) { return [] }
    function run(command) {}
  }
  Plugin.Service { id: service; shell: shell }
  FloatingWindow {
    id: win
    implicitWidth: 440
    implicitHeight: 900
    color: Commons.Color.background
    Row {
      id: bars
      Repeater { model: BARS; Plugin.Panel { width: 40; height: 40; bar: theBar; settings: (SETTINGS) } }
      TestEvent { id: hand }
      Item { id: pane; readonly property var window: Window.window }
      TextEdit { id: ruler; textFormat: TextEdit.PlainText; font.family: "monospace"; visible: false }
    }
  }
  // What a step changes in the home. Two statuses after that, the widget has surely heard of it
  Process {
    id: doing
    property int heard: 0
    function sh(script, name) { command = ["sh", "-c", script, "sh", name]; running = true; until = () => !running }
    onExited: heard = 0
  }
  Connections { target: service; function onStatusAtChanged() { doing.heard++ } }
  // What omarchy-shell does: it asks by the shell's own socket
  Process {
    id: asking
    property string answer: ""
    stdout: StdioCollector { id: answered }
    stderr: StdioCollector { id: refused }
    onExited: answer = (answered.text + refused.text).trim()
  }
  FileView { id: calls; path: Quickshell.env("HOME") + "/calls"; blockAllReads: true; printErrors: false }
  FileView { id: theme; property string name: ""; path: name ? Quickshell.env("HOME") + "/themes/" + name + "/colors.toml" : ""; onPathChanged: reload() }
  property int ticks: 0
  property var until: null      // what the last step takes its time for: says whether that's done
  property int waited: 0
  property var wanted: WANTED
  property var walked: []
  // Nobody can press what isn't drawn yet: everything here happens just after a frame was. And a key or a click lets
  // other timers go off before it's through, so one thing at a time
  property bool asked: false
  property bool acting: false
  Timer { interval: 50; repeat: true; running: true; onTriggered: if (!acting) { asked = true; pane.window.update() } }
  Connections {
    target: pane.window
    function onFrameSwapped() { if (asked && !acting) { asked = false; Qt.callLater(desk.go) } }
  }
  function go() { if (!acting) { acting = true; next(); acting = false } }
  function shown(from) {   // from there down: in the whole window, if nothing is said
    let all = [], add = function(item) {
      if (!item.visible) return
      all.push(item)
      for (let i = 0; i < item.children.length; i++) add(item.children[i])
    }
    add(from || win.contentItem)
    return all
  }
  // What's hard to read: words under WCAG's 4.5:1 on what's painted behind them, and a highlight under 3:1 on what it's
  // round. What can't be pressed now may be faint, and so may pictures, which are in a font's private letters.
  function over(top, under, see) {
    let a = top.a * see
    return Qt.rgba(top.r * a + under.r * (1 - a), top.g * a + under.g * (1 - a), top.b * a + under.b * (1 - a), 1)
  }
  function contrast(item, ink) {
    let under = Commons.Color.popups.background, see = 1, parents = []
    for (let it = item.parent; it && it !== content(); it = it.parent) parents.unshift(it)
    for (let it of parents) {
      see *= it.opacity
      if (it.currentFill !== undefined && it.borderSpec !== undefined) under = over(it.color, under, see)
    }
    let a = Commons.Util.luminance(over(ink, under, see * item.opacity)) + 0.05, b = Commons.Util.luminance(under) + 0.05
    return Math.max(a, b) / Math.min(a, b)
  }
  function faint(inside) {
    let out = []
    for (let item of inside) {
      if (!item.enabled) continue
      let word = typeof item.text === "string" && item.font !== undefined && item.text !== "" && item.text.codePointAt(0) < 0xe000
      let ring = item.border !== undefined && item.border.width >= 2 && item.color.a === 0
      let got = word ? contrast(item, item.color) : ring ? contrast(item, item.border.color) : 99
      if (got < (word ? 4.5 : 3)) out.push((word ? item.text : "the highlight") + " " + got.toFixed(2))
    }
    return out
  }
  // And what's one line of several things is read in their order, in Arabic too, where names in Latin letters go the other way
  function inOrder(line) {
    ruler.text = line
    let at = 0, last = null
    return line.split(" · ").every(part => {
      let middle = (ruler.positionToRectangle(at).x + ruler.positionToRectangle(at + part.length).x) / 2, before = last
      at += part.length + 3
      last = middle
      return before === null || (Commons.I18n.rightToLeft ? middle < before : middle > before)
    })
  }
  function ragged(words, tip) {
    return words.filter(item => item.width > item.paintedWidth + 1 && item.effectiveHorizontalAlignment !== Text.AlignHCenter
                                && item.effectiveHorizontalAlignment !== (Commons.I18n.rightToLeft ? Text.AlignRight : Text.AlignLeft) || !inOrder(item.text))
                .map(item => item.text).concat(inOrder(tip) ? [] : [tip])
  }
  function overlaps(panel, words, stops) {
    let box = (item, width) => item.mapToItem(panel, item.effectiveHorizontalAlignment === Text.AlignRight ? item.width - width : 0, 0, width, item.height)
    return words.filter(word => {
      let its = box(word, Math.min(word.width, word.paintedWidth)), around = []
      for (let it = word; it; it = it.parent) around.push(it)
      return its.x < -1 || its.x + its.width > panel.width + 1 || stops.some(stop => {
        let other = box(stop, stop.width)
        return around.indexOf(stop) < 0 && its.x + its.width > other.x + 1 && other.x + other.width > its.x + 1 && its.y + its.height > other.y + 1 && other.y + other.height > its.y + 1
      })
    }).map(word => word.text)
  }
  function starts(panel, words) {
    let found = ({})
    for (let item of words) {
      let box = item.mapToItem(panel, 0, 0, item.width, item.height), over = item.horizontalAlignment === Text.AlignHCenter ? (item.width - item.paintedWidth) / 2 : 0
      found[item.text] = Math.round((Commons.I18n.rightToLeft ? panel.width - box.x - box.width : box.x) + over)
    }
    return found
  }
  // What isn't drawn but runs in the widget: its timers and programs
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
    onTriggered: busy(service).filter(it => it.triggered !== undefined && it.interval >= 10000).forEach(slow => slow.triggered())
  }
  readonly property var keys: ({ Up: Qt.Key_Up, Down: Qt.Key_Down, Left: Qt.Key_Left, Right: Qt.Key_Right, Return: Qt.Key_Return, Space: Qt.Key_Space,
                                 Escape: Qt.Key_Escape, Tab: Qt.Key_Tab, Plus: Qt.Key_Plus, Minus: Qt.Key_Minus })
  function key(name) { if (keys[name] !== undefined) hand.keyClick(keys[name], Qt.NoModifier, 0); else hand.keyClickChar(name, Qt.NoModifier, 0) }
  function content() { return shown().find(item => item.rows !== undefined && item.at !== undefined) }
  // Up to the top, then down row by row, and along each
  function walk() {
    let panel = content(), before = "?", got = []
    let note = function() { if (got.indexOf(panel.at) < 0) got.push(panel.at) }
    key("Down")
    while (before !== panel.at) { before = panel.at; key("Up") }
    for (before = "?"; before !== panel.at; key("Down")) {
      before = panel.at
      for (let way of ["Left", "Right"]) for (let was = "?"; was !== panel.at && panel.at !== "volume"; key(way)) { was = panel.at; note() }
      note()
      panel.at = before
    }
    walked = got
  }
  function click(item, button) { hand.mouseClick(item, item.width / 2, item.height / 2, button, Qt.NoModifier, 0); return true }
  function step(next, look) {
    let word = next.split(" ")[0], rest = next.slice(word.length + 1), icon = shown().find(item => item.wheelMoved !== undefined && item.iconComponent !== undefined)
    let stop = shown().find(item => item.stop === rest && item.hasCursor !== undefined && item.enabled)
    switch (word) {
    case "open": shell.summon("eyad.rimokon", ""); return true
    case "press": return !!stop && look.Stops.indexOf(rest) >= 0 && click(stop, Qt.LeftButton)
    case "twice": return !!stop && look.Stops.indexOf(rest) >= 0 && click(stop, Qt.LeftButton) && click(stop, Qt.LeftButton)
    case "key": rest.split(" ").forEach(key); return true
    case "walk": return !!content() && (walk(), true)
    case "click": return click(icon, Qt.LeftButton)
    case "middle": return click(icon, Qt.MiddleButton)
    case "right": return click(icon, Qt.RightButton)
    case "over": hand.mouseMove(icon, 20, 20, 0, Qt.NoButton, Qt.NoModifier); return true
    case "wheel": rest.split(" ").forEach(delta => hand.mouseWheel(icon, 20, 20, Qt.NoButton, Qt.NoModifier, 0, Number(delta), 0)); return true
    case "lock": theBar.sessionLocked = true; return true
    case "unlock": theBar.sessionLocked = false; return true
    case "set": shell.panels().forEach(panel => panel.settings = JSON.parse(rest)); return true
    case "call":
      asking.command = ["qs", "-p", Quickshell.shellDir, "ipc", "call", "eyad.rimokon"].concat(rest.split(" "))
      asking.running = true
      until = () => !asking.running
      return true
    case "breaks":
      doing.sh('cat "$HOME/status-$1" > "$HOME/status-fails"', rest)
      until = () => { if (!doing.running) service.refresh(); return !doing.running }
      return true
    case "home":
      doing.sh('cat "$HOME/status-$1" > "$HOME/status"; [ ! -e "$HOME/status-fails" ] || mv "$HOME/status-fails" "$HOME/mended"', rest)
      until = () => { if (!doing.running && doing.heard < 2) service.refresh(); return !doing.running && doing.heard >= 2 }
      return true
    case "slide": {   // a click on the volume's slider, that far from where the reading begins
      let slider = shown().find(item => item.trackX !== undefined), at = slider.knobSize / 2 + (slider.width - slider.knobSize) * Number(rest)
      hand.mouseClick(slider, Commons.I18n.rightToLeft ? slider.width - at : at, slider.height / 2, Qt.LeftButton, Qt.NoModifier, 0)
      return true
    }
    case "away": doing.sh('mv "$HOME/fake/rimokon" "$HOME/fake/gone"', ""); return true
    case "free": doing.sh('mv "$HOME/status-held" "$HOME/freed"', ""); return true
    case "theme":
      theme.name = rest
      until = () => { if (theme.loaded) Commons.Color.loadColors(theme.text()); return theme.loaded }
      return true
    case "rest": return ++ticks % 10 === 0
    case "asked": calls.reload(); return calls.text().split("\n").some(line => line === rest || line === "terminal: " + rest)
    case "see": return look.Texts.indexOf(rest) >= 0
    case "gone": return look.Texts.indexOf(rest) < 0
    case "idle": return !busy(service).some(it => it.command !== undefined ? it.command.indexOf("mpris") < 0 : it.interval < 200)
    case "hurry": hurry.start(); return true
    }
    throw new Error("no step called " + word)
  }
  function next() {
    if (until && !until()) return
    until = null
    if (wanted.length === 0) return
    let here = shown(), panel = content(), inside = panel ? shown(panel) : []
    let words = inside.filter(item => typeof item.text === "string" && item.font !== undefined && item.text !== "")
    let stops = inside.filter(item => typeof item.stop === "string" && item.stop !== "" && item.hasCursor !== undefined)
    let icon = here.find(item => item.wheelMoved !== undefined && item.iconComponent !== undefined)
    let look = { Open: !!panel, Icon: icon ? icon.text : "", Lit: !!icon && icon.opacity === 1, Tip: icon ? icon.tooltipText : "",
                 Texts: words.map(item => item.text), Cut: words.filter(item => item.truncated).map(item => item.text),
                 Stops: stops.filter(item => item.enabled).map(item => item.stop), Off: stops.filter(item => !item.enabled).map(item => item.stop),
                 At: panel ? panel.at : "", Walked: walked, Said: asking.answer, Faint: faint(inside), Ragged: ragged(words, icon ? icon.tooltipText : ""),
                 Starts: starts(panel, words), Over: panel ? overlaps(panel, words, stops) : [],
                 Alarming: words.filter(item => String(item.color) === String(panel.urgent)).map(item => item.text), RTL: Commons.I18n.rightToLeft,
                 Awake: shell.panels().some(it => Array.from(it.data).some(held => String(held).indexOf("IdleInhibitor") >= 0 && held.enabled && held.window !== null)) }
    let now = wanted[0]
    if (++waited === 200) console.log("still waiting to " + now + ", with " + JSON.stringify(look))
    if (wanted.length === 1) { if (now !== "" && look.Texts.indexOf(now) < 0 && look.Tip !== now) return }
    else if (!step(now, look)) return
    waited = 0
    console.log("LOOK " + JSON.stringify(look))
    wanted = wanted.slice(1)
    if (wanted.length === 0) Qt.quit()
  }
}
`

// widgetHome is a home whose folder shell has the widget as Plugin, with Omarchy's own controls and themes. What it
// runs is looked for in fake, and there are a few tools. Only the panel's window is another: Omarchy's needs a desktop
// to be a layer of.
func widgetHome(t *testing.T) (qs, omarchy, home string) {
	t.Helper()
	qs, omarchy, entries := omarchyShell(t)
	ui := filepath.Join(omarchy, "shell", "Ui")
	home = contract.New(t).Dir
	link := func(from, to string) {
		t.Helper()
		if err := os.Symlink(from, to); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"shell/Ui", "fake", "tools", "config/omarchy"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link(filepath.Join(omarchy, "themes"), filepath.Join(home, "themes"))
	link(filepath.Join(omarchy, "shell", "Commons"), filepath.Join(home, "shell/Commons"))
	link(pluginPath(), filepath.Join(home, "shell/Plugin"))
	for _, entry := range entries {
		if entry.Name() != "KeyboardPanel.qml" {
			link(filepath.Join(ui, entry.Name()), filepath.Join(home, "shell/Ui", entry.Name()))
		}
	}
	write(t, filepath.Join(home, "shell/Ui/KeyboardPanel.qml"), keyboardPanel, 0o600)
	for _, tool := range []string{"sh", "cat", "sleep", "stat", "readlink", "mv", "qs"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Fatal(err)
		}
		link(path, filepath.Join(home, "tools", tool))
	}
	return qs, omarchy, home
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
