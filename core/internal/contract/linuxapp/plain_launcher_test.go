//go:build linux || darwin

package linuxapp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
	"github.com/eyadsibai/rimokon/core/internal/shared/ws"
)

// Without Quickshell, rimokon opens its windows with Qt's own qml command (internal/qthost, #162). These are the
// launcher's tests for that, with a stand-in for Qt, so they need none. The real windows run that way in
// smoke_test.go, with RIMOKON_LINUX_APP_ON=qt (plain_test.go).

func plainHome(t *testing.T, how string) *contract.Home {
	t.Helper()
	linuxOnly(t)
	h := appHome(t)
	if err := os.Mkdir(h.Path("install/app/plain"), 0o700); err != nil {
		t.Fatal(err)
	}
	h.File("install/app/plain/start.qml", "// stand-in\n", 0o644)
	h.File("install/app/palette.qml", "// stand-in\n", 0o644)
	h.Install("qml6")
	return h.With("QT_QPA_PLATFORM=offscreen", "QT_STAND_IN="+how)
}

// standInQt is Qt's qml command with windows that only open and close. It notes what it was started with, and what
// the app was asked. Started for the palette, it has the palette's rows read, and closes.
func standInQt(args []string) int {
	note := func(format string, a ...any) {
		f, err := os.OpenFile(filepath.Join(os.Getenv("HOME"), "qt-calls"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err == nil {
			fmt.Fprintf(f, format+"\n", a...)
			f.Close()
		}
	}
	if os.Getenv("QT_STAND_IN") == "no module" {
		fmt.Fprintln(os.Stderr, `WARN file:///app/plain/Rimokon/Bridge/Bridge.qml:3:1: module "QtWebSockets" is not installed`)
		return 2
	}
	var invitation struct{ Door, Page string }
	text, err := os.ReadFile(args[len(args)-1])
	if err != nil || json.Unmarshal(text, &invitation) != nil {
		return 3
	}
	c, err := ws.Dial(context.Background(), invitation.Door)
	if err != nil {
		return 4
	}
	type said struct {
		Say      string            `json:"say"`
		ID       int               `json:"id,omitempty"`
		Env      map[string]string `json:"env,omitempty"`
		Argv     []string          `json:"argv,omitempty"`
		Function string            `json:"function,omitempty"`
		Args     []string          `json:"args,omitempty"`
		Text     string            `json:"text,omitempty"`
		Code     int               `json:"code"`
	}
	say := func(m said) {
		b, _ := json.Marshal(m)
		c.Send(string(b))
	}
	palette := filepath.Base(invitation.Page) == "palette.qml"
	open := []string{}
	for {
		text, err := c.Recv()
		var m said
		if err != nil || json.Unmarshal([]byte(text), &m) != nil {
			return 5
		}
		answer := ""
		switch m.Say + " " + m.Function {
		case "hello ":
			note("start %s", strings.TrimSpace(filepath.Base(invitation.Page)+" "+m.Env["RIMOKON_WINDOW"]))
			if !palette {
				open = append(open, m.Env["RIMOKON_WINDOW"])
			}
			say(said{Say: "opened"})
			if palette {
				say(said{Say: "run", ID: 1, Argv: []string{"rimokon", "palette", "--json"}})
			}
			continue
		case "ended ":
			note("ended %d", m.Code)
			c.Close(time.Second)
			return m.Code
		case "call state":
			b, _ := json.Marshal(map[string]any{"windows": open})
			answer = string(b)
		case "call open", "call toggle":
			note("%s %s", m.Function, m.Args[0])
			if i := slices.Index(open, m.Args[0]); i < 0 {
				open = append(open, m.Args[0])
			} else if m.Function == "toggle" {
				open = slices.Delete(open, i, i+1)
			}
		case "call request":
			var request struct {
				ID, Window string
				Device     struct{ Name string }
			}
			json.Unmarshal([]byte(m.Args[0]), &request)
			note("request %s %s", request.Window, request.Device.Name)
			b, _ := json.Marshal(map[string]string{"id": request.ID, "result": "raised", "tv": request.Device.Name})
			answer = string(b)
		case "call silent":
			continue
		default:
			continue
		}
		say(said{Say: "answer", ID: m.ID, Text: answer})
		if len(open) == 0 {
			time.Sleep(20 * time.Millisecond)
			c.Close(time.Second)
			return 0
		}
	}
}

func qtCalls(h *contract.Home) []string {
	f, err := os.Open(h.Path("qt-calls"))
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

// closed waits until the app that ran has ended: its socket goes with it, and its lock stays.
func closed(t *testing.T, h *contract.Home) {
	t.Helper()
	if locks, err := filepath.Glob(h.Path("run/rimokon-app/window-*.lock")); err != nil || len(locks) != 1 {
		t.Errorf("the app's lock: %q, %v", locks, err)
	}
	h.Until("the app's end", func() bool {
		sockets, err := filepath.Glob(h.Path("run/rimokon-app/window-*.sock"))
		return err == nil && len(sockets) == 0
	})
}

func TestWithoutQuickshellQtOpensTheWindows(t *testing.T) {
	h := plainHome(t, "")
	h.ConfigTOML("default = 'den'\n[tv.den]\nkind = 'lg'\nhost = '127.250.250.250'\n")
	h.Rimokon("remote", "--window", "--check").Want(0, "the remote window opens with "+h.Path("bin/qml6")+"\n", "")
	if got := qtCalls(h); got != nil {
		t.Errorf("--check asked Qt: %q", got)
	}
	h.Rimokon("remote", "--window").Did("", "")
	h.Rimokon("remote", "--window").Want(0, "", "")
	h.Rimokon("-t", "den", "remote", "--window").Want(0, "the remote is controlling den\n", "")
	h.Rimokon("gui").Want(0, "", "")
	h.Rimokon("remote", "--window", "--toggle").Want(0, "", "")
	h.Rimokon("cast", "--window", "--toggle").Want(0, "", "")
	closed(t, h)
	want := []string{"start shell.qml remote", "open remote", "request remote den", "open cast", "toggle remote", "toggle cast"}
	if got := qtCalls(h); !slices.Equal(got, want) {
		t.Errorf("Qt was asked %q, not %q", got, want)
	}
}

// Two commands at once start one app, and both of their windows open.
func TestWithoutQuickshellTwoStartsOpenOneApp(t *testing.T) {
	h := plainHome(t, "")
	var both sync.WaitGroup
	for _, window := range []string{"remote", "cast"} {
		both.Add(1)
		go func() {
			defer both.Done()
			h.Rimokon(window, "--window").Want(0, "", "")
		}()
	}
	both.Wait()
	calls := qtCalls(h)
	starts := slices.DeleteFunc(slices.Clone(calls), func(line string) bool { return !strings.HasPrefix(line, "start ") })
	if len(starts) != 1 {
		t.Errorf("Qt was asked %q", calls)
	}
	// Each is open: a toggle closes it
	h.Rimokon("remote", "--window", "--toggle").Want(0, "", "")
	h.Rimokon("cast", "--window", "--toggle").Want(0, "", "")
	closed(t, h)
}

func TestWithoutQuickshellThePaletteOpensToo(t *testing.T) {
	h := plainHome(t, "")
	h.Rimokon("palette").Want(0, "", "")
	if got, want := qtCalls(h), []string{"start palette.qml", "ended 0"}; !slices.Equal(got, want) {
		t.Errorf("Qt was asked %q, not %q", got, want)
	}
}

// Why a window doesn't open is said once, with what to install.
func TestWithoutQuickshellAMissingPartOfQtIsNamed(t *testing.T) {
	h := plainHome(t, "no module")
	why := "the remote window didn't open: Qt's module QtWebSockets isn't installed: " + installhint.QtHint() + "\n"
	h.Rimokon("remote", "--window").Want(1, "", "rimokon: "+why)

	h.Rimokon("cast", "--window").Want(1, "", "rimokon: "+strings.Replace(why, "remote", "cast", 1))
	said := h.Rimokon("palette")
	if said.Code != 1 || strings.Count(said.Err, "isn't installed") != 1 || !strings.Contains(said.Err, "rimokon: the window didn't open: Qt's module") {
		t.Errorf("exit %d, %q", said.Code, said.Err)
	}
}

// Over ssh there's no desktop, and Qt would only crash.
func TestWithoutQuickshellAndWithoutADesktop(t *testing.T) {
	h := plainHome(t, "").Without("QT_QPA_PLATFORM")
	h.Rimokon("remote", "--window").Want(1, "", "rimokon: the remote window didn't open: there's no desktop here to open a window on\n")
	if got := qtCalls(h); got != nil {
		t.Errorf("Qt was started: %q", got)
	}
}

// Where both are there, it's Quickshell's.
func TestQuickshellComesBeforeQt(t *testing.T) {
	h := plainHome(t, "")
	fakeQS(h, true, true)
	h.Rimokon("remote", "--window").Want(0, "", "")
	h.Rimokon("remote", "--window", "--check").Want(0, "the remote window opens with "+h.Path("bin/qs")+"\n", "")
	if got := qtCalls(h); got != nil {
		t.Errorf("Qt was asked: %q", got)
	}
}
