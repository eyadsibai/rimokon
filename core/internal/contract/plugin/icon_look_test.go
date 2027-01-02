//go:build linux || darwin

package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Omarchy gives a widget its bar: the colour of the bar's own icons, which over a picture isn't the
// popups', and whether the bar runs down the side. The widget's icon has that colour, and takes as
// much room as one of Omarchy's own icons in the same bar, which a number beside it would change.
func TestTheBarIconLooksLikeOmarchysOwn(t *testing.T) {
	qs, _, folder := widgetHome(t)
	write(t, filepath.Join(folder, "fake/rimokon"), `#!/bin/sh
case "$*" in *"status --json") cat "$HOME/status" ;; log*) cat >/dev/null ;; esac
`, 0o700)
	write(t, filepath.Join(folder, "status"), home(denOn, denOnly, noSpeaker), 0o600)
	write(t, filepath.Join(folder, "shell/shell.qml"), `import QtQuick
import Quickshell
import qs.Ui
import "Plugin" as Plugin
ShellRoot {
  component ABar: PluginBarApi {
    pluginId: "eyad.rimokon"; moduleName: "eyad.rimokon"; fontFamily: "monospace"
    shell: QtObject { function serviceFor(id) { return service } }
    foreground: "#ff0000"; barForeground: "#22aa44"; background: "#000000"; urgent: "#ff0000"
  }
  Plugin.Service { id: service }
  ABar { id: across; barSize: 26 }
  ABar { id: down; barSize: 40; vertical: true; position: "left" }
  FloatingWindow {
    implicitWidth: 400
    implicitHeight: 200
    Row {
      spacing: 20
      Plugin.Panel { id: panelAcross; bar: across; width: implicitWidth; height: implicitHeight }
      BarIconButton { id: ownAcross; bar: across; text: "x" }
      Plugin.Panel { id: panelDown; bar: down; width: implicitWidth; height: implicitHeight }
      BarIconButton { id: ownDown; bar: down; text: "x" }
    }
  }
  // The colours of what's drawn in the bar, where the panel that opens isn't
  function colours(item) {
    if (!item.visible || typeof item.open === "boolean") return []
    let all = item.font !== undefined && item.text ? [String(item.color)] : []
    for (let i = 0; i < item.children.length; i++) all = all.concat(colours(item.children[i]))
    return all
  }
  function look(icon) { return { colours: colours(icon), width: icon.implicitWidth, height: icon.implicitHeight } }
  Timer {
    interval: 50; repeat: true; running: true
    onTriggered: {
      if (!service.loaded || !colours(panelAcross).length || !colours(panelDown).length) return
      console.log("LOOK " + JSON.stringify([panelAcross, ownAcross, panelDown, ownDown].map(look)))
      Qt.quit()
    }
  }
}
`, 0o600)
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, qs, "-p", filepath.Join(folder, "shell"))
	cmd.Env = append(privateEnv(folder, filepath.Join(folder, "fake")+":"+filepath.Join(folder, "tools")), "QT_QPA_PLATFORM=offscreen", "LANG=C.UTF-8", "NO_COLOR=1")
	cmd.Dir = folder
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	type look struct {
		Colours       []string
		Width, Height float64
	}
	var looks []look
	for line := range strings.Lines(out.String()) {
		if _, text, ok := strings.Cut(line, "LOOK "); ok && json.Unmarshal([]byte(text), &looks) != nil {
			t.Fatal(line)
		}
	}
	if err != nil || len(looks) != 4 {
		t.Fatalf("Quickshell: %v\n%s", err, out.String())
	}
	for i, name := range []string{"across the screen", "down its side"} {
		widget, own := looks[2*i], looks[2*i+1]
		if widget.Width != own.Width || widget.Height != own.Height || widget.Width == 0 || widget.Height == 0 {
			t.Errorf("in a bar %s the icon is %v by %v, and Omarchy's %v by %v", name, widget.Width, widget.Height, own.Width, own.Height)
		}
		if strings.Join(widget.Colours, " ") != strings.Join(own.Colours, " ") || len(widget.Colours) != 1 {
			t.Errorf("in a bar %s it's drawn in %q, and Omarchy's in %q", name, widget.Colours, own.Colours)
		}
	}
	if looks[0].Width == looks[2].Width && looks[0].Height == looks[2].Height {
		t.Errorf("the two bars give the same room, so this tests nothing: %+v", looks)
	}
}
