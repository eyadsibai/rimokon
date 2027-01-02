package qthost

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
)

// home is a desktop for a run of the host as a program of its own, with a stand-in for Qt.
type home struct {
	t    *testing.T
	dir  string
	app  string
	says string // the file where the stand-in for Qt says what it did
}

func newHome(t *testing.T, how string) *home {
	t.Helper()
	dir, err := os.MkdirTemp("", "q") // short: a Unix socket's path has a limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	h := &home{t: t, dir: dir, app: filepath.Join(dir, "app & windows"), says: filepath.Join(dir, "qt-says")}
	for _, d := range []string{"bin", "run", "state", "config", filepath.Base(h.app)} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"shell.qml", "palette.qml"} {
		if err := os.WriteFile(filepath.Join(h.app, f), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	standIn(t, filepath.Join(dir, "bin"), "qml6", "rimokon")
	for name, value := range map[string]string{"HOME": dir, "XDG_RUNTIME_DIR": filepath.Join(dir, "run"), "XDG_STATE_HOME": filepath.Join(dir, "state"),
		"XDG_CONFIG_HOME": filepath.Join(dir, "config"), "QT_QPA_PLATFORM": "offscreen", "QT_STAND_IN": how, "QT_STAND_IN_SAYS": h.says,
		"DBUS_SESSION_BUS_ADDRESS": "unix:path=" + filepath.Join(dir, "no-bus"), "WAYLAND_DISPLAY": "", "DISPLAY": ""} {
		t.Setenv(name, value)
	}
	return h
}

// host runs the host with these words, and what it prints is the answer's.
func (h *home) host(words ...string) (code int, stdout, stderr string) {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var out, errs bytes.Buffer
	cmd := Command(ctx, words...)
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); cmd.ProcessState == nil {
		h.t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), out.String(), errs.String()
}

func (h *home) ask(words ...string) (code int, stdout, stderr string) {
	h.t.Helper()
	return h.host(append([]string{"-p", h.app, "ipc", "call", "rimokon"}, words...)...)
}

// open starts the app in the background, and closes it when the test ends.
func (h *home) open() {
	h.t.Helper()
	h.t.Cleanup(func() { h.ask("quit") })
	if code, out, errs := h.host("--no-duplicate", "--daemonize", "-p", h.app); code != 0 || out+errs != "" {
		h.t.Fatalf("exit %d: %s%s", code, out, errs)
	}
}

// pids are the processes that the stand-in has told of: what the window had running.
func (h *home) pids() []int {
	var all []int
	for _, line := range lines(h.says) {
		if text, ok := strings.CutPrefix(line, "pid "); ok {
			pid, _ := strconv.Atoi(text)
			all = append(all, pid)
		}
	}
	return all
}

// left are the files that the app has in its runtime folder.
func (h *home) left() []string {
	entries, _ := os.ReadDir(filepath.Join(h.dir, "run/rimokon-app"))
	var names []string
	for _, e := range entries {
		names = append(names, regexp.MustCompile(`[0-9a-f]{12}|[0-9]+$`).ReplaceAllString(e.Name(), "N"))
	}
	return names
}

func gone(pid int) bool { return syscall.Kill(pid, 0) != nil }

