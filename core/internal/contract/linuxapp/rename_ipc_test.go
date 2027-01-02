//go:build linux

package linuxapp

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Run the actual widget's IPC handlers in Quickshell with just its actions
// replaced by counters. There's one target, the widget's own.
func TestWidgetAnswersItsShortcuts(t *testing.T) {
	s := newSmoke(t)
	source := readSource(t, ".config", "omarchy", "plugins", "eyad.rimokon", "Panel.qml")
	var handlers strings.Builder
	for {
		_, rest, ok := strings.Cut(source, "  IpcHandler {\n")
		if !ok {
			break
		}
		body, tail, ok := strings.Cut(rest, "\n  }")
		if !ok {
			t.Fatal("unterminated widget IPC handler")
		}
		handlers.WriteString("  IpcHandler {\n" + body + "\n  }\n")
		source = tail
	}
	s.app = filepath.Join(s.home, "ipc")
	s.write("ipc/shell.qml", `import QtQuick
import Quickshell
import Quickshell.Io
ShellRoot {
 id: root
 property string ipcTarget: "eyad.rimokon"
 property int remotes: 0
 property int notices: 0
 function toggleRemote(){ remotes++ }
 QtObject {
  id: media
  property string summary: JSON.stringify({remote:root.remotes,volume:root.notices})
  function applyTvVolume(name,level,muted){ if(name==="den" && level===39 && muted===true) root.notices++ }
 }
`+handlers.String()+"\n}\n", 0600)
	s.start("remote")
	call := func(target string, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, s.qs, append([]string{"-p", s.app, "ipc", "call", target}, args...)...)
		cmd.Env = s.env
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	var state map[string]int
	end := time.Now().Add(10 * time.Second)
	for time.Now().Before(end) {
		out, err := call("eyad.rimokon", "status")
		if err == nil && json.Unmarshal([]byte(out), &state) == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if state == nil {
		t.Fatalf("new IPC target did not start: %s", s.log())
	}
	for _, args := range [][]string{{"remote"}, {"tvVolume", "den", "39", "true"}} {
		if out, err := call("eyad.rimokon", args...); err != nil || out != "" {
			t.Fatalf("%v: %q (%v)", args, out, err)
		}
	}
	out, err := call("eyad.rimokon", "status")
	if err != nil || json.Unmarshal([]byte(out), &state) != nil || state["remote"] != 1 || state["volume"] != 1 {
		t.Fatalf("the shortcuts didn't reach the widget once each: %q (%v)", out, err)
	}
	// (an app from before the update is asked for a target it doesn't have: that's no failure to Quickshell)
	if out, err := call("eyad.beam", "remote"); out != "Target not found." || err != nil {
		t.Errorf("the former widget's target still answers: %q (%v)", out, err)
	}
}
