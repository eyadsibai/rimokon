//go:build linux

package linuxapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPaletteLaunchUsesItsOwnShell(t *testing.T) {
	h := appHome(t)
	h.File("install/app/palette.qml", "// standalone", 0600)
	h.Stub("qs", `[ "$1" = "-p" ] && [ "$2" = "$HOME/install/app/palette.qml" ] || exit 9
echo private`)
	h.Run("rimokon", "palette").Want(0, "private\n", "")
}

// Exercise the actual palette's key handler and Process arguments in the
// isolated offscreen shell. Inject probes in the scratch copy only.
func TestPaletteWindow(t *testing.T) {
	for _, mode := range []string{"cancel", "app", "scene", "failed", "unread", "arabic", "small", "missing"} {
		t.Run(mode, func(t *testing.T) {
			s := newSmoke(t)
			s.copyApp()
			s.write("bin/rimokon", `#!/bin/sh
echo "$*" >>"$HOME/calls.log"
case "$*" in
"palette --json") [ "$MODE" != unread ] || exit 7; echo '[{"id":"one","kind":"app","name":"YouTube","targets":["den"]},{"id":"two","kind":"app","name":"YouTube","targets":["den2"]},{"id":"movie","kind":"scene","name":"film_night","targets":["den","den2"],"devices":["tv","speaker"],"confirm":true}]' ;;
"palette --run two"|"palette --run movie --confirm") [ "$MODE" != failed ] ;;
"log plugin WARN --stdin") read -r line; echo "$line" >>"$HOME/calls.log" ;;
*) exit 6 ;;
esac`, 0755)
			source := readSource(t, "apps", "linux", "palette.qml")
			if mode == "missing" {
				mustRemove := os.Remove(filepath.Join(s.home, "bin", "rimokon"))
				if mustRemove != nil {
					t.Fatal(mustRemove)
				}
			}
			const probe = `
    Timer {
      interval: 80; running: true; repeat: true
      property int step: 0
      onTriggered: {
        if (win.error && Quickshell.env("MODE") === "missing") { Qt.exit(0); return }
        if (win.error && ["failed", "unread"].includes(Quickshell.env("MODE"))) { if (note.line && !note.running) Qt.exit(0); return }
        if (step > 0) return
        if (win.error) { Qt.exit(16); return }
        if (win.rows.length !== 3) return
        step++
        if (!query.activeFocus || win.width < 310) { Qt.exit(11); return }
        const mode=Quickshell.env("MODE")
        if (mode === "scene" && (!win.destination(win.rows[2]).includes("den2") || !win.destination(win.rows[2]).includes("Speaker"))) { Qt.exit(18); return }
        if (mode === "scene" && win.titleOf(win.rows[2]) !== "Run film night") { Qt.exit(19); return }
        if (mode === "small") { win.implicitWidth=320; win.implicitHeight=230; if (win.selection.id!=="one") {Qt.exit(17);return} }
        if (mode === "cancel") { query.text="; arbitrary text"; win.key(Qt.Key_Escape, false); return }
        if (mode === "arabic" && (!I18n.rightToLeft || strings.t("palette.title").includes("palette."))) { Qt.exit(12); return }
        if (mode === "scene") {
          query.text="film"
          win.key(Qt.Key_Return,false)
          if (!win.review || win.busy) { Qt.exit(13); return }
          win.key(Qt.Key_Return,true)
          if (win.busy) { Qt.exit(14); return }
        } else {
          query.text="youtube den"
          win.key(Qt.Key_Down,false)
          if (win.selection.id !== "two") { Qt.exit(15); return }
        }
        win.key(Qt.Key_Return,false)
        win.key(Qt.Key_Return,true)
        win.key(Qt.Key_Return,false)
      }
    }
`
			s.write("app/palette.qml", strings.Replace(source, "// Search field", probe+"\n    // Search field", 1), 0600)
			s.app = filepath.Join(s.app, "palette.qml")
			locale := "en_US"
			if mode == "arabic" {
				locale = "ar_SA"
			}
			s.start("palette", "MODE="+mode, "LANGUAGE="+locale, "QT_QUICK_BACKEND=software")
			if mode == "missing" {
				s.waitExit("Process failed to start", "Failed to start process")
				return
			}
			s.waitExit()
			want := "palette --json\n"
			if mode == "scene" {
				want += "palette --run movie --confirm\n"
			} else if mode != "cancel" && mode != "unread" {
				want += "palette --run two\n"
			}
			if logs := map[string]string{"failed": "run: exit 1", "unread": "json: exit 7"}[mode]; logs != "" {
				want += "log plugin WARN --stdin\nrimokon palette " + logs + "\n"
			}
			got, err := os.ReadFile(filepath.Join(s.home, "calls.log"))
			if err != nil || string(got) != want {
				t.Fatalf("calls %q, want %q, %v", got, want, err)
			}
		})
	}
}

