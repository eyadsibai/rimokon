//go:build linux

package linuxapp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// person is somebody at one of the windows: their keys, moves and clicks are Qt's own events in it.
type person struct {
	*controls
	at                    string   // "remote" or "cast"
	device                appState // as it is when nobody did anything
	marks, lines, started int      // the lines to the TV, and the commands, that were looked at
	jobs                  int      // so many of the commands that were given something
}

// newPerson is the app's copy with somebody at the remote, not started.
func newPerson(t *testing.T, status string) *person {
	t.Helper()
	s := &person{at: "remote", controls: closedControls(t, status, func(cast string) string { return cast })}
	s.withProbes()
	edit := func(file string, pairs ...string) {
		t.Helper()
		path := filepath.Join(s.app, file)
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		for i := 0; i < len(pairs); i += 2 {
			if strings.Count(text, pairs[i]) != 1 {
				t.Fatalf("not one %q in %s", pairs[i], file)
			}
			text = strings.Replace(text, pairs[i], pairs[i+1], 1)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	edit("Rimokon/Tip.qml", "  delay: 400\n", "  delay: 0\n") // the words come up without the wait
	for _, window := range []string{"RemoteWindow.qml", "CastWindow.qml"} {
		edit(window, "import QtQuick\n", "import QtQuick\nimport QtTest\n", "id: scope\n", `id: scope
      TestEvent { id: testEvent }
      function testKey(cap) {
        let named = { "←": Qt.Key_Left, "↑": Qt.Key_Up, "↓": Qt.Key_Down, "→": Qt.Key_Right, "⏎": Qt.Key_Return, "⌫": Qt.Key_Backspace,
                      "Space": Qt.Key_Space, "Tab": Qt.Key_Tab, "Esc": Qt.Key_Escape }
        let key = cap.replace("⇧", ""), shift = key !== cap ? Qt.ShiftModifier : Qt.NoModifier
        if (named[key] !== undefined) testEvent.keyClick(named[key], shift, 0)
        else testEvent.keyClickChar(key === "−" ? "-" : key, shift, 0)
      }
      // In place of what the box has
      TextInput { id: testCopied; visible: false }
      function testPaste(words) {
        testCopied.text = words
        testCopied.selectAll()
        testCopied.copy()
        testEvent.keyClick(Qt.Key_A, Qt.ControlModifier, 0)
        if (words) testEvent.keyClick(Qt.Key_V, Qt.ControlModifier, 0)
        else testEvent.keyClick(Qt.Key_Backspace, Qt.NoModifier, 0)
      }
      function testMouse(x, y, click) {
        if (click) testEvent.mouseClick(scope, x, y, Qt.LeftButton, Qt.NoModifier, 0)
        else try { testEvent.mouseMove(scope, x, y, 0, Qt.NoButton) } catch (e) { testEvent.mouseMove(scope, x, y, 0, Qt.NoButton, Qt.NoModifier) }  // Qt 6.4's has one less
      }
`)
	}
	edit("shell.qml", "    function testLeaveBox(", `    function testHands(surface: string): var { return testAll(surface).find(item => item.testMouse !== undefined) }
    function testFront(surface: string): string { return String(testHands(surface).Window.active) }
    function testType(surface: string, keys: string): string { keys.split(" ").forEach(key => testHands(surface).testKey(key)); return "done" }
    function testPaste(surface: string, words: string): string { testHands(surface).testPaste(words); return "done" }
    // What the window shows with each of these in its box
    function testPastes(surface: string, list: string): string {
      return JSON.stringify(JSON.parse(list).words.map(function(words) { testPaste(surface, words); return JSON.parse(testLook(surface)) }))
    }
    function testBox(surface: string): string { return testAll(surface).find(item => item.placeholderText !== undefined).text }
    function testClick(surface: string, x: real, y: real): string {
      let hands = testHands(surface)
      hands.testMouse(x, y, true)
      hands.testMouse(0, 0, false)
      return "done"
    }
    function testMove(surface: string, x: real, y: real): string { testHands(surface).testMouse(x, y, false); return "done" }
    function testMark(name: string): string { remoteLoader.item.pipe.write("mark " + name + "\n"); return "done" }
    // What the caster's window waits for by itself, in ms, and that time gone by at once
    function testTimers(): var { return Array.from(casterLoader.item.data).filter(it => it.triggered !== undefined && it.running) }
    function testWaits(): string { return testTimers().map(it => it.interval).join(" ") }
    function testPasses(): string { testTimers().forEach(it => { it.stop(); it.triggered() }); return "done" }
    // The same of what the remote waits for while its TV answers
    function testPipeTimers(): var { let pipe = remoteLoader.item.pipe, all = []; for (let name in pipe) all.push(pipe[name]); return all.filter(it => it && it.triggered !== undefined && it.running) }
    function testPipeWaits(): string { return testPipeTimers().map(it => it.interval).join(" ") }
    function testPipePasses(): string { testPipeTimers().forEach(it => { it.stop(); it.triggered() }); return "done" }
    // What the window runs has gone on for 10 s more
    function testLongAgo(): string { Array.from(casterLoader.item.data).filter(it => it.startedAt !== undefined).forEach(it => it.startedAt -= 10000); return "done" }
    // Each control that has words of its own, and the words that come up with the mouse over it
    function testTips(surface: string): string {
      let tips = item => Array.from(item.data).filter(thing => thing.delay !== undefined && thing.timeout !== undefined && thing.text)
      let hands = testHands(surface), controls = testAll(surface).filter(item => tips(item).length > 0)
      let found = controls.map(function(item) {
        let at = item.mapToItem(null, item.width / 2, item.height / 2)
        hands.testMouse(0, 0, false)
        hands.testMouse(at.x, at.y, false)
        let seen = []
        controls.forEach(other => tips(other).forEach(tip => { if (tip.visible) seen.push(tip.text) }))
        return { label: item.iconText !== undefined && item.text || "", words: tips(item)[0].text, seen: seen, x: at.x, y: at.y }
      })
      hands.testMouse(0, 0, false)
      return JSON.stringify(found)
    }
    // The texts of the list behind "?": what's on a key is bold
    function testKeys(): string {
      let list = testAll("remote").find(item => item.needs !== undefined && item.remote !== undefined), texts = []
      let look = function(item) {
        if (!item.visible || item.iconText !== undefined) return
        if (typeof item.text === "string" && item.font !== undefined) texts.push({ text: item.text, bold: item.font.bold, y: item.mapToItem(null, 0, item.height / 2).y })
        Array.from(item.children).forEach(look)
      }
      if (list) look(list)
      return JSON.stringify(texts)
    }
    function testLeaveBox(`)
	return s
}

// rimokonIs changes the fixture that stands in for the program, and castIs the one for the caster.
func (s *person) rimokonIs(from, to string) { s.t.Helper(); s.fixtureIs("bin/rimokon", from, to) }
func (s *person) castIs(from, to string)    { s.t.Helper(); s.fixtureIs("cast", from, to) }

func (s *person) fixtureIs(name, from, to string) {
	s.t.Helper()
	text, err := os.ReadFile(filepath.Join(s.home, name))
	if err != nil || strings.Count(string(text), from) != 1 {
		s.t.Fatalf("not one %q in the fixture (%v)", from, err)
	}
	s.write(name, strings.Replace(string(text), from, to, 1), 0755)
}

const pipeReady = `{"ready":true,"pad":"pointer"}`

// pipeSays has the TV's pipe say this when it's ready.
func (s *person) pipeSays(ready string) { s.t.Helper(); s.rimokonIs(pipeReady, ready) }

// pipeReads begins what the pipe does with each line that it's sent.
const pipeReads = "while IFS= read -r line; do\n"

// pipeFails has every pipe to the TV end at once, and say why: with 78, which v0.13 stopped at, and which
// is an exit code like any other.
func (s *person) pipeFails(why string) {
	s.t.Helper()
	s.rimokonIs("echo '"+pipeReady+"'", `echo "`+why+`" >&2; exit 78`)
}

// opens starts the window, and waits until it can be used.
func (s *person) opens(env ...string) {
	s.t.Helper()
	// Words come up over a box to type in as on a desktop, which the platform without a screen leaves out
	s.start(s.at, append(env, "QT_QUICK_CONTROLS_HOVER_ENABLED=1")...)
	s.device = s.waitFor("the window", func(state appState) bool {
		return state.Connected || state.Speaker != "" || s.at == "cast" && state.CanControlTV
	})
	s.until("the window has the keyboard", func() bool { out, err := s.ipc("testFront", s.at); return err == nil && out == "true" })
	s.lines, s.started = len(s.sent()), len(s.ran())
}

func (s *person) done(args ...string) {
	s.t.Helper()
	if out, err := s.ipc(args...); err != nil || out != "done" {
		s.t.Fatalf("%q: %q (%v)\n%s", args, out, err, s.log())
	}
}

func (s *person) types(keys string) { s.t.Helper(); s.done("testType", s.at, keys) }

// pastes puts these words into the box that has the keyboard, in place of what it has.
func (s *person) pastes(words string) { s.t.Helper(); s.done("testPaste", s.at, words) }

// looksWith is what the window shows with each of these in the box that has the keyboard.
func (s *person) looksWith(words []string) []looked {
	s.t.Helper()
	var all []looked
	for some := range slices.Chunk(words, 10) { // what one call answers has a limit
		asked, err := json.Marshal(map[string]any{"words": some}) // qs takes an array apart
		if err != nil {
			s.t.Fatal(err)
		}
		var looks []looked
		out, err := s.ipc("testPastes", s.at, string(asked))
		if err != nil || json.Unmarshal([]byte(out), &looks) != nil || len(looks) != len(some) {
			s.t.Fatalf("%d looks at %d: %s (%v)\n%s", len(looks), len(some), out, err, s.log())
		}
		all = append(all, looks...)
	}
	return all
}

// closes sees that this closes the window, and the app with it.
func (s *person) closes(args ...string) {
	s.t.Helper()
	_, _ = s.ipc(args...) // the window goes before it can answer
	s.waitExit()
}

func (s *person) clicks(c control) {
	s.t.Helper()
	s.done("testClick", s.at, fmt.Sprint(c.X), fmt.Sprint(c.Y))
}

// asksItself is what the app runs without being told to.
var asksItself = regexp.MustCompile(`^(status|apps|log|library list|tv pipe|cast (watch|videos|thumbs))\b`)

// ran is every command so far that somebody asked for, without the program and the device.
func (s *person) ran() []string {
	var all []string
	for _, line := range strings.Split(s.calls(), "\n") {
		words := strings.Fields(line)
		if len(words) > 0 && words[0] == "rimokon" {
			words = words[1:]
		}
		if len(words) > 1 && (words[0] == "-t" || words[0] == "-s") {
			words = words[2:]
		}
		if text := strings.Join(words, " "); text != "" && words[0] != "pipe<" && !asksItself.MatchString(text) {
			all = append(all, text)
		}
	}
	return all
}

// sent is every line that the TV was sent so far.
func (s *person) sent() []string {
	b, _ := os.ReadFile(filepath.Join(s.home, "keys-living_room"))
	lines := strings.Split(string(b), "\n")
	return lines[:len(lines)-1]
}

// told is what the TV was sent since the last look.
func (s *person) told() string {
	s.t.Helper()
	if s.at == "cast" { // which has no line to it
		return strings.Join(s.sent(), ", ")
	}
	if s.device.Speaker != "" {
		s.nothingForATV()
		return ""
	}
	s.marks++
	mark := fmt.Sprint("mark ", s.marks)
	s.done("testMark", fmt.Sprint(s.marks))
	at := -1
	s.until(mark, func() bool { at = slices.Index(s.sent(), mark); return at >= 0 })
	got := s.sent()[min(s.lines, at):at]
	s.lines = at + 1
	return strings.Join(got, ", ")
}

// withJobs has the fixture keep what its commands are given on their stdin. Held, each goes on, and says
// what the test has it say, until the test ends it.
func (s *person) withJobs(held bool) {
	s.t.Helper()
	const first = "case \"$*\" in\n  \"status --json\""
	s.rimokonIs(first, `case "$*" in log*) ;; *--stdin)
  n=1; until (set -C; printf '%s\n' "$*" > "$HOME/job-$n") 2>/dev/null; do n=$((n+1)); done
  cat >> "$HOME/job-$n"; : > "$HOME/job-$n-given"
  line=1; while [ -e "$HOME/hold-jobs" ] && [ ! -e "$HOME/job-$n-over" ] || [ -e "$HOME/job-$n-line-$line" ]; do
    if [ -e "$HOME/job-$n-line-$line" ]; then cat "$HOME/job-$n-line-$line"; line=$((line+1)); else sleep 0.05; fi
  done
  if [ -e "$HOME/job-$n-over" ]; then read -r code why < "$HOME/job-$n-over"; [ -z "$why" ] || echo "$why" >&2; exit "$code"; fi
  exit 0 ;;
esac
`+first)
	if held {
		s.write("hold-jobs", "", 0600)
	}
}

// job is a command that was given something on its stdin.
type job struct {
	s              *person
	name           string
	lines          int
	command, given string
}

// job is the next of them, once it was given everything: it waits for the end of its stdin.
func (s *person) job() *job {
	s.t.Helper()
	s.jobs++
	j := &job{s: s, name: fmt.Sprint("job-", s.jobs)}
	s.until("a command that was given something, to its end", func() bool { return s.exists(j.name + "-given") })
	b, err := os.ReadFile(filepath.Join(s.home, j.name))
	if err != nil {
		s.t.Fatal(err)
	}
	j.command, j.given, _ = strings.Cut(string(b), "\n")
	s.started = len(s.ran())
	return j
}

func (j *job) tell(what, text string) {
	j.s.t.Helper()
	j.s.write("new", text+"\n", 0600)
	if err := os.Rename(filepath.Join(j.s.home, "new"), filepath.Join(j.s.home, j.name+what)); err != nil { // whole at once
		j.s.t.Fatal(err)
	}
}

// says has it say this line.
func (j *job) says(line string) {
	j.s.t.Helper()
	j.lines++
	j.tell(fmt.Sprint("-line-", j.lines), line)
}

// ends has it end with this exit code, and a failure with why.
func (j *job) ends(code int, why string) { j.s.t.Helper(); j.tell("-over", fmt.Sprint(code, " ", why)) }
