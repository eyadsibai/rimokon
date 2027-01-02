//go:build linux

package linuxapp

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The windows use a few types of Quickshell's, and without it those of the same names in apps/linux/plain. So these
// small pages, which use them as the windows do, say the same under both (see plain_test.go for the second).
func TestTheHostsTypesDoTheSame(t *testing.T) {
	scripts := map[string]string{
		"talk.sh":    `printf 'one\ntwo'; echo oops >&2; exit 3`,
		"stay.sh":    `trap 'echo bye; exit 5' TERM; echo up; while :; do sleep 0.05; done`,
		"repeat.sh":  `while read -r line; do echo "got $line"; done; echo end`,
		"say.sh":     `echo "$RIMOKON_NO_PAIRING $PLAIN"`,
		"fall.sh":    `kill -TERM $$; sleep 5`,
		"letters.sh": `printf 'قن'; sleep 0.1; printf 'اة\n'`,
		"change.sh":  `cd "$PAGE_DIR" && echo after > new.txt && mv new.txt words.txt; read -r next; rm words.txt; read -r next; echo back > new.txt && mv new.txt words.txt; read -r next`,
		"saved.sh":   `until [ -s "$XDG_STATE_HOME/rimokon/remote.json" ]; do sleep 0.02; done; cat "$XDG_STATE_HOME/rimokon/remote.json"`,
	}
	often := func(list string, place int) string {
		return `
  FloatingWindow {
    id: window
    property int rows: 1
    visible: true
    implicitHeight: 400
    ColumnLayout {
      anchors.fill: parent
      spacing: 0
      Item { implicitHeight: 10 * window.rows }
      Item { implicitHeight: y }   // known when it has its place
      ` + list + `
      Item { id: last; implicitHeight: 10 }
      Item { Layout.fillHeight: true }
    }
  }
  function more() { if (++window.rows < 8) Qt.callLater(more); else look.start() }
  Timer { interval: 300; running: true; onTriggered: root.more() }
  Timer {
    id: look
    property int looks: 0
    interval: 50
    repeat: true
    onTriggered: if (last.y === ` + strconv.Itoa(place) + ` || ++looks === 60) { say("the last at " + last.y); Qt.exit(0) }
  }`
	}
	for _, tc := range []struct {
		name, page string
		want       []string
	}{
		{"a program's course", `
  Process {
    command: ["sh", root.dir + "/talk.sh"]
    running: true
    onRunningChanged: say("running " + running)
    onStarted: say("started " + (processId > 0))
    stdout: SplitParser { onRead: function(line) { say("read " + line) } }
    stderr: StdioCollector { id: errors; onStreamFinished: say("collected " + text.trim()) }
    onExited: function(code, status) { say("exited " + code + " " + status + ", errors " + errors.text.trim() + ", running " + running); Qt.callLater(Qt.exit, 0) }
  }`, []string{"running true", "started true", "read one", "read two", "collected oops", "exited 3 0, errors oops, running false", "running false"}},
		{"running is false when it has ended", `
  Process {
    id: p
    command: ["sh", root.dir + "/stay.sh"]
    running: true
    onRunningChanged: say("running " + running)
    stdout: SplitParser { onRead: function(line) { say("read " + line); if (line === "up") { p.running = false; say("asked, running " + p.running) } } }
    onExited: function(code, status) { say("exited " + code + " " + status); Qt.callLater(Qt.exit, 0) }
  }`, []string{"running true", "read up", "asked, running true", "read bye", "exited 5 0", "running false"}},
		{"stopped and started at once", `
  Process {
    id: p
    property int starts: 0
    command: ["sh", root.dir + "/stay.sh"]
    running: true
    onRunningChanged: say("running " + running)
    onStarted: say("start " + ++starts)
    stdout: SplitParser { onRead: function(line) { if (line !== "up") return; p.running = false; if (p.starts === 1) p.running = true } }
    onExited: function(code) { say("exited " + code); if (starts === 2) Qt.callLater(Qt.exit, 0) }
  }`, []string{"running true", "start 1", "exited 5", "running false", "running true", "start 2", "exited 5", "running false"}},
		{"a change of mind", `
  Process {
    id: p
    command: ["sh", root.dir + "/stay.sh"]
    running: true
    stdout: SplitParser { onRead: function(line) { if (line !== "up") return; p.running = false; p.running = true; p.running = false } }
    onExited: function(code) { say("exited " + code); later.start() }
    property var later: Timer { interval: 200; onTriggered: { say("running " + p.running); Qt.exit(0) } }
  }`, []string{"exited 5", "running false"}},
		{"started again as it ends", `
  Process {
    property int ends: 0
    command: ["sh", root.dir + "/talk.sh"]
    running: true
    onRunningChanged: say("running " + running)
    onExited: { say("end " + ++ends); if (ends === 1) running = true; else Qt.callLater(Qt.exit, 0) }
  }`, []string{"running true", "end 1", "running true", "running true", "end 2", "running false"}},
		{"what it's bound to still counts when it has ended", `
  property bool wanted: true
  Process {
    property int ends: 0
    command: ["sh", root.dir + "/talk.sh"]
    running: root.wanted
    onExited: { say("end " + ++ends); if (ends === 1) again.start(); else Qt.callLater(Qt.exit, 0) }
  }
  Timer { id: again; interval: 1; onTriggered: { root.wanted = false; root.wanted = true } }`, []string{"end 1", "end 2"}},
		{"a program that isn't there", `
  Process {
    command: ["no-such-program"]
    running: true
    onStarted: say("started")
    onExited: say("exited")
    onRunningChanged: { say("running " + running); if (!running) Qt.callLater(Qt.exit, 0) }
  }`, []string{"running false"}},
		{"what a program reads", `
  Process {
    id: p
    command: ["sh", root.dir + "/repeat.sh"]
    running: true
    stdinEnabled: true
    onStarted: { write("a\nb"); write("c\n"); stdinEnabled = false }
    stdout: SplitParser { onRead: function(line) { say("read " + line) } }
    onExited: function(code) { say("exited " + code); Qt.callLater(Qt.exit, 0) }
  }`, []string{"read got a", "read got bc", "read end", "exited 0"}},
		{"variables", `
  Process {
    command: ["sh", root.dir + "/say.sh"]
    environment: ({ RIMOKON_NO_PAIRING: "1" })
    running: true
    stdout: StdioCollector { onStreamFinished: say("collected " + text.trim()) }
    onExited: { say("unset " + Quickshell.env("NOT_SET") + ", set " + Quickshell.env("PLAIN")); Qt.callLater(Qt.exit, 0) }
  }`, []string{"collected 1 word", "unset null, set word"}},
		{"a program that is ended", `
  Process {
    command: ["sh", root.dir + "/fall.sh"]
    running: true
    onExited: function(code, status) { say("exited " + code + " " + status); Qt.callLater(Qt.exit, 0) }
  }`, []string{"exited 15 1"}},
		{"a letter in two parts", `
  Process {
    command: ["sh", root.dir + "/letters.sh"]
    running: true
    stdout: SplitParser { onRead: function(line) { say("read " + line) } }
    onExited: Qt.callLater(Qt.exit, 0)
  }`, []string{"read قناة"}},
		{"a file that is read at once", `
  FileView { id: saved; path: root.dir + "/words.txt"; blockLoading: true }
  FileView { id: none; path: root.dir + "/none.txt"; blockLoading: true; printErrors: false }
  property string bound: saved.text()
  Component.onCompleted: {
    say("there: " + saved.text().trim() + ", bound: " + bound.trim())
    say("not there: [" + none.text() + "]")
    Qt.callLater(Qt.exit, 0)
  }`, []string{"there: before, bound: before", "not there: []"}},
		{"a file that is followed", `
  property string last
  function news(text) { if (text !== last) { last = text; say(text); if (text !== "loaded before") change.write("next\n") } }
  FileView {
    path: root.dir + "/words.txt"
    watchChanges: true
    printErrors: false
    onLoaded: { root.news("loaded " + text().trim()); change.running = true }
    onLoadFailed: root.news("gone")
    onFileChanged: reload()
  }
  Process {
    id: change
    command: ["sh", root.dir + "/change.sh"]
    stdinEnabled: true
    onExited: Qt.callLater(Qt.exit, 0)
  }`, []string{"loaded before", "loaded after", "gone", "loaded back"}},
		{"a file that is written", `
  FileView { id: saved; path: Quickshell.env("XDG_STATE_HOME") + "/rimokon/remote.json"; blockLoading: true; printErrors: false }
  Component.onCompleted: { say("[" + saved.text() + "]"); saved.setText("{\"speed\":2}\n"); look.running = true }
  Process {
    id: look
    command: ["sh", root.dir + "/saved.sh"]
    stdout: SplitParser { onRead: function(line) { say("read " + line) } }
    onExited: Qt.callLater(Qt.exit, 0)
  }`, []string{"[]", `read {"speed":2}`}},
		{"what's made when it's needed", `
  LazyLoader { id: first; active: true; QtObject { property string word: "at once" } }
  LazyLoader { id: later; QtObject { property string word: "here" } }
  Timer {
    interval: 50
    running: true
    onTriggered: {
      say(first.item.word + ", " + later.item)
      later.active = true
      say(later.item.word)
      later.active = false
      say(String(later.item))
      Qt.callLater(Qt.exit, 0)
    }
  }`, []string{"at once, null", "here", "null"}},
		// A closed window was the garbage collector's as well, and Qt 6.4 crashed if that came while it went, or went on
		// with its parts if it came just before
		{"a window goes while the garbage is collected", `
  LazyLoader {
    id: page
    FloatingWindow {
      property string said: words.text + label.text
      QtObject { id: words; property string text: "one" }
      Text { id: label; text: words.text + " two"; Component.onDestruction: { say("its end"); gc() } }
    }
  }
  Timer {
    property int times: 0
    interval: 20
    running: true
    repeat: true
    onTriggered: {
      if (++times === 5) { Qt.exit(0); return }
      if (page.active) say(page.item.said)
      if (times === 4) Qt.callLater(gc)   // after this function, and before the window has gone
      page.active = !page.active
    }
  }`, []string{"oneone two", "its end", "oneone two", "its end"}},
		// Qt gives a layout up that changes three times in a row while it puts its parts in their places. What the plain
		// window and its lists do for Qt 6.4 took that many turns before a frame came
		{"a list that changes often", often("RowLayout { Repeater { model: window.rows; Item { implicitHeight: 10 } } }", 170), []string{"the last at 170"}},
		{"a list that changes often, in the window's own layout", often("Repeater { model: window.rows; Item { implicitHeight: 10 } }", 240), []string{"the last at 240"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSmoke(t)
			s.copyApp()
			for name, text := range scripts {
				s.write("app/"+name, "#!/bin/sh\n"+text+"\n", 0o755)
			}
			for _, name := range []string{"mv", "rm"} {
				path, err := exec.LookPath(name)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(path, filepath.Join(s.home, "bin", name)); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Mkdir(filepath.Join(s.home, "state/rimokon"), 0o700); err != nil {
				t.Fatal(err)
			}
			s.write("app/words.txt", "before\n", 0o600)
			s.write("app/page.qml", "import QtQuick\nimport QtQuick.Layouts\nimport Quickshell\nimport Quickshell.Io\nimport qs.Rimokon\n\nShellRoot {\n  id: root\n"+
				"  readonly property string dir: Quickshell.env(\"PAGE_DIR\")\n  function say(text) { console.log(\"SAY \" + text) }\n"+tc.page+"\n}\n", 0o600)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, s.qs, "-p", filepath.Join(s.app, "page.qml"))
			cmd.Env = append(slices.Clone(s.env), "PAGE_DIR="+s.app, "PLAIN=word")
			out, err := cmd.CombinedOutput()
			var said []string
			for line := range strings.Lines(string(out)) {
				if _, text, ok := strings.Cut(line, "SAY "); ok {
					said = append(said, strings.TrimSpace(text))
				}
			}
			if err != nil || !slices.Equal(said, tc.want) || strings.Contains(string(out), "TypeError") || strings.Contains(string(out), "loop") {
				t.Errorf("%v\nsaid %q\nwant %q\n%s", err, said, tc.want, out)
			}
		})
	}
}