func TestPaletteChecksExactRoomAndSpeaker(t *testing.T) {
	h := choicesHome(t)
	h.ConfigTOML("default='den'\n[tv.den]\nkind='lg'\nhost='127.0.0.1'\n[tv.den2]\nkind='lg'\nhost='127.0.0.2'\n")
	r := h.Run("rimokon", "palette", "--json")
	var rows []struct{ Kind, Name, ID string }
	if err := json.Unmarshal([]byte(r.Out), &rows); err != nil {
		t.Fatal(r.Err, err)
	}
	for _, row := range rows {
		if row.Kind == "room" && row.Name == "den2" {
			if r := h.Run("rimokon", "palette", "--run", row.ID); r.Code != 0 {
				t.Fatalf("open remote: %s", r.Err)
			}
			got, err := os.ReadFile(h.Path("choices"))
			if err != nil || !strings.Contains(string(got), "tv=den2 kind=lg") {
				t.Fatalf("remote: %q %v", got, err)
			}
			return
		}
	}
	t.Fatal("missing room")
}

func TestPaletteHelpAndGuardedOptions(t *testing.T) {
	h := appHome(t)
	h.ForbidTools("qs", "quickshell")
	for _, args := range [][]string{{"palette", "--help"}, {"help", "palette"}, {"help", "all"}} {
		r := h.Run("rimokon", args...)
		if r.Code != 0 || !strings.Contains(r.Out, "rimokon palette") || !strings.Contains(r.Out, "--json") {
			t.Errorf("missing usage for %v: %d %s", args, r.Code, r.Err)
		}
	}
	for _, args := range [][]string{{"palette", "--run"}, {"palette", "--confirm"}, {"palette", "--json", "--run", "other"}, {"-t", "missing", "palette", "--json"}, {"palette", "--run", "id", "--force"}} {
		if r := h.Run("rimokon", args...); r.Code != 2 || !strings.Contains(r.Err, "usage:") {
			t.Errorf("%v not refused: %d %s", args, r.Code, r.Err)
		}
	}
}

// A saved show has the words of its button, in both languages, and says before it's chosen that only its app
// opens: the window closes once that's done.
func TestPaletteNamesASavedShowAsItsButton(t *testing.T) {
	for locale, want := range map[string]string{
		"en_US": "Open family night in Netflix|TV: den|Old app list\nOpen arabic in Shahid|TV: den|Only Shahid opens. Choose the show there.|Unverified\n",
		"ar_SA": "فتح family night في Netflix|تلفاز: den|قائمة قديمة\nفتح arabic في Shahid|تلفاز: den|يفتح تطبيق Shahid فقط. اختر العرض من داخله.|غير مؤكد\n",
	} {
		t.Run(locale, func(t *testing.T) {
			s := newSmoke(t)
			s.copyApp()
			s.write("bin/rimokon", `#!/bin/sh
case "$*" in
"palette --json") echo '[{"id":"app","kind":"app","name":"Netflix","targets":["den"],"state":"stale"},{"id":"one","kind":"show","name":"family_night","service":"Netflix","targets":["den"],"state":"stale"},{"id":"two","kind":"show","name":"arabic","service":"Shahid","app_only":true,"targets":["den"],"state":"unknown"}]' ;;
"palette --run one") echo one >>"$HOME/chosen" ;;
"cast said") cat >>"$HOME/said" ;;
*) exit 6 ;;
esac`, 0755)
			const probe = `
    Process {
      id: said
      property string lines
      command: ["rimokon", "cast", "said"]
      stdinEnabled: true
      onStarted: { write(lines); stdinEnabled = false }
      onExited: { query.text = "netflix family_night"; win.key(Qt.Key_Return, false) }
    }
    Repeater {
      model: win.rows.filter(row => row.kind === "show")
      Item {
        required property int index
        required property var modelData
        Component.onCompleted: {
          said.lines += [win.titleOf(modelData), win.destination(modelData)].concat(win.notes(modelData)).join("|") + "\n"
          if (index === 1) said.running = true
        }
      }
    }
`
			source := readSource(t, "apps", "linux", "palette.qml")
			s.write("app/palette.qml", strings.Replace(source, "// Search field", probe+"\n    // Search field", 1), 0600)
			s.app = filepath.Join(s.app, "palette.qml")
			s.start("palette", "LANGUAGE="+locale, "QT_QUICK_BACKEND=software")
			s.waitExit()
			got, err := os.ReadFile(filepath.Join(s.home, "said"))
			if err != nil || string(got) != want {
				t.Errorf("rows\n%s, want\n%s, %v", got, want, err)
			}
			if chosen, err := os.ReadFile(filepath.Join(s.home, "chosen")); err != nil || string(chosen) != "one\n" {
				t.Errorf("searched by the service and the saved name, and ran %q, %v", chosen, err)
			}
		})
	}
}

