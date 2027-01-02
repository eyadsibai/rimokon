package cli

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/qthost"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	beamruntime "github.com/eyadsibai/rimokon/core/internal/shared/runtime"
)

// OpenWindow runs the app's native compatibility entry, a link to the Beam binary
// beside shell.qml. Ordinary users open the same app with beam remote --window.
func OpenWindow(args []string) int {
	if len(args) == 0 || len(args) > 2 || args[0] != "remote" && args[0] != "cast" ||
		len(args) == 2 && args[1] != "--toggle" && args[1] != "--check" {
		fmt.Fprintln(os.Stderr, "usage: open-window <remote|cast> [--toggle | --check]")
		return 2
	}
	if runtime.GOOS == "darwin" {
		fmt.Fprintln(os.Stderr, naming.Command()+": on a Mac, the remote and the caster are in the Mac app (Rimokon, in the menu bar)")
		return 1
	}
	entry, err := exec.LookPath(os.Args[0])
	if err == nil {
		var dir string
		dir, err = filepath.EvalSymlinks(filepath.Dir(entry))
		if err == nil {
			dir, err = filepath.Abs(dir)
		}
		if err == nil && hasWindowApp(dir) {
			return launchWindow(context.Background(), dir, args[0], args[1:], windowDevice{}, os.Environ(), windowToolBin(dir, invocationPath(), executablePath()), os.Stdout, os.Stderr)
		}
	}
	fmt.Fprintln(os.Stderr, naming.Command()+": "+missingWindowApp)
	return 5
}

// windowHost is what runs the app's files: Quickshell, or where there's none Qt 6's own qml command, by way of this
// program (qthost). Both take the same words.
type windowHost struct {
	name    string
	path    string        // the command that opens the windows
	self    bool          // this program runs it: it waits for the windows, and says why they didn't open
	startup time.Duration // how long a start may take
	log     string        // the command that shows what went wrong
}

func windowHostFor(dir string) (windowHost, bool) {
	for _, name := range []string{"qs", "quickshell"} {
		if path, err := exec.LookPath(name); err == nil {
			return windowHost{name: "Quickshell", path: path, startup: 10 * time.Second, log: "qs log -p " + dir}, true
		}
	}
	if path := qthost.QML(); path != "" && qthost.Has(dir) {
		return windowHost{name: "Qt", path: path, self: true, startup: 60 * time.Second, log: "rimokon logs"}, true
	}
	return windowHost{}, false
}

func (h windowHost) command(ctx context.Context, env []string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, h.path, args...)
	if h.self {
		cmd = qthost.Command(ctx, args...)
	}
	cmd.Env = env
	return cmd
}

