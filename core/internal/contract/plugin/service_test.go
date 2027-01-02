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
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// aService is the Service.qml of the Linux app or of the bar's widget, as it is, in a Quickshell of
// its own. A stand-in is the program that it runs, and the test is the windows: it calls the service
// and reads it, in JavaScript.
type aService struct {
	t       *testing.T
	folder  qmlFolder
	home    *contract.Home
	qs      string
	env     []string
	ended   chan error     // closed once Quickshell has quit
	answers []string       // the stand-in's, the newest first
	tv, all map[string]any // the status that it gives: of the TV, and the rest
	nth     int            // of the status, to tell one from the next
	let     int            // how many that waited went on
}

// The program. What it was asked goes to ran, and what the log was given to logged.
// One that stays waits until the test lets it go on.
const standIn = `cd "$HOME" || exit 99
stays() { echo >> stayed; read -r _ < go; }
if [ "$1" = log ]; then
  line=$(cat); printf '%s < %s\n' "$*" "$line" >> logged
  exit 0
fi
printf '%s\n' "$*" >> ran
. ./answers`

// inBoth runs a test on the app's service and on the widget's.
func inBoth(t *testing.T, test func(t *testing.T, s *aService)) {
	t.Helper()
	for _, folder := range folders() {
		t.Run(folder.name, func(t *testing.T) {
			t.Parallel()
			test(t, startService(t, folder))
		})
	}
}

func startService(t *testing.T, folder qmlFolder) *aService {
	t.Helper()
	qs, err := exec.LookPath("qs")
	needQML(t, err == nil, "needs Quickshell")
	s := &aService{t: t, folder: folder, qs: qs, home: contract.New(t),
		tv: map[string]any{"id": "den", "backend": "lg", "reachable": true, "on": true, "can_cast": true, "can_level": true, "volume": 12, "muted": false},
		all: map[string]any{"speaker": map[string]any{}, "scenes": []string{"movie"},
			"tvs": []map[string]any{{"id": "den", "kind": "lg", "host": "d", "default": true}, {"id": "bedroom", "kind": "lg", "host": "b"}}}}
	s.home.Stub("rimokon", standIn)
	if err := syscall.Mkfifo(s.home.Path("go"), 0o600); err != nil {
		t.Fatal(err)
	}
	mkdir(t, s.home.Path("shell"))
	s.link(contract.Repo("apps", "linux", "Rimokon"), "shell/Rimokon")
	commons := contract.Repo("apps", "linux", "Rimokon") // the words in both languages, and how a number is written
	if folder.name == "bar" {
		_, omarchy, _ := omarchyShell(t)
		commons = filepath.Join(omarchy, "shell", "Commons")
	}
	s.link(commons, "shell/Commons")
	s.link(folder.path, "shell/Tried")
	s.home.File("shell/shell.qml", `import QtQuick
import Quickshell
import Quickshell.Io
import "Tried" as Tried
ShellRoot {
  Tried.Service { id: service }
  function timers() { return Array.from(service.data).filter(it => it.triggered !== undefined && it.running) }
  function processes() { return Array.from(service.data).filter(it => it.command !== undefined) }
  // What one waits for that goes off once, in ms
  function waits() { return timers().filter(it => !it.repeat).map(it => it.interval) }
  // So much time goes by at once: each timer that's due by then goes off, the earliest first
  function after(ms) {
    timers().filter(it => it.interval <= ms).sort((a, b) => a.interval - b.interval)
      .forEach(it => { if (!it.repeat) it.stop(); it.triggered() })
  }
  IpcHandler {
    target: "test"
    function js(code: string): string {
      try { let it = eval(code); return it === undefined ? "" : JSON.stringify(it) } catch (e) { return "threw " + e }
    }
  }
}
`, 0o600)
	s.says()
	s.env = append(privateEnv(s.home.Dir, s.home.Path("bin")), "QT_QPA_PLATFORM=offscreen", "LANG=C.UTF-8", "NO_COLOR=1")
	s.start()
	s.until("service.loaded && service.canControlTV", true)
	return s
}

func (s *aService) link(from, to string) {
	s.t.Helper()
	if err := os.Symlink(from, s.home.Path(to)); err != nil {
		s.t.Fatal(err)
	}
}