// An app that was chosen opens, but without its startup volume (#789). The palette closes once a choice is done, so that
// nobody would know: with a warning it stays until a key or a click, and says it in the person's language.
func TestPaletteStaysWithAWarning(t *testing.T) {
	const unset = "opened Netflix, but couldn't set its startup volume (20): the TV doesn't say its volume"
	for _, c := range []struct{ name, locale, meanwhile, closes, says string }{
		{"a key", "en_US", "", "hand.keyClick(Qt.Key_A, Qt.NoModifier, 0)", "Done, but an app's startup volume couldn't be set:\nNetflix (20): the TV doesn't say its volume\nPress any key or click to close."},
		{"a click", "ar_SA", "", "hand.mouseClick(list, 20, 20, Qt.LeftButton, Qt.NoModifier, 0)", "تم، لكن تعذّر ضبط مستوى الصوت عند بدء التطبيق:\nNetflix (20): the TV doesn't say its volume\nاضغط أي مفتاح أو انقر للإغلاق."},
		{"already closed", "en_US", "win.visible = false", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := newSmoke(t)
			s.copyApp()
			s.aTheme()
			s.write("bin/rimokon", `#!/bin/sh
echo "$*" >>"$HOME/calls.log"
case "$*" in
"palette --json") echo '[{"id":"one","kind":"app","name":"Netflix","targets":["den"]},{"id":"two","kind":"app","name":"YouTube","targets":["den"]}]' ;;
"palette --run one") sleep 0.5; echo "rimokon: warning: `+unset+`" >&2 ;;
"cast said") cat >"$HOME/said" ;;
*) exit 6 ;;
esac`, 0755)
			const probe = `
    TestEvent { id: hand }
    Process {
      id: said
      command: ["rimokon", "cast", "said"]
      stdinEnabled: true
      onExited: Qt.callLater(function() { CLOSES })   // not in a handler of something that goes with it
    }
    Timer {
      interval: 100; running: true; repeat: true
      property int waited: 0
      function texts(item) { return Array.from(item.children).reduce((all, it) => all.concat(texts(it)), item.visible && item.font && typeof item.text === "string" ? [item] : []) }
      onTriggered: {
        if (!send.command.length) {
          if (!win.rows.length) return
          hand.keyClick(Qt.Key_Return, Qt.NoModifier, 0)
          MEANWHILE
        } else if (!win.busy && ++waited === 8) {   // as long as Enter may stay down, and not for the key of a shortcut
          win.key(Qt.Key_Return, true)
          hand.keyPress(Qt.Key_Shift, Qt.NoModifier, 0)
          hand.keyRelease(Qt.Key_Shift, Qt.NoModifier, 0)
        } else if (waited === 12) {
          let last = texts(win.contentItem).pop()
          said.running = true
          said.write((String(last.color) === String(Style.urgent) ? "in the colour of a failure: " : "") + last.text)
          said.stdinEnabled = false
        }
      }
    }
`
			source := strings.Replace(readSource(t, "apps", "linux", "palette.qml"), "import QtQuick\n", "import QtQuick\nimport QtTest\n", 1)
			does := strings.NewReplacer("CLOSES", c.closes, "MEANWHILE", c.meanwhile).Replace(probe)
			s.write("app/palette.qml", strings.Replace(source, "// Search field", does+"\n    // Search field", 1), 0600)
			s.app = filepath.Join(s.app, "palette.qml")
			s.start("palette", "LANGUAGE="+c.locale, "QT_QUICK_BACKEND=software")
			s.waitExit()
			if got, _ := os.ReadFile(filepath.Join(s.home, "said")); string(got) != c.says {
				t.Errorf("it says %q, want %q", got, c.says)
			}
			if got := s.calls(); strings.Count(got, "--run") != 1 {
				t.Errorf("calls %q", got)
			}
		})
	}
}
