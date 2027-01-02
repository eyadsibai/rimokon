//go:build linux

package linuxapp

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
		{"refused", `echo "rimokon: trying" >&2; echo "rimokon: the TV is off" >&2; exit 1`,
			[]string{"notify-send -u critical Screenshot of the TV rimokon: the TV is off"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSmoke(t)
			s.withProbes()
			s.patch("RemoteWindow.qml", "  function testHoldPad() {", "  function testShot() { takeShot() }\n  function testHoldPad() {")
			s.patch("shell.qml", "    function testHoldPad(): void {", "    function testShot(): void { remoteLoader.item.testShot() }\n    function testHoldPad(): void {")
			s.moveApp("the app")
			s.write("bin/rimokon", strings.Replace(fakeRimokon, "case \"$*\" in\n", "case \"$*\" in\n  \"tv shot\") "+tc.answer+" ;;\n", 1), 0o755)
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
			if !strings.Contains(s.calls(), "rimokon -t =living_room tv shot") {
				t.Errorf("another TV was asked: %s", s.calls())
			}
		})
	}
}

// moveApp gives the folder of this test's own copy of the app another name.
func (s *smoke) moveApp(name string) {
	s.t.Helper()
	s.copyApp()
	folder := filepath.Join(s.home, name)
	if err := os.Rename(s.app, folder); err != nil {
		s.t.Fatal(err)
	}
	s.app = folder
}

// Someone's checkout can be in any folder. In one whose name an address writes another way, the windows showed the names of
// their texts ("remote.windowTitle") in place of the texts.
func TestTheWindowsHaveTheirTextsInAnyFolder(t *testing.T) {
	s := newSmoke(t)
	s.moveApp("My apps, 100% #1 é")
	s.start("remote")
	if state := s.waitFor("connection", func(state appState) bool { return state.Connected }); !slices.Equal(state.Titles, []string{"Rimokon remote"}) {
		t.Errorf("the window's title is %q", state.Titles)
	}
	s.quit()
}
