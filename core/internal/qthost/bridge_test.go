package qthost

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/ws"
)

// window is the window's end of a bridge, in a test's hand.
type window struct {
	t      *testing.T
	conn   *ws.Conn
	bridge *bridge
	warned chan string
	app    string
}

// openBridge is a bridge with a window on it, for an app in a folder of its own. The programs it can run are this test
// binary as rimokon.
func openBridge(t *testing.T) *window {
	t.Helper()
	dir := t.TempDir()
	standIn(t, dir, "rimokon")
	d := openDoor(t)
	c, err := ws.Dial(context.Background(), "ws://"+d.address()+"/"+d.word)
	if err != nil {
		t.Fatal(err)
	}
	w := &window{t: t, conn: c, warned: make(chan string, 100), app: filepath.Join(dir, "app")}
	if err := os.Mkdir(w.app, 0o700); err != nil {
		t.Fatal(err)
	}
	w.bridge = newBridge(<-d.window, w.app, func(word string) bool { return word == "movie" }, filepath.Join(dir, "state", "remote.json"),
		func(format string, args ...any) { w.warned <- fmt.Sprintf(format, args...) })
	over := make(chan struct{})
	go func() { w.bridge.listen(); close(over) }()
	t.Cleanup(func() {
		c.Abort()
		<-over
		w.bridge.end()
	})
	return w
}

