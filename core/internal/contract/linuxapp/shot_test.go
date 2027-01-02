//go:build linux

package linuxapp

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The camera button saves what the TV shows, copies it and says where it went, or why it couldn't. A script beside
// the window does that, so it's found in a folder with a space in its name too (#162).
func TestAScreenshotSaysWhereItWent(t *testing.T) {
	for _, tc := range []struct {
		name, answer string
		calls        []string
	}{
		{"saved", `echo "a picture" > "$HOME/tv.png"; echo "Saved:"; echo "$HOME/tv.png"`,
			[]string{"wl-copy --type image/png: a picture", "notify-send -i HOME/tv.png Screenshot of the TV HOME/tv.png"}},
		{"refused", `echo "beam: trying" >&2; echo "beam: the TV is off" >&2; exit 1`,
			[]string{"notify-send -u critical Screenshot of the TV beam: the TV is off"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSmoke(t)
			s.withProbes()
			s.patch("RemoteWindow.qml", "  function testHoldPad() {", "  function testShot() { takeShot() }\n  function testHoldPad() {")
			s.patch("shell.qml", "    function testHoldPad(): void {", "    function testShot(): void { remoteLoader.item.testShot() }\n    function testHoldPad(): void {")
			folder := filepath.Join(s.home, "the app")
			if err := os.Rename(s.app, folder); err != nil {
				t.Fatal(err)
			}
			s.app = folder
			s.write("bin/beam", strings.Replace(fakeBeam, "case \"$*\" in\n", "case \"$*\" in\n  \"tv shot\") "+tc.answer+" ;;\n", 1), 0o755)
			s.write("bin/wl-copy", "#!/bin/sh\nprintf '%s\\n' \"wl-copy $*: $(cat)\" >> \"$HOME/calls.log\"\n", 0o755)
			s.write("bin/notify-send", "#!/bin/sh\nprintf '%s\\n' \"notify-send $*\" >> \"$HOME/calls.log\"\n", 0o755)
			tail, err := exec.LookPath("tail")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(tail, filepath.Join(s.home, "bin/tail")); err != nil {
				t.Fatal(err)
			}
			s.start("remote")
			s.waitFor("connection", func(state appState) bool { return state.Connected })
			s.call("testShot")
			for _, call := range tc.calls {
				requireCalls(t, s, strings.ReplaceAll(call, "HOME", s.home))
			}
			s.quit()
			if !strings.Contains(s.calls(), "beam -t =living_room tv shot") {
				t.Errorf("another TV was asked: %s", s.calls())
			}
		})
	}
}