// startApp starts the app in the background, where it keeps nothing of this command's. This program's own host comes
// back once the windows are there, or says why they aren't. Of Quickshell only the end is told, if it ends.
func (h windowHost) startApp(ctx context.Context, env []string, dir string) (ended <-chan error, err error) {
	if h.self {
		var why bytes.Buffer
		cmd := h.command(ctx, env, "--no-duplicate", "--daemonize", "-p", dir)
		cmd.Stderr = &why
		if cmd.Run() != nil {
			return nil, errors.New(cmp.Or(strings.TrimSpace(why.String()), "see: "+h.log))
		}
		return nil, nil
	}
	// Quickshell has a --daemonize too. With that a process stays behind when the app ends, on a desktop that Qt has no
	// theme for (Sway, say)
	cmd := h.command(context.WithoutCancel(ctx), env, "--no-duplicate", "-p", dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	end := make(chan error, 1)
	go func() { end <- cmd.Wait() }()
	return end, nil
}

func launchWindow(ctx context.Context, dir, window string, args []string, device windowDevice, env []string, toolBin string, stdout, stderr io.Writer) int {
	host, ok := windowHostFor(dir)
	if !ok {
		fmt.Fprintf(stderr, "%s: the %s window needs Quickshell (the qs command) or Qt 6's qml command: %s\n", naming.Command(), window, installhint.WindowsHint())
		return 4
	}
	// The palette has its own root. Starting the remote's Service here
	// would poll the default TV even if the user immediately hit Escape.
	if window == "palette" {
		cmd := host.command(ctx, append(slices.Clone(env), "PATH="+toolBin+string(os.PathListSeparator)+os.Getenv("PATH")), "-p", filepath.Join(dir, "palette.qml"))
		cmd.Stdout, cmd.Stderr = stdout, stderr
		if err := cmd.Run(); err != nil {
			if !host.self { // which has said why
				fmt.Fprintln(stderr, naming.Command()+": couldn't open the palette; check the Quickshell installation")
			}
			return 1
		}
		return 0
	}
	call := "open"
	if len(args) == 1 {
		if args[0] == "--check" {
			fmt.Fprintf(stdout, "the %s window opens with %s\n", window, host.path)
			return 0
		}
		call = "toggle"
	}
	// An IPC command has a deadline even if the desktop is wedged. The first call
	// distinguishes no copy (Quickshell's exit 255) from one which didn't answer.
	command := func(ctx context.Context, args ...string) *exec.Cmd { return host.command(ctx, env, args...) }
	ask := func(call string) int {
		attempt, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		err := command(attempt, "-p", dir, "ipc", "call", "beam", call, window).Run()
		if err == nil {
			return 0
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 255 {
			return 255
		}
		fmt.Fprintf(stderr, "%s: the remote app is running but not answering; see: %s\n", naming.Command(), host.log)
		return 1
	}
	// A named TV goes as a request the app acknowledges: it raises a window already on
	// that TV, asks before switching one on another, and an older app can say neither.
	if device.Name != "" {
		id, err := requestID()
		if err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", naming.Command(), err)
			return 1
		}
		toggle := call == "toggle"
		ask = func(call string) int {
			return askFor(ctx, host, env, dir, window, toggle && call == "toggle", device, id, stdout, stderr)
		}
	}
	if code := ask(call); code != 255 {
		return code
	}
	// Two callers that found no app must not both start it. The lock is in a private
	// runtime folder and its file is close-on-exec. A toggle waiting for a new app
	// opens its requested window rather than closing the one just started.
	if path, err := beamruntime.Dir("beam-app"); err == nil {
		unlock, err := beamruntime.LockContext(ctx, filepath.Join(path, "open.lock"), 20*time.Second)
		if err == nil {
			defer unlock()
			if code := ask("open"); code != 255 {
				return code
			}
		} else if errors.Is(err, beamruntime.ErrBusy) || ctx.Err() != nil {
			fmt.Fprintf(stderr, "%s: %s didn't start the %s window; see: %s\n", naming.Command(), host.name, window, host.log)
			return 1
		}
	}
	startup, cancel := context.WithTimeout(ctx, host.startup)
	defer cancel()
	path := os.Getenv("PATH")
	if path == "" {
		path = "/bin:/usr/bin"
	}
	appEnv := append(slices.Clone(env), "BEAM_WINDOW="+window, "BEAM_APP_STATE="+config.StateDir(), "PATH="+toolBin+string(os.PathListSeparator)+path)
	ended, err := host.startApp(startup, appEnv, dir)
	if err != nil {
		fmt.Fprintf(stderr, "%s: the %s window didn't open: %v\n", naming.Command(), window, err)
		return 1
	}
	// The requested window must actually appear in the app's state. Another launcher can win --no-duplicate when the
	// lock was unavailable, so an existing app is asked to open the missing window. Repeating open is safe here;
	// repeating toggle would close it.
	for failed := false; startup.Err() == nil && !failed; {
		var state struct {
			Windows []string `json:"windows"`
		}
		out, err := command(startup, "-p", dir, "ipc", "call", "beam", "state").Output()
		if err == nil && json.Unmarshal(out, &state) == nil {
			if slices.Contains(state.Windows, window) {
				if device.Name != "" {
					// The new app started on this TV: it acknowledges it as a running one does
					return ask("open")
				}
				return 0
			}
			_ = command(startup, "-p", dir, "ipc", "call", "beam", "open", window).Run()
		}
		select {
		case <-startup.Done():
		case err := <-ended:
			failed = err != nil // else another copy of the app was there
		case <-time.After(100 * time.Millisecond):
		}
	}
	fmt.Fprintf(stderr, "%s: %s didn't start the %s window; see: %s\n", naming.Command(), host.name, window, host.log)
	return 1
}

// windowDevice is the TV or speaker a window command names, as the app's request carries it.
type windowDevice struct {
	Name    string `json:"name"`
	Kind    string `json:"kind,omitempty"`
	speaker bool   // else a TV: the request's device.type
}

// windowRequest is what beam asks a running app: which window, on which TV. The app
// answers with the same id and what it did, so an app too old to know requests (its
// Quickshell says "Function not found." and exits 0) can't pass for one that switched.
type windowRequest struct {
	Version int    `json:"v"`
	ID      string `json:"id"`
	Window  string `json:"window"`
	Toggle  bool   `json:"toggle"`
	Device  struct {
		Type string `json:"type"`
		windowDevice
	} `json:"device"`
}

type windowReply struct {
	ID     string `json:"id"`
	Result string `json:"result"` // opened, raised, closed or prompt
	TV     string `json:"tv"`     // the TV the window controls now, or is asked to switch to
	// The speaker the remote is on, or is asked to switch to: a TV can have the same name
	Speaker string `json:"speaker"`
	From    string `json:"from"` // with prompt: the TV or speaker it stays on until the switch is accepted
}

func requestID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("no request id: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// askFor sends one request and says what the app did. 255 is Quickshell's "no copy
// running", for the caller to start one.
func askFor(ctx context.Context, host windowHost, env []string, dir, window string, toggle bool,
	device windowDevice, id string, stdout, stderr io.Writer) int {
	req := windowRequest{Version: 1, ID: id, Window: window, Toggle: toggle}
	req.Device.Type, req.Device.windowDevice = "tv", device
	if device.speaker {
		req.Device.Type = "speaker"
	}
	text, err := json.Marshal(req)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", naming.Command(), err)
		return 1
	}
	attempt, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := host.command(attempt, env, "-p", dir, "ipc", "call", "beam", "request", string(text)).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 255 {
			return 255
		}
		fmt.Fprintf(stderr, "%s: the remote app is running but not answering; see: %s\n", naming.Command(), host.log)
		return 1
	}
	var reply windowReply
	if json.Unmarshal(bytes.TrimSpace(out), &reply) != nil || reply.ID != id {
		fmt.Fprintln(stderr, naming.Command()+": the Rimokon app that's running is older than this rimokon and can't be told which "+
			map[bool]string{false: "TV", true: "speaker"}[device.speaker]+" to use; close its windows, then run this again")
		return 1
	}
	what := map[string]string{"remote": "the remote", "cast": "the caster"}[window]
	on := reply.TV
	if device.speaker {
		on = reply.Speaker
	} else if window == "remote" && reply.Speaker != "" {
		on = "" // on a speaker, whatever its caster's TV is
	}
	switch {
	case reply.Result == "prompt" && on == device.Name && reply.From != "":
		fmt.Fprintf(stdout, "%s asks whether to switch from %s to %s; it stays on %s until you accept\n", what, reply.From, device.Name, reply.From)
		return 0
	case reply.Result == "closed":
		return 0
	case (reply.Result == "opened" || reply.Result == "raised") && on == device.Name:
		fmt.Fprintf(stdout, "%s is controlling %s\n", what, device.Name)
		return 0
	}
	// Never report success for a TV or speaker other than the one asked for
	fmt.Fprintf(stderr, "%s: %s didn't switch to %s (the app answered %q for %q)\n", naming.Command(), what, device.Name, reply.Result, on)
	return 1
}

// IsScene says whether a word runs one of the user's scenes, which the windows have buttons for (qthost).
func IsScene(word string) bool { return !isCommand(word) && safeScene(word) }