func (s *aService) start() {
	s.t.Helper()
	out, err := os.Create(s.home.Path("qs.log"))
	if err != nil {
		s.t.Fatal(err)
	}
	cmd := exec.Command(s.qs, "-p", s.home.Path("shell"))
	cmd.Env, cmd.Dir = s.env, s.home.Dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdout, cmd.Stderr = out, out
	err = cmd.Start()
	_ = out.Close()
	if err != nil {
		s.t.Fatal(err)
	}
	s.ended = make(chan error)
	go func() { _ = cmd.Wait(); close(s.ended) }()
	s.t.Cleanup(func() {
		if !s.quit() {
			s.t.Error("Quickshell didn't quit")
		}
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // with one that still stays
		<-s.ended
		for line := range strings.Lines(s.out()) {
			if strings.Contains(line, "Error") || strings.Contains(line, "non-existent") {
				s.t.Error(line)
			}
		}
	})
}

// quit ends Quickshell, as the last window of the app does, and says whether it went.
func (s *aService) quit() bool {
	select {
	case <-s.ended:
		return true
	default:
	}
	_, _ = s.ask("Qt.quit()") // it goes before it can answer
	select {
	case <-s.ended:
		return true
	case <-time.After(10 * time.Second):
		return false
	}
}

// out is what Quickshell said so far.
func (s *aService) out() string {
	text, _ := os.ReadFile(s.home.Path("qs.log"))
	return string(text)
}

// puts writes a file of the stand-in's whole at once, as it may be reading it.
func (s *aService) puts(name, text string) {
	s.t.Helper()
	path := s.home.Path(name)
	write(s.t, path+".new", text, 0o600)
	if err := os.Rename(path+".new", path); err != nil {
		s.t.Fatal(err)
	}
}

// says has the stand-in give the status as it is now, another than the one before.
func (s *aService) says() {
	s.t.Helper()
	s.nth++
	s.puts("status", s.status())
	s.puts("answers", "case \"$*\" in\n"+strings.Join(s.answers, "")+"*'status --json'*) cat status ;;\nesac\n")
}

func (s *aService) status() string {
	s.t.Helper()
	s.all["tv"], s.all["setup"] = s.tv, map[string]any{"configured": true, "nth": s.nth}
	return s.json(s.all)
}

// answer has the stand-in do this, in sh, when it's asked for what the pattern matches.
func (s *aService) answer(pattern, do string) {
	s.t.Helper()
	s.answers = append([]string{pattern + ") " + do + " ;;\n"}, s.answers...)
	s.says()
}

// refuses has it fail, with these last words.
func (s *aService) refuses(pattern, why string) {
	s.t.Helper()
	s.answer(pattern, "echo 'not the last line' >&2; echo '"+why+"' >&2; exit 1")
}

// holds has it stay with this until the test lets it go on.
func (s *aService) holds(pattern string) { s.t.Helper(); s.answer(pattern, "stays") }

func (s *aService) letsGo() {
	s.t.Helper()
	s.let++ // not the one before, which may still be there for a moment
	var at *os.File
	s.waitFor("command that waits", func() bool {
		if len(s.lines("stayed")) < s.let {
			return false
		}
		var err error
		at, err = os.OpenFile(s.home.Path("go"), os.O_WRONLY|syscall.O_NONBLOCK, 0) // there must be one that reads
		return err == nil
	})
	if _, err := at.WriteString("on\n"); err != nil {
		s.t.Error(err)
	}
	if err := at.Close(); err != nil {
		s.t.Error(err)
	}
}

func (s *aService) ask(code string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if strings.HasPrefix(code, "[") {
		code = "(" + code + ")" // or the call takes the list apart, as more arguments
	}
	cmd := exec.CommandContext(ctx, s.qs, "-p", s.home.Path("shell"), "ipc", "call", "test", "js", code)
	cmd.Env = s.env
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// js runs this where the service is, and is its value as JSON.
func (s *aService) js(code string) string {
	s.t.Helper()
	out, err := s.ask(code)
	if err != nil || strings.HasPrefix(out, "threw ") {
		s.t.Fatalf("%s: %s (%v)\n%s", code, out, err, s.out())
	}
	return out
}

func (s *aService) json(value any) string {
	s.t.Helper()
	var text bytes.Buffer
	to := json.NewEncoder(&text)
	to.SetEscapeHTML(false)
	if err := to.Encode(value); err != nil {
		s.t.Fatal(err)
	}
	return strings.TrimSpace(text.String())
}

func (s *aService) is(code string, want any) {
	s.t.Helper()
	if got := s.js(code); got != s.json(want) {
		s.t.Errorf("%s is %s, want %s", code, got, s.json(want))
	}
}

func (s *aService) until(code string, want any) {
	s.t.Helper()
	got := ""
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if got, _ = s.ask(code); got == s.json(want) {
			return
		}
	}
	s.t.Fatalf("%s stays %s, want %s\n%s", code, got, s.json(want), s.out())
}