// What another rimokon asks of the app gets there as it was asked, and is answered the same, under both.
func TestTheHostsPassOnWhatIsAsked(t *testing.T) {
	s := newSmoke(t)
	s.copyApp()
	s.write("app/shell.qml", `import QtQuick
import Quickshell
import Quickshell.Io

ShellRoot {
  IpcHandler {
    target: "rimokon"
    function said(text: string): string { return "[" + text + "]" }
    function flag(on: bool): string { return on ? "yes" : "no" }
    function both(text: string, on: bool): string { return text + (on ? " yes" : " no") }
    function nothing(): void { }
    function end(): void { Qt.callLater(Qt.exit, 0) }
  }
}
`, 0o600)
	s.start("remote")
	s.until("an answer", func() bool { out, err := s.ipc("said", "up"); return err == nil && out == "[up]" })
	for _, tc := range []struct {
		ask  []string
		want string
	}{
		{[]string{"said", `{"v":1,"name":"a b","text":"قناة"}`}, `[{"v":1,"name":"a b","text":"قناة"}]`},
		{[]string{"said", "007"}, "[007]"},
		{[]string{"flag", "true"}, "yes"},
		{[]string{"flag", "false"}, "no"},
		{[]string{"both", "0123456789012345678", "false"}, "0123456789012345678 no"},
		{[]string{"nothing"}, ""},
		{[]string{"dance"}, "Function not found."},
	} {
		if out, err := s.ipc(tc.ask...); err != nil || out != tc.want {
			t.Errorf("%q: %q, %v; want %q", tc.ask, out, err, tc.want)
		}
	}
	s.call("end")
	s.waitExit()
}
