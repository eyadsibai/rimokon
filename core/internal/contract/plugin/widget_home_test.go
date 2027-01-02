//go:build linux || darwin

package plugin

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// widgetHome is a home whose folder shell has the widget as Plugin, with Omarchy's own controls. What
// it runs is looked for in fake, and there are a few tools. Only the panel's window is another:
// Omarchy's needs a desktop to be a layer of.
func widgetHome(t *testing.T) (qs, home string) {
	t.Helper()
	qs, omarchy, entries := omarchyShell(t)
	ui := filepath.Join(omarchy, "shell", "Ui")
	home = contract.New(t).Dir
	link := func(from, to string) {
		t.Helper()
		if err := os.Symlink(from, to); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"shell/Ui", "fake", "tools"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link(filepath.Join(omarchy, "shell", "Commons"), filepath.Join(home, "shell/Commons"))
	link(pluginPath(), filepath.Join(home, "shell/Plugin"))
	for _, entry := range entries {
		if entry.Name() != "KeyboardPanel.qml" {
			link(filepath.Join(ui, entry.Name()), filepath.Join(home, "shell/Ui", entry.Name()))
		}
	}
	write(t, filepath.Join(home, "shell/Ui/KeyboardPanel.qml"), `import QtQuick
Item {
  property var anchorItem; property var bar; property var owner; property var focusTarget
  property bool open: false
  property real contentWidth: 0
  property real contentHeight: 0
  function fittedContentWidth(w) { return w }
  function fittedContentHeight(h, most) { return h }
  y: 40; width: contentWidth; height: contentHeight
}
`, 0o600)
	for _, tool := range []string{"sh", "cat", "sleep", "stat", "readlink", "mv"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Fatal(err)
		}
		link(path, filepath.Join(home, "tools", tool))
	}
	return qs, home
}