// The app opens in the background, answers others, and goes with its window, and with it all that it had running.
func TestTheAppOpensAnswersAndEnds(t *testing.T) {
	h := newHome(t, "")
	if code, _, _ := h.ask("state"); code != noCopy {
		t.Fatalf("before it's open: exit %d", code)
	}
	h.open()
	if code, out, errs := h.ask("state", "a b", `{"c":"'\n"}`); code != 0 || out != "a b+{\"c\":\"'\\n\"}\n" || errs != "" {
		t.Errorf("exit %d: %q %q", code, out, errs)
	}
	if code, _, errs := h.ask("dance"); code != 1 || errs != "rimokon-window: no such function\n" {
		t.Errorf("exit %d: %q", code, errs)
	}
	said := lines(h.says)
	plain := filepath.Join(h.app, adapter)
	if want := fmt.Sprintf("args -I %s %s -qwindowicon %s -- ", plain, filepath.Join(plain, startFile), filepath.Join(h.app, "icon.png")); !strings.HasPrefix(said[0], want) {
		t.Errorf("Qt was started with %q, not %q...", said[0], want)
	}
	page := "file://" + strings.ReplaceAll(h.app, " & ", "%20&%20") + "/shell.qml"
	if want := []string{"invitation -rw------- for " + page, "light 0"}; !slices.Equal(said[1:3], want) {
		t.Errorf("Qt said %q, not %q", said[1:3], want)
	}
	if names := h.left(); !slices.Equal(names, []string{"window-N.lock", "window-N.sock"}) {
		t.Errorf("in the runtime folder: %q", names)
	}
	pids := h.pids()
	if len(pids) != 1 || gone(pids[0]) {
		t.Fatalf("the window's program doesn't run: %v", pids)
	}
	if code, _, errs := h.ask("quit"); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	until(t, "end of the window's program", func() bool { return gone(pids[0]) })
	until(t, "end of the app", func() bool { code, _, _ := h.ask("state"); return code == noCopy })
	if names := h.left(); !slices.Equal(names, []string{"window-N.lock"}) {
		t.Errorf("left in the runtime folder: %q", names)
	}
	if log := h.log(); log != "" {
		t.Errorf("in the log: %s", log)
	}
}

func (h *home) log() string {
	all := ""
	files, _ := filepath.Glob(filepath.Join(h.dir, "state/*/*.log"))
	for _, file := range files {
		b, _ := os.ReadFile(file)
		all += string(b)
	}
	return all
}

// Who asks for something that closes the app gets the whole answer, though the window has gone by then.
func TestWhoClosesTheAppIsAnswered(t *testing.T) {
	h := newHome(t, "")
	h.open()
	socket, err := options{page: filepath.Join(h.app, "shell.qml"), shared: true}.place(".sock")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := reach(t.Context(), socket)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	long := strings.Repeat("a", 2<<20) // more than the socket holds
	if err := json.NewEncoder(conn).Encode(call{"rimokon", "quit", []string{long}}); err != nil {
		t.Fatal(err)
	}
	pids := h.pids()
	until(t, "the window has gone", func() bool { return gone(pids[0]) })
	time.Sleep(200 * time.Millisecond) // one that is slow to read it
	var answer reply
	if err := json.NewDecoder(conn).Decode(&answer); err != nil || answer.Error != "" || answer.Text != long {
		t.Errorf("%d bytes of the answer, %q (%v)", len(answer.Text), answer.Error, err)
	}
}

// Two who found no app start it at once, and both are told once it's open. There's one.
func TestTwoStartsAtOnceOpenOneApp(t *testing.T) {
	h := newHome(t, "")
	t.Cleanup(func() { h.ask("quit") })
	var both []*exec.Cmd
	for range 2 {
		cmd := Command(context.Background(), "--no-duplicate", "--daemonize", "-p", h.app)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		both = append(both, cmd)
	}
	for _, cmd := range both {
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	}
	if code, out, _ := h.ask("state", "here"); code != 0 || out != "here\n" {
		t.Errorf("exit %d: %q", code, out)
	}
	if n := strings.Count(strings.Join(lines(h.says), "\n"), "args "); n != 1 {
		t.Errorf("Qt was started %d times", n)
	}
}

// A copy that was killed leaves its socket. The next one opens all the same.
func TestAnAppThatWasKilledDoesntStopTheNext(t *testing.T) {
	h := newHome(t, "")
	app := Command(context.Background(), "-p", h.app)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	until(t, "app", func() bool { code, _, _ := h.ask("state", "a"); return code == 0 })
	pids := h.pids()
	app.Process.Kill()
	app.Wait()
	until(t, "end of the window, which has lost its bridge", func() bool { return slices.Contains(lines(h.says), "the bridge has gone") })
	for _, pid := range pids {
		syscall.Kill(pid, syscall.SIGKILL)
	}
	if code, _, _ := h.ask("state"); code != noCopy {
		t.Errorf("asked after that: exit %d", code)
	}
	h.open()
	if code, out, _ := h.ask("state", "again"); code != 0 || out != "again\n" {
		t.Errorf("exit %d: %q", code, out)
	}
}