// comes has one more status read, as tv and all have it.
func (s *aService) comes() {
	s.t.Helper()
	s.says()
	s.until("service.refresh(); service.setup.nth", s.nth)
}

// statusComes has one more status read, with these changes to what it says of the TV.
func (s *aService) statusComes(changes map[string]any) {
	s.t.Helper()
	for name, value := range changes {
		s.tv[name] = value
	}
	s.comes()
}

// word is what the service says for this key, in English.
func (s *aService) word(key string) string {
	s.t.Helper()
	text, ok := s.folder.catalog(s.t, "en")[key].(string)
	if !ok {
		s.t.Fatalf("no words for %s", key)
	}
	return text
}

func (s *aService) lines(name string) []string {
	s.t.Helper()
	text, err := os.ReadFile(s.home.Path(name))
	if err != nil && !os.IsNotExist(err) {
		s.t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(text), "\n"), "\n")
}

// ran is what the program was asked so far, without the questions that the service asks by itself
// and without the TV it's for.
func (s *aService) ran() []string {
	s.t.Helper()
	var asked []string
	for _, line := range s.lines("ran") {
		line = strings.TrimPrefix(line, "-t =den ")
		if line != "" && !strings.Contains(line, "status --json") && !strings.Contains(line, "apps --json") && line != "mpris" {
			asked = append(asked, line)
		}
	}
	return asked
}

var toTheLog = regexp.MustCompile(`^log plugin ([A-Z]+) --stdin < (?:rimokon )?(.*)$`)

// logged is what went into the program's log so far, without the program's name. What a line says
// is given on stdin: the arguments have only its level.
func (s *aService) logged() []string {
	s.t.Helper()
	var all []string
	for _, line := range s.lines("logged") {
		if line == "" {
			continue
		}
		m := toTheLog.FindStringSubmatch(line)
		if m == nil {
			s.t.Fatalf("the log was given %q", line)
		}
		all = append(all, m[1]+" "+m[2])
	}
	return all
}

func (s *aService) waitFor(what string, here func() bool) {
	s.t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if here() {
			return
		}
	}
	s.t.Fatalf("no %s: it ran %q and logged %q\n%s", what, s.ran(), s.logged(), s.out())
}

func (s *aService) isLogged(line string) {
	s.t.Helper()
	s.waitFor(fmt.Sprintf("%q in the log", line), func() bool { return slices.Contains(s.logged(), line) })
}

// What can be asked of the service that may fail: how the windows ask, and what it runs. A jump and a
// video are the caster's, which is a part of the app.
type deed struct{ does, runs string }

func (s *aService) deeds() []deed {
	all := []deed{{"service.setTvPower(false)", "tv off"}, {"service.toggleMute()", "mute"}}
	if s.folder.name == "app" {
		all = append(all, deed{`service.castCmd(["seek", "+10"])`, "cast seek +10"}, deed{`service.castCmd(["next"])`, "cast next"}, deed{`service.playYouTubeLink("https://youtu.be/abcdefghijk")`, "tv youtube --stdin"})
	}
	return all
}

// Why something failed is said for 8 s, whatever the TV's status says in the meantime, and no longer.
func TestWhyItFailedStaysToBeRead(t *testing.T) {
	inBoth(t, func(t *testing.T, s *aService) {
		stays := func(why string) {
			t.Helper()
			s.until("service.lastError", why)
			s.statusComes(nil)
			s.is("service.lastError", why)
			s.is("after(7000); service.lastError", why)
			s.statusComes(nil)
			s.is("service.lastError", why)
			s.is("after(9000); service.lastError", "")
		}
		for i, deed := range s.deeds() {
			why := fmt.Sprintf("reason %d", i+1)
			s.refuses("*'"+deed.runs+"'", why)
			s.js(deed.does)
			stays(why)
		}
		if s.folder.name == "app" { // what has two lines isn't even tried
			s.js(`service.castInput(["play"], ["a film\nof two lines"])`)
			stays(s.word("service.castLineBreak"))
		}
	})
}

