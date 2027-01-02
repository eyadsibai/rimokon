// Package qthost runs the Linux windows (apps/linux) on a desktop without Quickshell, with the qml command that
// every Qt 6 has (#162). QML by itself can't start a program, read a variable, hear that a file has changed or be
// asked something by another program. Quickshell adds those; here this package does, as a bridge: the window
// connects to it over a WebSocket on this computer, with a word that works once, and asks. What it may have run is
// a fixed list (allowed.go). The window's end is in apps/linux/plain: types named as Quickshell's, so that the
// windows are the same files under both.
//
// It's this program under the name rimokon-window, and takes the words of the qs command that the launcher
// (core/internal/cli/window_ipc.go) uses:
//
//	rimokon-window --no-duplicate --daemonize -p FOLDER    start the app, in the background
//	rimokon-window -p FOLDER|FILE.qml                      run it here until it's closed (the palette)
//	rimokon-window -p FOLDER ipc call TARGET FUNCTION ...  ask the app that runs; exit 255 when none does
package qthost

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/runtime"
)

// Name is what the program is run as for this (its argv[0]), as the caster's service is cast.
const Name = "rimokon-window"

// noCopy is the exit code for asking an app that doesn't run, as Quickshell's.
const noCopy = 255

// folder is the app's in the user's runtime folder.
const folder = "rimokon-app"

// opened is what a --daemonize is told when the windows are there. Anything else is why they aren't.
const opened = "opened"

// Command is this program as the host, with args after its name.
func Command(ctx context.Context, args ...string) *exec.Cmd {
	self, err := os.Executable()
	cmd := exec.CommandContext(ctx, self, args...)
	cmd.Args[0] = Name
	cmd.Err = cmp.Or(err, cmd.Err)
	return cmd
}

// options are what a run was asked for.
type options struct {
	page       string // the QML file
	shared     bool   // the app, which others can ask: one copy of it runs. Not so for a single window
	background bool
	told       bool // whoever started it waits at descriptor 3 to be told how that went
	call       []string
}

// Main runs the words after the program's name. isScene says whether a word is one of the user's scenes, which the
// remote has buttons for.
func Main(args []string, isScene func(word string) bool) int {
	o, err := parse(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", Name, err)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	switch {
	case o.call != nil:
		return ask(ctx, o, os.Stdout, os.Stderr)
	case o.background:
		return daemonize(ctx, o, os.Stderr)
	}
	told := func(string) {}
	if o.told {
		waiting := os.NewFile(3, "the one that started this")
		syscall.CloseOnExec(3) // or it would wait for the programs that the windows start, too
		told = func(how string) { io.WriteString(waiting, how); waiting.Close() }
	}
	return serve(ctx, o, isScene, os.Stderr, told)
}

func parse(args []string) (options, error) {
	var o options
	usage := errors.New("usage: " + Name + " [--no-duplicate] [--daemonize] -p FOLDER|FILE.qml [ipc call TARGET FUNCTION [ARGUMENT ...]]")
	for ; len(args) > 0; args = args[1:] {
		switch args[0] {
		case "--no-duplicate": // there's never a second copy
		case "--daemonize":
			o.background = true
		case "--told":
			o.told = true
		case "-p":
			if len(args) < 2 {
				return o, usage
			}
			args = args[1:]
			path, err := filepath.Abs(args[0])
			if err != nil {
				return o, err
			}
			info, err := os.Stat(path)
			if err != nil {
				return o, err
			}
			if o.page, o.shared = path, info.IsDir(); o.shared {
				o.page = filepath.Join(path, "shell.qml")
			}
		case "ipc":
			if len(args) < 4 || args[1] != "call" || !o.shared {
				return o, usage
			}
			o.call = args[2:]
			return o, nil
		default:
			return o, usage
		}
	}
	if o.page == "" || o.background && !o.shared {
		return o, usage
	}
	return o, nil
}

// place is the path of the app's socket or lock: each app installed has its own.
func (o options) place(ending string) (string, error) {
	dir, err := runtime.Dir(folder)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(o.page))
	return filepath.Join(dir, "window-"+hex.EncodeToString(sum[:6])+ending), nil
}

// daemonize starts the app as a program of its own, which goes on without the terminal, and waits until its windows
// are loaded, or says why they can't be.
func daemonize(ctx context.Context, o options, stderr io.Writer) int {
	how, err := startAway(ctx, o)
	switch {
	case err != nil:
		fmt.Fprintln(stderr, err)
	case how == opened:
		return 0
	case how == "":
		fmt.Fprintln(stderr, "it stopped while it was starting")
	default:
		fmt.Fprintln(stderr, how)
	}
	return 1
}

func startAway(ctx context.Context, o options) (how string, err error) {
	r, w, err := os.Pipe()
	if err != nil {
		return "", err
	}
	defer r.Close()
	cmd := Command(context.Background(), "--told", "-p", filepath.Dir(o.page))
	cmd.Dir = "/" // it holds no disk that the user may want to unplug
	cmd.ExtraFiles = []*os.File{w}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	err = cmd.Start()
	w.Close()
	if err != nil {
		return "", err
	}
	go cmd.Wait()
	defer context.AfterFunc(ctx, func() { r.SetReadDeadline(time.Unix(1, 0)) })()
	said, _ := io.ReadAll(io.LimitReader(r, 64<<10)) // an end before its time is an empty answer
	return strings.TrimSpace(string(said)), nil
}

// call is what the running app is asked, and reply its answer: a JSON value each, over its socket.
type call struct {
	Target   string   `json:"target"`
	Function string   `json:"function"`
	Args     []string `json:"args"`
}

type reply struct {
	Text  string `json:"text"`
	Error string `json:"error,omitempty"`
}

// reach connects to the socket of the running app, which is a file of this user's.
func reach(ctx context.Context, socket string) (net.Conn, error) {
	return new(net.Dialer).DialContext(ctx, "unix", socket)
}

// ask has the running app call one of its functions, and prints what that returned.
func ask(ctx context.Context, o options, stdout, stderr io.Writer) int {
	socket, err := o.place(".sock")
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", Name, err)
		return 1
	}
	conn, err := reach(ctx, socket)
	if err != nil {
		return noCopy
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.SetDeadline(time.Unix(1, 0)) })()
	var answer reply
	if err = json.NewEncoder(conn).Encode(call{o.call[0], o.call[1], o.call[2:]}); err == nil {
		err = json.NewDecoder(conn).Decode(&answer)
	}
	switch {
	case err != nil:
		fmt.Fprintf(stderr, "%s: the app didn't answer\n", Name)
		return 1
	case answer.Error != "":
		fmt.Fprintf(stderr, "%s: %s\n", Name, answer.Error)
		return 1
	case answer.Text != "":
		fmt.Fprintln(stdout, answer.Text)
	}
	return 0
}