// standIn puts this test binary on the PATH by another name, and nothing else.
func standIn(t *testing.T, dir string, names ...string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if err := os.Symlink(self, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("GORACE", "atexit_sleep_ms=0") // or each of them waits a second as it ends
}

func (w *window) say(m message) {
	w.t.Helper()
	text, err := json.Marshal(m)
	if err == nil {
		err = w.conn.Send(string(text))
	}
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *window) run(id int, argv ...string) {
	w.t.Helper()
	w.say(message{Say: "run", ID: id, Argv: argv, Stdin: true})
}

// hear is what the bridge says next.
func (w *window) hear() message {
	w.t.Helper()
	w.conn.NetConn().SetReadDeadline(time.Now().Add(20 * time.Second))
	text, err := w.conn.Recv()
	var m message
	if err == nil {
		err = json.Unmarshal([]byte(text), &m)
	}
	if err != nil {
		w.t.Fatalf("the bridge: %v", err)
	}
	return m
}

// expect is the next message, which must be of this kind and about this program.
func (w *window) expect(say string, id int) message {
	w.t.Helper()
	m := w.hear()
	if m.Say != say || m.ID != id {
		w.t.Fatalf("got %+v, want %s of %d", m, say, id)
	}
	return m
}

// all is what a program said on one stream until it ended, and how.
func (w *window) all(id int) (out, errs string, end message) {
	w.t.Helper()
	for {
		switch m := w.hear(); {
		case m.ID != id:
			w.t.Fatalf("%+v isn't of %d", m, id)
		case m.Say == "out":
			out += m.Text
		case m.Say == "err":
			errs += m.Text
		default:
			return out, errs, m
		}
	}
}

func TestAProgramIsToldOfInOrder(t *testing.T) {
	w := openBridge(t)
	w.run(7, "rimokon", "cast", "say", "done\n")
	if m := w.expect("started", 7); m.PID <= 0 {
		t.Errorf("no process: %+v", m)
	}
	if out, errs, end := w.all(7); out != "done\n" || errs != "and an error" || end.Say != "ended" || end.Code != 3 || end.Killed {
		t.Errorf("%q, %q, %+v", out, errs, end)
	}
}

func TestAProgramReadsWhatTheWindowWrites(t *testing.T) {
	w := openBridge(t)
	w.run(1, "rimokon", "cast", "echo")
	w.expect("started", 1)
	long := strings.Repeat("a long line\n", 100_000) // more than a pipe holds
	w.say(message{Say: "write", ID: 1, Text: "first\n"})
	w.say(message{Say: "write", ID: 1, Text: long})
	w.say(message{Say: "close", ID: 1})
	w.say(message{Say: "write", ID: 1, Text: "too late"})
	if out, _, end := w.all(1); out != "first\n"+long || end.Code != 0 {
		t.Errorf("%d bytes came back, and %+v", len(out), end)
	}
	w.say(message{Say: "write", ID: 1, Text: "it has ended"}) // and nothing comes of it
	w.say(message{Say: "stop", ID: 1})
	w.run(2, "rimokon", "cast", "say", "")
	w.expect("started", 2)
}

// A program without an input has an empty one, and doesn't wait for the window.
func TestAProgramWithoutAnInput(t *testing.T) {
	w := openBridge(t)
	w.say(message{Say: "run", ID: 1, Argv: []string{"rimokon", "cast", "echo"}})
	w.expect("started", 1)
	w.say(message{Say: "write", ID: 1, Text: "nobody reads this"})
	if out, _, end := w.all(1); out != "" || end.Code != 0 {
		t.Errorf("%q, %+v", out, end)
	}
}

// One that reads nothing holds up nobody else, and doesn't fill the memory.
func TestAProgramThatReadsNothing(t *testing.T) {
	w := openBridge(t)
	w.run(1, "rimokon", "cast", "deaf")
	w.expect("started", 1)
	w.expect("out", 1)
	part := strings.Repeat("x", maxInput/4)
	for range 3 {
		w.say(message{Say: "write", ID: 1, Text: part})
	}
	w.run(2, "rimokon", "cast", "say", "")
	w.expect("started", 2)
	w.all(2)
	w.say(message{Say: "write", ID: 1, Text: part})
	w.say(message{Say: "write", ID: 1, Text: part})
	if m := w.expect("ended", 1); !m.Killed {
		t.Errorf("%+v", m)
	}
	if why := <-w.warned; !strings.Contains(why, "reads nothing") {
		t.Errorf("warned %q", why)
	}
}

func TestStopAsksAndKillMakesIt(t *testing.T) {
	w := openBridge(t)
	w.run(1, "rimokon", "cast", "deaf")
	w.expect("started", 1)
	w.expect("out", 1)
	w.say(message{Say: "stop", ID: 1})
	if m := w.expect("ended", 1); m.Code != int(syscall.SIGTERM) || !m.Killed {
		t.Errorf("stopped: %+v", m)
	}
	w.run(2, "rimokon", "cast", "stubborn")
	w.expect("started", 2)
	w.expect("out", 2)
	w.say(message{Say: "stop", ID: 2}) // it doesn't listen
	w.say(message{Say: "kill", ID: 2})
	if m := w.expect("ended", 2); m.Code != int(syscall.SIGKILL) || !m.Killed {
		t.Errorf("killed: %+v", m)
	}
}

func TestACharacterComesWhole(t *testing.T) {
	w := openBridge(t)
	w.run(1, "rimokon", "cast", "halves")
	w.expect("started", 1)
	if out, _, _ := w.all(1); out != "a\u2068é\u2069😀" {
		t.Errorf("%q", out)
	}
	w.run(2, "rimokon", "cast", "bytes")
	w.expect("started", 2)
	if out, _, end := w.all(2); out != "a\ufffdb\ufffd" || end.Code != 0 {
		t.Errorf("what is no text: %q, %+v", out, end)
	}
}

// Something that a program left running has its output open. The program has ended all the same.
func TestAProgramThatLeavesSomethingBehind(t *testing.T) {
	w := openBridge(t)
	w.run(1, "rimokon", "cast", "leave")
	w.expect("started", 1)
	out, _, end := w.all(1)
	pid, _ := strconv.Atoi(strings.TrimSpace(strings.ReplaceAll(out, "ready", "")))
	if pid > 0 {
		syscall.Kill(pid, syscall.SIGKILL)
	}
	if pid == 0 || end.Say != "ended" || end.Code != 0 {
		t.Errorf("%q, %+v", out, end)
	}
}

func TestWhatCantBeStarted(t *testing.T) {
	w := openBridge(t)
	for _, tc := range []struct {
		name string
		m    message
		why  string
	}{
		{"not there", message{Argv: []string{"zenity", "--file-selection"}}, "Process failed to start"},
		{"not the windows' to run", message{Argv: []string{"cat", "/etc/passwd"}}, "may not run cat"},
		{"by its path", message{Argv: []string{"/bin/rimokon", "cast", "say"}}, "may not run rimokon"},
		{"nothing", message{}, "may not run nothing"},
		{"with a variable that isn't the windows' to set", message{Argv: []string{"rimokon", "cast", "say", ""}, Env: map[string]string{"LD_PRELOAD": "x"}}, "may not set LD_PRELOAD"},
		{"with a variable by its old name", message{Argv: []string{"rimokon", "cast", "say", ""}, Env: map[string]string{"BEAM_PRESS": "1x1"}}, "may not set BEAM_PRESS"},
	} {
		tc.m.Say, tc.m.ID = "run", 9
		w.say(tc.m)
		w.expect("missing", 9)
		if why := <-w.warned; !strings.Contains(why, tc.why) {
			t.Errorf("%s: warned %q", tc.name, why)
		}
	}
	for _, name := range []string{"RIMOKON_NO_PAIRING", "RIMOKON_PRESS"} {
		w.say(message{Say: "run", ID: 10, Argv: []string{"rimokon", "cast", "env", name}, Env: map[string]string{name: "1"}})
		w.expect("started", 10)
		if out, _, _ := w.all(10); out != "1" {
			t.Errorf("its own variable %s: %q", name, out)
		}
	}
	// A number is one program's until that has ended
	w.run(11, "rimokon", "cast", "deaf")
	w.expect("started", 11)
	w.expect("out", 11)
	w.run(11, "rimokon", "cast", "say", "")
	w.expect("missing", 11)
	w.say(message{Say: "stop", ID: 11})
	w.expect("ended", 11)
}

func TestADetachedProgramOutlivesTheWindow(t *testing.T) {
	w := openBridge(t)
	dir := t.TempDir()
	waits, result := filepath.Join(dir, "waits"), filepath.Join(dir, "result")
	if err := os.WriteFile(waits, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w.say(message{Say: "detach", Argv: []string{"rimokon", "cast", "write", waits, result}})
	w.say(message{Say: "detach", Argv: []string{"cat", "/etc/passwd"}})
	if why := <-w.warned; !strings.Contains(why, "may not run cat") {
		t.Errorf("warned %q", why)
	}
	w.conn.Abort()
	w.bridge.end()
	if err := os.Remove(waits); err != nil {
		t.Fatal(err)
	}
	until(t, "the detached program", func() bool { _, err := os.Stat(result); return err == nil })
}

// One that reads has the end of its input to end by, after what the window had still to tell it.
func TestAProgramThatReadsEndsByItself(t *testing.T) {
	w := openBridge(t)
	w.run(1, "rimokon", "cast", "echo")
	w.expect("started", 1)
	w.say(message{Say: "write", ID: 1, Text: "the last key"})
	w.say(message{Say: "kill", ID: 1})
	if out, _, end := w.all(1); out != "the last key" || end.Code != 0 || end.Killed {
		t.Errorf("%q, %+v", out, end)
	}
}

// The window goes, and the programs it had running with it, also one that doesn't want to.
func TestTheProgramsEndWithTheWindow(t *testing.T) {
	w := openBridge(t)
	w.run(1, "rimokon", "cast", "deaf")
	a := w.expect("started", 1).PID
	w.expect("out", 1)
	w.run(2, "rimokon", "cast", "stubborn")
	b := w.expect("started", 2).PID
	w.expect("out", 2)
	w.bridge.end()
	for _, pid := range []int{a, b} {
		if err := syscall.Kill(pid, 0); err == nil {
			t.Errorf("%d still runs", pid)
		}
	}
	w.say(message{Say: "run", ID: 3, Argv: []string{"rimokon", "cast", "deaf"}}) // it asked before it heard
	<-w.warned
}

func TestTheWindowHearsThatAFileHasChanged(t *testing.T) {
	w := openBridge(t)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	dir := t.TempDir()
	old := time.Now().Add(-time.Hour)
	write := func(name, text string, at time.Time) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		return path
	}
	settled, fresh, missing := write("settled", "a", old), write("fresh", "a", time.Now()), filepath.Join(dir, "missing")
	go w.bridge.look(ctx)
	w.say(message{Say: "watch", Path: settled})
	w.say(message{Say: "watch", Path: fresh})
	if m := w.hear(); m.Say != "changed" || m.Path != fresh { // it may have changed since the window read it
		t.Fatalf("%+v", m)
	}
	w.say(message{Say: "watch", Path: missing})
	w.run(1, "rimokon", "cast", "say", "") // once that has started, the files are watched
	w.expect("started", 1)
	w.all(1)
	write("settled", "b", old) // the same time and size, in the same file, is no change that can be seen: so another size
	write("settled", "bb", old)
	if m := w.hear(); m.Say != "changed" || m.Path != settled {
		t.Fatalf("%+v", m)
	}
	write("missing", "now", old)
	if m := w.hear(); m.Say != "changed" || m.Path != missing {
		t.Fatalf("%+v", m)
	}
	if err := os.Remove(settled); err != nil {
		t.Fatal(err)
	}
	if m := w.hear(); m.Say != "changed" || m.Path != settled {
		t.Fatalf("%+v", m)
	}
	w.say(message{Say: "unwatch", Path: missing})
	w.run(2, "rimokon", "cast", "say", "")
	w.expect("started", 2)
	w.all(2)
	if err := os.Remove(missing); err != nil {
		t.Fatal(err)
	}
	write("settled", "again", old)
	if m := w.hear(); m.Path != settled { // and nothing of the other before it
		t.Fatalf("%+v", m)
	}
}

func TestTheWindowSavesOneFile(t *testing.T) {
	w := openBridge(t)
	other := filepath.Join(t.TempDir(), "other.json")
	w.say(message{Say: "save", Path: other, Text: "{}"})
	if why := <-w.warned; !strings.Contains(why, "may not write") {
		t.Errorf("warned %q", why)
	}
	saves := w.bridge.saves
	for _, path := range []string{saves, filepath.Dir(saves) + "//remote.json"} { // as from XDG_STATE_HOME=~/state/
		w.say(message{Say: "save", Path: path, Text: `{"from":"` + path + `"}` + "\n"})
		until(t, "the file", func() bool { b, _ := os.ReadFile(saves); return string(b) == `{"from":"`+path+`"}`+"\n" })
	}
	if info, err := os.Stat(saves); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v, %v", info.Mode(), err)
	}
	if _, err := os.Stat(other); err == nil {
		t.Error("another file was written")
	}
}

