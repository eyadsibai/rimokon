package qthost

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/dbus"
	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
	"github.com/eyadsibai/rimokon/core/internal/shared/runtime"
	"github.com/eyadsibai/rimokon/core/internal/shared/ws/wsserver"
)

// The window's end of the bridge, in the app's folder, and the file there that Qt starts with.
const adapter, startFile = "plain", "start.qml"

// startWait is how long Qt has to come to the door, and then to load the windows.
const startWait = 30 * time.Second

// answerWait is how long the window has to do what another rimokon asks. The one who asks gives up sooner.
const answerWait = 10 * time.Second

// Has says whether the app in dir can run without Quickshell.
func Has(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, adapter, startFile))
	return err == nil && info.Mode().IsRegular()
}

// qmlCommands are the names of Qt 6's qml command: Arch's and Debian's, Fedora's, and Ubuntu's, which has it only in
// Qt's own folder. A plain qml may be Qt 5's.
var qmlCommands = []string{"qml6", "qml-qt6", "/usr/lib/qt6/bin/qml"}

// QML is the path of Qt 6's qml command, "" when there's none.
func QML() string {
	for _, name := range qmlCommands {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

// serve runs the windows until they're closed. told hears how the start went, once.
func serve(ctx context.Context, o options, isScene func(string) bool, stderr io.Writer, told func(how string)) int {
	failed := func(why string) int {
		fmt.Fprintf(stderr, "%s: the window didn't open: %s\n", naming.Command(), why)
		rimokonlog.LogSafe("window", "ERROR", "the window didn't open: "+why, "")
		told(why)
		return 1
	}
	if o.shared {
		unlock, alone, err := o.alone(ctx)
		if err != nil {
			return failed(err.Error())
		}
		if !alone {
			told(opened)
			return 0
		}
		defer unlock()
	}
	r := &run{options: o, isScene: isScene, stderr: stderr}
	if err := r.start(ctx); err != nil {
		r.stop()
		return failed(err.Error())
	}
	if o.shared {
		close, err := r.answerOthers()
		if err != nil {
			r.stop()
			return failed(err.Error())
		}
		defer close()
	}
	told(opened)
	select {
	case <-r.gone: // the window's connection, so its programs have nobody to talk to
	case <-r.ended:
		<-r.gone // it has nobody at its other end now, and what Qt said last has been read
	case <-ctx.Done():
	}
	r.stop()
	if ctx.Err() == nil && !r.cmd.ProcessState.Success() {
		how := r.cmd.ProcessState.String()
		fmt.Fprintf(stderr, "%s: the window ended by an error (%s); see: rimokon logs\n", naming.Command(), how)
		rimokonlog.LogSafe("window", "ERROR", "the window ended by an error ("+how+")", r.said.last)
		if o.told && !r.bridge.window.Goodbye() { // in the background nobody reads that, and there's a window less than there was
			ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			_ = dbus.Notice(ctx, "A window of Rimokon's closed by an error", "Open it again. To see what happened, run this in a terminal: rimokon logs") // or there's nobody to tell
		}
		return 1
	}
	return 0
}

// alone makes this the only copy of the app. It's false when there's one already, and then that one can be asked.
func (o options) alone(ctx context.Context) (unlock func(), alone bool, err error) {
	lock, err := o.place(".lock")
	if err != nil {
		return nil, false, err
	}
	socket, err := o.place(".sock")
	if err != nil {
		return nil, false, err
	}
	for end := time.Now().Add(2 * startWait); ; {
		unlock, err := runtime.LockContext(ctx, lock, 0)
		if err == nil {
			return unlock, true, nil
		}
		if !errors.Is(err, runtime.ErrBusy) {
			return nil, false, err
		}
		if conn, err := reach(ctx, socket); err == nil {
			conn.Close()
			return nil, false, nil
		}
		if time.Now().After(end) {
			return nil, false, errors.New("another copy of the app is starting, and doesn't get any further")
		}
		select {
		case <-ctx.Done():
			return nil, false, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// run is one run of Qt's qml command, with the bridge to it.
type run struct {
	options
	isScene func(string) bool
	stderr  io.Writer

	cmd    *exec.Cmd // Qt's
	said   *sayings
	ended  chan struct{} // closed when Qt has ended
	bridge *bridge
	gone   chan struct{} // closed when the window's connection has ended
	leave  context.CancelFunc
}

// start starts Qt, lets its window in, and waits until it has loaded the windows.
func (r *run) start(ctx context.Context) error {
	if !desktop() {
		return errors.New("there's no desktop here to open a window on")
	}
	qml := QML()
	if qml == "" {
		return errors.New("Qt's qml command isn't installed: " + installhint.QtHint())
	}
	app := filepath.Dir(r.page)
	door, err := newDoor()
	if err != nil {
		return err
	}
	defer door.close()
	invitation, err := door.invite(r.page)
	if err != nil {
		return err
	}
	defer os.RemoveAll(filepath.Dir(invitation))
	running, leave := context.WithCancel(context.Background())
	r.leave = leave
	light := followLight(running)

	r.said, r.ended = &sayings{also: r.stderr, app: inApp(app)}, make(chan struct{})
	plain := filepath.Join(app, adapter)
	r.cmd = exec.Command(qml, "-I", plain, filepath.Join(plain, startFile), "-qwindowicon", filepath.Join(app, "icon.png"), "--", invitation)
	r.cmd.Env = append(os.Environ(),
		"QML_XHR_ALLOW_FILE_READ=1",      // that is how it reads a file (FileView.qml)
		"QT_QUICK_CONTROLS_STYLE=Basic",  // the windows draw their own controls on it
		"QT_FORCE_STDERR_LOGGING=1",      // not to the journal, as Fedora's does
		"QT_MESSAGE_PATTERN="+qtMessages) // so that a warning can be told from a word
	r.cmd.Stderr, r.cmd.WaitDelay = r.said, time.Second
	if err := r.cmd.Start(); err != nil {
		close(r.ended)
		return err
	}
	go func() { r.cmd.Wait(); r.said.flush(); close(r.ended) }()

	late := time.NewTimer(startWait)
	defer late.Stop()
	var window *wsserver.Conn
	select {
	case window = <-door.window:
		door.close()
	case <-r.ended:
		return r.said.why()
	case <-late.C:
		return errors.New("Qt didn't start in time")
	case <-ctx.Done():
		return errors.New("it was stopped while it was starting")
	}
	r.bridge = newBridge(window, app, r.isScene, filepath.Join(config.StateDir(), "remote.json"), r.said.warn)
	r.bridge.send(message{Say: "hello", Env: withLight(environment(), <-light)})
	r.gone = make(chan struct{})
	go func() { r.bridge.listen(); close(r.gone) }()
	go r.bridge.look(running)
	go func() {
		for now := range light {
			r.bridge.send(message{Say: "env", Env: withLight(map[string]string{}, now)})
		}
	}()
	select {
	case err := <-r.bridge.loaded:
		if err != nil {
			r.said.Write([]byte(err.Error() + "\n"))
			return r.said.why()
		}
		return nil
	case <-r.gone:
		<-r.ended
		return r.said.why()
	case <-r.ended:
		return r.said.why()
	case <-late.C:
		return errors.New("Qt didn't load the windows in time")
	case <-ctx.Done():
		return errors.New("it was stopped while it was starting")
	}
}

// stop ends what is left of the run: Qt, unless it's ending by itself, and the programs that the window had running.
func (r *run) stop() {
	if r.leave != nil {
		r.leave()
	}
	if r.bridge != nil {
		r.bridge.end()
		r.bridge.window.Drop()
	}
	if r.ended == nil {
		return
	}
	// Its connection gone, it ends by itself. One that hangs doesn't
	for _, signal := range []syscall.Signal{0, syscall.SIGTERM, syscall.SIGKILL} {
		if r.cmd.Process != nil && signal != 0 {
			_ = r.cmd.Process.Signal(signal) // one that has ended needs nothing
		}
		select {
		case <-r.ended:
			return
		case <-time.After(patience):
		}
	}
	<-r.ended
}

// heardOut is how long the app stays, once it's closed, for whoever asked it something to read the answer.
const heardOut = 2 * time.Second

// answerOthers has the app answer what other rimokons ask it, until it's stopped. That waits for the answers that are
// under way: what closes the app is asked of it, too.
func (r *run) answerOthers() (stop func(), err error) {
	socket, err := r.place(".sock")
	if err != nil {
		return nil, err
	}
	_ = os.Remove(socket) // of a copy that was killed: this one has the lock
	l, err := net.Listen("unix", socket)
	if err != nil {
		return nil, fmt.Errorf("no socket for the app: %w", err)
	}
	var answering sync.WaitGroup
	answering.Add(1)
	go func() {
		defer answering.Done()
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			answering.Add(1)
			go func() { defer answering.Done(); r.answer(conn) }()
		}
	}()
	return func() {
		l.Close()
		all := make(chan struct{})
		go func() { answering.Wait(); close(all) }()
		select {
		case <-all:
		case <-time.After(heardOut): // one that doesn't read, or never asked
		}
	}, nil
}

func (r *run) answer(conn net.Conn) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(answerWait + 5*time.Second))
	var c call
	if json.NewDecoder(conn).Decode(&c) != nil {
		return // it only looked whether there's an app
	}
	ctx, cancel := context.WithTimeout(context.Background(), answerWait)
	defer cancel()
	_ = json.NewEncoder(conn).Encode(r.bridge.ask(ctx, c)) // who asked may have left
}

// invite writes the file that tells Qt where the door is, for this user alone: another user of the computer could read
// it from a command line.
func (d *door) invite(page string) (string, error) {
	dir, err := runtime.Dir(folder)
	if err == nil {
		dir, err = os.MkdirTemp(dir, "start-")
	}
	if err != nil {
		return "", err
	}
	text, err := json.Marshal(map[string]string{
		"door": "ws://" + d.address() + "/" + d.word,
		"page": address(page),
	})
	path := filepath.Join(dir, "invitation.json")
	if err == nil {
		err = os.WriteFile(path, text, 0o600)
	}
	if err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return path, nil
}

// address is a path as QML writes it.
func address(path string) string { return (&url.URL{Scheme: "file", Path: path}).String() }

// desktop says whether there's a screen to open a window on. Without one Qt would crash.
func desktop() bool {
	return os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != "" || os.Getenv("QT_QPA_PLATFORM") != ""
}

func environment() map[string]string {
	all := map[string]string{}
	for _, kv := range os.Environ() {
		name, value, _ := strings.Cut(kv, "=")
		all[name] = value
	}
	return all
}

// qtMessages is how Qt writes its messages: how bad it is, and what.
const qtMessages = "%{if-debug}DEBUG%{endif}%{if-info}INFO%{endif}%{if-warning}WARN%{endif}%{if-critical}ERROR%{endif}%{if-fatal}FATAL%{endif} %{message}"

// sayings is what Qt writes: its warnings go to the log, and all of it to whoever started this on a terminal.
type sayings struct {
	also io.Writer
	app  *strings.Replacer
	mu   sync.Mutex
	line []byte
	all  []string // the first of them, for why it didn't start
	last string
}

// inApp shortens the addresses of the app's files, which Qt writes either way, to their names there. The log would take
// a whole one for a link.
func inApp(app string) *strings.Replacer {
	return strings.NewReplacer(address(app)+"/", "", "file://"+app+"/", "")
}

func (s *sayings) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.line = append(s.line, p...)
	for {
		i := strings.IndexByte(string(s.line), '\n')
		if i < 0 {
			break
		}
		s.hear(string(s.line[:i]))
		s.line = s.line[i+1:]
	}
	if len(s.line) > bufio.MaxScanTokenSize {
		s.line = nil
	}
	return len(p), nil
}

// warn adds a word of this end's own.
func (s *sayings) warn(format string, args ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	text := fmt.Sprintf(format, args...)
	fmt.Fprintln(s.also, "WARN", text)
	rimokonlog.LogSafe("window", "WARN", text, "")
}

func (s *sayings) flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.line) > 0 {
		s.hear(string(s.line))
		s.line = nil
	}
}