// What was pressed next takes the place of what failed before, also in how long it's said.
func TestTheNextOneClearsWhatFailed(t *testing.T) {
	inBoth(t, func(t *testing.T, s *aService) {
		const why = "the scene failed"
		s.refuses("*movie", why)
		next := s.deeds()
		if s.folder.name == "app" {
			next = append(next, deed{`service.castInput(["play"], ["https://films.test/a.mp4"])`, "cast play --stdin"})
		}
		for _, deed := range next {
			s.js(`service.runScene("movie")`)
			s.until("service.lastError", why)
			s.is(deed.does+"; service.lastError", "")
			s.waitFor(deed.runs, func() bool { return slices.Contains(s.ran(), deed.runs) })
			// A status that couldn't be read is forgotten with the next one that can: nothing holds it,
			// no exit code either (v0.13 stopped its work in the background after a 78)
			s.answer("*'status --json'*", "exit 78")
			s.until("service.refresh(); service.lastError", s.word("service.statusFailed"))
			s.answers = s.answers[1:]
			s.statusComes(nil)
			s.is("service.lastError", "")
		}
	})
}

// A command may do its work, but not all that it was asked for: an app opens, without its startup volume (#789). What it
// warns of is said as why something failed is, for as long as it takes to read, and nothing failed then.
func TestWhatACommandWarnsOfStaysToBeRead(t *testing.T) {
	const netflix = "opened Netflix, but couldn't set its startup volume (20): the TV doesn't say its volume"
	const shahid = "opened Shahid, but couldn't set its startup volume: the TV went to 18 instead"
	inBoth(t, func(t *testing.T, s *aService) {
		said := func() {
			t.Helper()
			s.js(`service.runScene("movie")`)
			s.until("[service.lastError, service.warns]", []any{netflix + "\n" + shahid, true})
		}
		s.answer("*movie", `echo "rimokon: warning: `+netflix+`" >&2; echo "rimokon: den goes on" >&2; echo "rimokon: warning: `+shahid+`" >&2`)
		said()
		s.statusComes(nil)
		s.is("after(10000); service.lastError", netflix+"\n"+shahid)
		s.is("after(20000); [service.lastError, service.warns]", []any{"", false})

		// A refusal takes its place, and so does a command that has nothing to say
		said()
		s.refuses("*'mute'", "no sound")
		s.js("service.toggleMute()")
		s.until("[service.lastError, service.warns]", []any{"no sound", false})
		said()
		s.is(`service.setTvPower(false); service.lastError`, "")
		s.waitFor("tv off", func() bool { return slices.Contains(s.ran(), "tv off") })

		// A move says it where it says how it went
		s.until("service.busy", false)
		s.answer("*'move =bedroom'", `echo "Moving playback…"; echo "Netflix is open there. den is paused."; echo "rimokon: warning: `+netflix+`" >&2`)
		s.js(`service.moveTo("bedroom")`)
		s.until("[service.moveSaid, service.moveFailed, service.lastError]", []any{"Netflix is open there. den is paused.\n" + netflix, false, ""})
		if logged := s.logged(); slices.ContainsFunc(logged, func(line string) bool { return strings.Contains(line, "movie") || strings.Contains(line, "move") }) {
			t.Errorf("what worked is in the log as a failure: %q", logged)
		}
	})
}

// A jump may be refused, which the window says. Anything else that the caster is told goes on by itself,
// also when the last window closes with it.
func TestTheCasterHearsWhatItsToldLast(t *testing.T) {
	t.Parallel()
	s := startService(t, folders()[1]) // the widget has no caster
	s.answer("*'cast stop'", "stays; echo stopped >> ran; exit 1")
	s.js(`service.castCmd(["stop"])`)
	s.waitFor("cast stop", func() bool { return slices.Contains(s.ran(), "cast stop") })
	if !s.quit() {
		t.Fatal("Quickshell didn't quit")
	}
	s.letsGo()
	s.waitFor("end of it", func() bool { return slices.Contains(s.ran(), "stopped") })
}

// A newer failure isn't cleared when the older one's time is over.
func TestAnOlderFailuresTimeLeavesANewerOneBe(t *testing.T) {
	inBoth(t, func(t *testing.T, s *aService) {
		for i, deed := range s.deeds() {
			why := fmt.Sprintf("reason %d", i+1)
			s.refuses("*'"+deed.runs+"'", why)
			s.js(deed.does)
			s.until("service.lastError", why)
			s.answer("*'status --json'*", "echo 'a private word' >&2; exit 1")
			failed := s.word("service.statusFailed")
			s.until("service.refresh(); service.lastError", failed)
			s.is("after(9000); service.lastError", failed)
			s.answers = s.answers[1:]
			s.statusComes(nil)
		}
	})
}