// Two may ask at once, and each gets its own answer.
func TestTheWindowAnswersEachWhoAsks(t *testing.T) {
	w := openBridge(t)
	ask := func(function string) <-chan reply {
		answer := make(chan reply, 1)
		go func() { answer <- w.bridge.ask(context.Background(), call{"rimokon", function, []string{"a b", "c"}}) }()
		return answer
	}
	first := ask("one")
	one := w.hear()
	second := ask("two")
	two := w.hear()
	if one.Say != "call" || one.Target != "rimokon" || one.Function != "one" || strings.Join(one.Args, "+") != "a b+c" || two.Function != "two" {
		t.Fatalf("%+v, %+v", one, two)
	}
	w.say(message{Say: "refuse", ID: two.ID, Text: "no such function"})
	w.say(message{Say: "answer", ID: one.ID, Text: "done"})
	w.say(message{Say: "answer", ID: one.ID, Text: "twice"})
	if a, b := <-first, <-second; a != (reply{Text: "done"}) || b != (reply{Error: "no such function"}) {
		t.Errorf("%+v, %+v", a, b)
	}
	// One that gives up is told so, and its late answer is nobody else's
	ctx, giveUp := context.WithCancel(context.Background())
	giveUp()
	if r := w.bridge.ask(ctx, call{Function: "slow"}); r.Error == "" {
		t.Errorf("%+v", r)
	}
	slow := w.hear()
	third := ask("three")
	three := w.hear()
	w.say(message{Say: "answer", ID: slow.ID, Text: "late"})
	w.say(message{Say: "answer", ID: three.ID, Text: "ok"})
	if r := <-third; r.Text != "ok" {
		t.Errorf("%+v", r)
	}
	// Closed meanwhile
	fourth := ask("four")
	w.hear()
	w.bridge.end()
	if r := <-fourth; r.Error == "" {
		t.Errorf("%+v", r)
	}
	if r := w.bridge.ask(context.Background(), call{}); r.Error == "" {
		t.Errorf("after the end: %+v", r)
	}
}

// What makes no sense is passed over: the window goes on.
func TestAnOddMessageIsPassedOver(t *testing.T) {
	w := openBridge(t)
	for _, odd := range []string{"", "null", "[]", `"run"`, `{"say":7}`, `{"say":"dance"}`, `{"say":"write","id":99}`, `{"say":"answer","id":99}`} {
		if err := w.conn.Send(odd); err != nil {
			t.Fatal(err)
		}
	}
	w.run(1, "rimokon", "cast", "say", "")
	w.expect("started", 1)
}

// until waits for something that no message tells of.
func until(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !is(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("no %s in 20 seconds", what)
		}
	}
}