// hear takes one line (s.mu held).
func (s *sayings) hear(line string) {
	line = s.app.Replace(line)
	fmt.Fprintln(s.also, line)
	switch level, text, _ := strings.Cut(line, " "); level {
	case "", "DEBUG", "INFO":
	case "WARN", "ERROR", "FATAL":
		rimokonlog.Log("window", strings.Replace(level, "FATAL", "ERROR", 1), text)
		s.last = text
	default: // more of the line before it, or why the windows couldn't be made
		rimokonlog.Log("window", "WARN", line)
	}
	if len(s.all) < 100 {
		s.all = append(s.all, line)
	}
}

// why is why Qt ended before the windows were there.
func (s *sayings) why() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return reason(strings.Join(s.all, "\n"))
}

// moduleMissing is how Qt says that a part of it isn't installed.
var moduleMissing = lazy.Pattern(`module "([A-Za-z0-9.]+)" is not installed`)

// reason is what Qt said, in words for the person who wants the window.
func reason(said string) error {
	if m := moduleMissing.FindStringSubmatch(said); m != nil {
		return fmt.Errorf("Qt's module %s isn't installed: %s", m[1], installhint.QtHint())
	}
	if strings.Contains(said, "platform plugin") {
		return errors.New("Qt can't show a window on this desktop: " + installhint.QtHint())
	}
	return errors.New("Qt couldn't load it. What it said is in the log: rimokon logs")
}
