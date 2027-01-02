//go:build linux

package linuxapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// patch changes one place in a copy of the app's files.
func (s *smoke) patch(file, old, with string) {
	s.t.Helper()
	path := filepath.Join(s.app, file)
	text, err := os.ReadFile(path)
	if err != nil {
		s.t.Fatal(err)
	}
	if strings.Count(string(text), old) != 1 {
		s.t.Fatalf("%s: not one %q", file, old)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(text), old, with, 1)), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// At its edge the touchpad has the cursor put back in its middle, and passes over the moves until it's there. Only
// Hyprland can move the cursor. On another desktop the pad waited for it in vain, and lost each stroke's end (#162).
func TestTheTouchpadGoesOnAtItsEdge(t *testing.T) {
	for _, tc := range []struct {
		desktop, signature string
		travelled          float64
		asked              bool
	}{
		{"Hyprland", "sim-linuxapp", 20, true},
		{"another desktop", "", 40, false},
	} {
		t.Run(tc.desktop, func(t *testing.T) {
			s := newSmoke(t)
			s.withProbes()
			s.patch("RemotePad.qml", "    onPositionChanged: function(mouse) {", "    onPositionChanged: function(mouse) { move(mouse) }\n    function move(mouse) {")
			s.patch("RemotePad.qml", "  MouseArea {\n    id: pad\n", "  function testEdge() { pad.move({ x: 10, y: 10 }); pad.move({ x: 20, y: 20 }) }\n  MouseArea {\n    id: pad\n")
			s.patch("RemoteWindow.qml", "  function testHoldPad() {", "  function testEdge() { pad.testEdge() }\n  function testHoldPad() {")
			s.patch("shell.qml", "    function testHoldPad(): void {", "    function testEdge(): void { remoteLoader.item.testEdge() }\n    function testHoldPad(): void {")
			s.write("bin/hyprctl", "#!/bin/sh\nprintf '%s\\n' \"hyprctl $*\" >> \"$HOME/calls.log\"\n[ \"$1\" != cursorpos ] || echo '5, 5'\n", 0o755)
			s.start("remote", "HYPRLAND_INSTANCE_SIGNATURE="+tc.signature)
			s.waitFor("connection", func(state appState) bool { return state.Connected })
			s.call("testHoldPad")
			s.call("testEdge")
			s.waitFor("the moves", func(state appState) bool { return state.Pad != nil && state.Pad.Travelled == tc.travelled })
			if tc.asked {
				s.until("the cursor's move", func() bool { return strings.Contains(s.calls(), "hyprctl eval hl.dispatch(hl.dsp.cursor.move(") })
			}
			s.quit()
			if asked := strings.Contains(s.calls(), "cursorpos"); asked != tc.asked {
				t.Errorf("Hyprland was asked: %t", asked)
			}
		})
	}
}
