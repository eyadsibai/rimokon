package qthost

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/ws"
	"github.com/eyadsibai/rimokon/core/internal/testguard"
)

// The test binary is also what the host runs: Qt's qml command (qml6), and Rimokon (rimokon cast ...), each by the name
// it's started under. So these tests need no Qt and no shell.
func TestMain(m *testing.M) {
	switch filepath.Base(os.Args[0]) {
	case "qml6":
		standInQt()
	case "rimokon":
		standInProgram(os.Args[2:])
	case Name:
		os.Exit(Main(os.Args[1:], func(word string) bool { return word == "movie" }))
	}
	testguard.Main(m)
}

// forever goes on until it's stopped. Without cgo, as in the Nix package, Go ends a program that only waits for nothing: "all
// goroutines are asleep".
func forever() {
	for {
		time.Sleep(time.Hour)
	}
}

// standInProgram does what its first argument says, the one after cast.
func standInProgram(args []string) {
	switch args[0] {
	case "say": // and how it ends
		fmt.Print(args[1])
		fmt.Fprint(os.Stderr, "and an error")
		os.Exit(3)
	case "echo":
		io.Copy(os.Stdout, os.Stdin)
	case "deaf": // it reads nothing
		fmt.Println("ready")
		forever()
	case "stubborn":
		signal.Ignore(syscall.SIGTERM)
		fmt.Println("ready")
		forever()
	case "halves": // of a character, apart
		for _, b := range []byte("a\u2068é\u2069😀") {
			os.Stdout.Write([]byte{b})
			time.Sleep(5 * time.Millisecond)
		}
	case "bytes": // that are no text, and half a character at the end
		os.Stdout.Write([]byte{'a', 0xff, 'b', 0xc3})
	case "leave": // something behind that holds its output open
		child := exec.Command(os.Args[0], "cast", "deaf")
		child.Args[0] = "rimokon"
		child.Stdout = os.Stdout
		if child.Start() == nil {
			fmt.Println(child.Process.Pid)
		}
	case "env":
		fmt.Print(os.Getenv(args[1]))
	case "write": // to a file, once its first one is gone
		for ; ; time.Sleep(10 * time.Millisecond) {
			if _, err := os.Stat(args[1]); err != nil {
				os.WriteFile(args[2], []byte("done"), 0o600)
				os.Exit(0)
			}
		}
	}
	os.Exit(0)
}

// standInQt is Qt with windows of its own: it does what QT_STAND_IN says, and tells the test in the file
// QT_STAND_IN_SAYS.
func standInQt() {
	how := os.Getenv("QT_STAND_IN")
	note := func(format string, args ...any) {
		f, err := os.OpenFile(os.Getenv("QT_STAND_IN_SAYS"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err == nil {
			fmt.Fprintf(f, format+"\n", args...)
			f.Close()
		}
	}
	note("args %s", strings.Join(os.Args[1:], " "))
	switch how {
	case "no module":
		fmt.Fprintln(os.Stderr, `WARN file:///app/plain/Rimokon/Bridge/Bridge.qml:3:1: module "QtWebSockets" is not installed`)
		os.Exit(2)
	case "no screen":
		fmt.Fprintln(os.Stderr, "FATAL This application failed to start because no Qt platform plugin could be initialized.")
		os.Exit(1)
	case "crash":
		syscall.Kill(os.Getpid(), syscall.SIGKILL)
	case "hang":
		forever()
	}
	file := os.Args[len(os.Args)-1]
	text, err := os.ReadFile(file)
	info, _ := os.Stat(file)
	var invitation struct{ Door, Page string }
	if err != nil || json.Unmarshal(text, &invitation) != nil {
		note("no invitation: %v", err)
		os.Exit(1)
	}
	note("invitation %s for %s", info.Mode().Perm(), invitation.Page)
	c, err := ws.Dial(context.Background(), invitation.Door)
	if err != nil {
		note("refused: %v", err)
		os.Exit(1)
	}
	hello, err := c.Recv()
	var m message
	if err != nil || json.Unmarshal([]byte(hello), &m) != nil || m.Say != "hello" {
		note("no hello: %v %s", err, hello)
		os.Exit(1)
	}
	note("light %s", m.Env[lightName])
	say := func(m message) {
		b, _ := json.Marshal(m)
		c.Send(string(b))
	}
	switch how {
	case "broken":
		say(message{Say: "broken", Text: invitation.Page + ":87 Type RemoteWindow unavailable\n"})
	case "never":
	default:
		say(message{Say: "run", ID: 1, Argv: []string{"rimokon", "cast", "deaf"}})
		say(message{Say: "opened"})
	}
	for {
		text, err := c.Recv()
		if err != nil {
			note("the bridge has gone")
			os.Exit(1)
		}
		var m message
		if json.Unmarshal([]byte(text), &m) != nil {
			continue
		}
		switch m.Say {
		case "started":
			note("pid %d", m.PID)
		case "env":
			note("light %s", m.Env[lightName])
		case "call":
			switch m.Function {
			case "quit":
				say(message{Say: "answer", ID: m.ID, Text: strings.Join(m.Args, "+")})
				c.Close(time.Second)
				os.Exit(0)
			case "fail":
				os.Exit(7)
			case "fail late":
				c.Close(time.Second)
				os.Exit(7)
			case "fall":
				syscall.Kill(os.Getpid(), syscall.SIGKILL)
			case "silent":
			case "state":
				say(message{Say: "answer", ID: m.ID, Text: strings.Join(m.Args, "+")})
			default:
				say(message{Say: "refuse", ID: m.ID, Text: "no such function"})
			}
		}
	}
}

// lines are the lines of a file so far.
func lines(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var all []string
	for s := bufio.NewScanner(f); s.Scan(); {
		all = append(all, s.Text())
	}
	return all
}