// Why the windows don't open is said in words, with what to do about it.
func TestWhyTheWindowsDontOpen(t *testing.T) {
	for _, tc := range []struct{ how, want string }{
		{"no module", "Qt's module QtWebSockets isn't installed: " + installhint.QtHint()},
		{"no screen", "Qt can't show a window on this desktop: " + installhint.QtHint()},
		{"crash", "Qt couldn't load it. What it said is in the log: rimokon logs"},
		{"broken", "Qt couldn't load it. What it said is in the log: rimokon logs"},
	} {
		t.Run(tc.how, func(t *testing.T) {
			h := newHome(t, tc.how)
			if code, out, errs := h.host("--no-duplicate", "--daemonize", "-p", h.app); code != 1 || out != "" || errs != tc.want+"\n" {
				t.Errorf("exit %d, %q, %q", code, out, errs)
			}
			if names := h.left(); !slices.Equal(names, []string{"window-N.lock"}) {
				t.Errorf("left in the runtime folder: %q", names)
			}
			if log := h.log(); !strings.Contains(log, "the window didn't open") || tc.how == "broken" && !strings.Contains(log, "shell.qml:87 Type RemoteWindow unavailable") {
				t.Errorf("in the log: %s", log)
			}
			if code, _, _ := h.ask("state"); code != noCopy {
				t.Errorf("asked after that: exit %d", code)
			}
		})
	}
	t.Run("no Qt", func(t *testing.T) {
		h := newHome(t, "")
		defer func(all []string) { qmlCommands = all }(qmlCommands)
		qmlCommands = []string{"qml5"} // and none that this computer may have in Qt's own folder
		told := ""
		var errs bytes.Buffer
		code := serve(context.Background(), options{page: filepath.Join(h.app, "shell.qml"), shared: true}, nil, &errs, func(how string) { told = how })
		if why := "Qt's qml command isn't installed: " + installhint.QtHint(); code != 1 || told != why || errs.String() != "rimokon: the window didn't open: "+why+"\n" {
			t.Errorf("exit %d, %q, %q", code, told, errs.String())
		}
	})
	t.Run("no desktop", func(t *testing.T) {
		h := newHome(t, "")
		t.Setenv("QT_QPA_PLATFORM", "")
		if code, _, errs := h.host("--daemonize", "-p", h.app); code != 1 || errs != "there's no desktop here to open a window on\n" {
			t.Errorf("exit %d, %q", code, errs)
		}
		if said := lines(h.says); len(said) != 0 {
			t.Errorf("Qt was started: %q", said)
		}
	})
}

// A start that hangs is stopped with all of it when its time is over, or when somebody stops the host.
func TestAStartThatHangsIsStopped(t *testing.T) {
	for _, how := range []string{"hang", "never"} {
		t.Run(how, func(t *testing.T) {
			h := newHome(t, how)
			app := Command(context.Background(), "-p", h.app)
			if err := app.Start(); err != nil {
				t.Fatal(err)
			}
			until(t, "start of Qt", func() bool { return len(lines(h.says)) >= map[string]int{"hang": 1, "never": 3}[how] })
			qt := childOf(t, app.Process.Pid)
			if err := app.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			app.Wait()
			if code := app.ProcessState.ExitCode(); code != 1 {
				t.Errorf("exit %d", code)
			}
			if !gone(qt) {
				syscall.Kill(qt, syscall.SIGKILL)
				t.Error("Qt still runs")
			}
			if names := h.left(); !slices.Equal(names, []string{"window-N.lock"}) {
				t.Errorf("left in the runtime folder: %q", names)
			}
		})
	}
}

func childOf(t *testing.T, pid int) int {
	t.Helper()
	files, err := filepath.Glob("/proc/[0-9]*/stat")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Skip("there's no /proc here")
	}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		_, rest, _ := strings.Cut(string(b), ") ")
		if f := strings.Fields(rest); len(f) > 1 && f[1] == strconv.Itoa(pid) {
			child, _ := strconv.Atoi(filepath.Base(filepath.Dir(file)))
			return child
		}
	}
	t.Fatal("it has started nothing")
	return 0
}

