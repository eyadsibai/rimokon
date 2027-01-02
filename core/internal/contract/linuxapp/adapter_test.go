//go:build linux

package linuxapp

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// lacking is how qmllint says that something isn't there, of a type of the adapter's or of a type's own name.
var lacking = regexp.MustCompile(`was not found\. Did you|Failed to import|Could not find property|no matching signal found for handler|` +
	`not found on type "(Quickshell|ShellRoot|FloatingWindow|LazyLoader|Process|StdioCollector|SplitParser|FileView|IpcHandler|Bridge)"`)

// What the windows use of Quickshell is in apps/linux/plain too, or they would stop working where there's only Qt (#162).
func TestTheAdapterHasAllThatTheWindowsUse(t *testing.T) {
	const lint, modules = "/usr/lib/qt6/bin/qmllint", "/usr/lib/qt6/qml"
	if _, err := os.Stat(lint); err != nil || !hasQtModule("QtWebSockets") {
		if os.Getenv("RIMOKON_LINUX_APP_QS_REQUIRED") == "1" {
			t.Fatalf("the Linux app job needs qmllint (%v) and QtWebSockets", err)
		}
		t.Skip("needs qmllint and Qt's QML module QtWebSockets")
	}
	app := contract.Repo("apps", "linux")
	adapter := filepath.Join(app, "plain")
	// Qt's own modules without Quickshell's, which would be found first
	qt := t.TempDir()
	entries, err := os.ReadDir(modules)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() != "Quickshell" {
			if err := os.Symlink(filepath.Join(modules, entry.Name()), filepath.Join(qt, entry.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	missing := func(files ...string) []string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, lint, append([]string{"--bare", "-I", adapter, "-I", qt}, files...)...)
		cmd.Env = append(os.Environ(), "HOME="+qt)
		out, err := cmd.CombinedOutput()
		if ctx.Err() != nil || len(out) == 0 {
			t.Fatalf("qmllint: %v, %v", ctx.Err(), err)
		}
		var all []string
		for line := range strings.Lines(string(out)) {
			if lacking.MatchString(line) {
				all = append(all, strings.TrimSpace(line))
			}
		}
		return all
	}

	files := appQML(t, app, filepath.Join(app, "Rimokon"), adapter, filepath.Join(adapter, "Quickshell"), filepath.Join(adapter, "Quickshell/Io"),
		filepath.Join(adapter, "Rimokon/Bridge"))
	if found := missing(files...); len(found) > 0 {
		t.Errorf("the windows use what apps/linux/plain doesn't have:\n%s", strings.Join(found, "\n"))
	}

	// A page that does is found
	bad := filepath.Join(t.TempDir(), "Bad.qml")
	if err := os.WriteFile(bad, []byte(`import QtQuick
import Quickshell
import Quickshell.Io
ShellRoot {
  SocketServer { }
  Process { workingDirectory: "/"; onNews: {} }
  Component.onCompleted: Quickshell.iconPath("x")
}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	said := strings.Join(missing(bad), "\n")
	for _, name := range []string{"SocketServer", "workingDirectory", "onNews", "iconPath"} {
		if !strings.Contains(said, name) {
			t.Errorf("%s isn't missed: %s", name, said)
		}
	}
}

// Qt.quit() asks each window to close, and a window on plain Qt only hides then, as the app may still have work. So it
// would go on without a window (#162).
func TestTheWindowsEndWithExit(t *testing.T) {
	app := contract.Repo("apps", "linux")
	for _, path := range appQML(t, app, filepath.Join(app, "Rimokon")) {
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(text), "Qt.quit") {
			t.Errorf("%s: use Qt.exit(0)", filepath.Base(path))
		}
	}
}