// Stopped by a signal, as at the end of a session, the app takes all of it with it.
func TestASignalEndsTheApp(t *testing.T) {
	h := newHome(t, "")
	app := Command(context.Background(), "-p", h.app)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	until(t, "the window's program", func() bool { return len(h.pids()) == 1 })
	until(t, "app", func() bool { code, _, _ := h.ask("state", "a"); return code == 0 })
	if err := app.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := app.Wait(); err != nil {
		t.Errorf("the app: %v", err)
	}
	if !gone(h.pids()[0]) {
		t.Error("the window's program still runs")
	}
	if names := h.left(); !slices.Equal(names, []string{"window-N.lock"}) {
		t.Errorf("left in the runtime folder: %q", names)
	}
}

// A window that ends by an error says so, and a window that answers nothing keeps nobody for ever.
func TestAWindowThatFails(t *testing.T) {
	h := newHome(t, "")
	app := Command(context.Background(), "-p", h.app)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	until(t, "app", func() bool { code, _, _ := h.ask("state", "a"); return code == 0 })
	start := time.Now()
	if code, _, errs := h.ask("silent"); code != 1 || !strings.Contains(errs, "doesn't answer") {
		t.Errorf("exit %d, %q", code, errs)
	}
	if took := time.Since(start); took > answerWait+5*time.Second {
		t.Errorf("after %s", took)
	}
	if code, _, errs := h.ask("fail"); code != 1 || errs == "" {
		t.Errorf("exit %d, %q", code, errs)
	}
	app.Wait()
	if code := app.ProcessState.ExitCode(); code != 1 {
		t.Errorf("the app: exit %d", code)
	}
	if log := h.log(); !strings.Contains(log, "the window ended by an error") {
		t.Errorf("in the log: %s", log)
	}
}

// A window of its own (the palette) isn't the app: nobody asks it, and two can be open.
func TestASingleWindowIsNobodysApp(t *testing.T) {
	h := newHome(t, "")
	palette := filepath.Join(h.app, "palette.qml")
	var both []*exec.Cmd
	for range 2 {
		cmd := Command(context.Background(), "-p", palette)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		both = append(both, cmd)
	}
	until(t, "two windows", func() bool { return len(h.pids()) == 2 })
	if code, _, _ := h.ask("state"); code != noCopy {
		t.Errorf("the app answers: exit %d", code)
	}
	for _, cmd := range both {
		cmd.Process.Signal(syscall.SIGTERM)
		cmd.Wait()
	}
	if names := h.left(); len(names) != 0 {
		t.Errorf("left in the runtime folder: %q", names)
	}
}

func TestWordsThatMakeNoSense(t *testing.T) {
	h := newHome(t, "")
	for _, words := range [][]string{{}, {"-p"}, {"--daemonize"}, {"-p", h.app, "dance"}, {"-p", h.app, "ipc", "call", "rimokon"}, {"-p", h.app, "ipc", "show", "a", "b"},
		{"-p", filepath.Join(h.app, "nothing")}, {"-p", filepath.Join(h.app, "palette.qml"), "ipc", "call", "rimokon", "state"}, {"--daemonize", "-p", filepath.Join(h.app, "palette.qml")}} {
		if code, out, errs := h.host(words...); code != 2 || out != "" || !strings.HasPrefix(errs, "rimokon-window: ") {
			t.Errorf("%q: exit %d, %q, %q", words, code, out, errs)
		}
	}
}

func TestHasLooksForTheWindowsEnd(t *testing.T) {
	dir := t.TempDir()
	if Has(dir) {
		t.Error("an empty folder has it")
	}
	if err := os.Mkdir(filepath.Join(dir, adapter), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, adapter, startFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !Has(dir) {
		t.Error("it isn't found")
	}
}

// What Qt says comes in pieces, and a line without an end counts too.
func TestWhatQtSaysIsReadByTheLine(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	var also bytes.Buffer
	s := &sayings{also: &also, app: inApp("/my app")}
	io.WriteString(s, "INFO hello\nWARN file:///my%20app/Ser")
	io.WriteString(s, "vice.qml:12: odd file:///my app/shell.qml\nERROR the end")
	s.flush()
	if got := also.String(); got != "INFO hello\nWARN Service.qml:12: odd shell.qml\nERROR the end\n" || s.last != "the end" {
		t.Errorf("%q, %q", got, s.last)
	}
	io.WriteString(s, strings.Repeat("x", 1<<20)) // it keeps no line without an end for ever
	if len(s.line) > 1<<17 {
		t.Errorf("%d bytes are kept", len(s.line))
	}
}
