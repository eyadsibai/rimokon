//go:build linux

package linuxapp

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/qthost"
)

// The windows are the same files with Quickshell and without it, so their tests are too: RIMOKON_LINUX_APP_ON=qt runs
// them on a stand-in for the qs command that is rimokon's own host (internal/qthost), with Qt's qml command (#162).

func underPlainQt() bool { return os.Getenv("RIMOKON_LINUX_APP_ON") == "qt" }

// quickshellOnly skips a test of something that is only there with Quickshell.
func quickshellOnly(t *testing.T, why string) {
	t.Helper()
	if underPlainQt() {
		t.Skip("only with Quickshell: " + why)
	}
}

// fixture is the name that one of this test's stand-ins has for the app (withFixtureCommands).
func fixture(name string) string {
	if underPlainQt() {
		return "bin/" + name
	}
	return "bin/" + name + "-fixture"
}

// plainQt is a qs that runs the windows without Quickshell.
func plainQt(t *testing.T) string {
	t.Helper()
	missing := ""
	switch {
	case qthost.QML() == "":
		missing = "needs Qt 6's qml command"
	case !hasQtModule("QtWebSockets"):
		missing = "needs Qt's QML module QtWebSockets"
	}
	if missing != "" {
		t.Fatal("RIMOKON_LINUX_APP_ON=qt " + missing)
	}
	h := contract.New(t)
	host := h.Path("install/bin", qthost.Name)
	if err := os.Symlink("rimokon", host); err != nil {
		t.Fatal(err)
	}
	h.File("install/bin/qs", "#!/bin/sh\nexport RIMOKON_STARTED=1 # the host runs for rimokon alone\nexec '"+host+"' \"$@\"\n", 0o755)
	return h.Path("install/bin/qs")
}

func hasQtModule(name string) bool {
	for _, dir := range []string{"/usr/lib/qt6/qml", "/usr/lib64/qt6/qml", "/usr/lib/x86_64-linux-gnu/qt6/qml", "/usr/lib/aarch64-linux-gnu/qt6/qml"} {
		if _, err := os.Stat(filepath.Join(dir, name, "qmldir")); err == nil {
			return true
		}
	}
	return false
}

// plainFixtures has the host find this test's stand-in for rimokon, though the launcher puts the installation's own
// program first. By another name it wouldn't run it: it knows what the windows may run.
func (s *smoke) plainFixtures() {
	qs := filepath.Join(s.home, "bin/qs")
	if err := os.Remove(qs); err != nil {
		s.t.Fatal(err)
	}
	s.write("bin/qs", "#!/bin/sh\nexport PATH=\"$HOME/bin\"\nexec '"+s.qs+"' \"$@\"\n", 0o755)
}

// plainCopies are the processes of this test's app that runs without Quickshell, which keeps no list of its own.
func (s *smoke) plainCopies() ([]int, error) {
	files, err := filepath.Glob("/proc/[0-9]*/cmdline")
	if err != nil {
		return nil, err
	}
	var pids []int
	for _, file := range files {
		line, err := os.ReadFile(file)
		args := strings.Split(string(line), "\x00")
		if err != nil || filepath.Base(args[0]) != qthost.Name || slices.Contains(args, "ipc") || slices.Contains(args, "--daemonize") {
			continue // it has ended, it's another program, or one that only asks the app or waits for it
		}
		env, err := os.ReadFile(filepath.Join(filepath.Dir(file), "environ"))
		if err != nil || !slices.Contains(strings.Split(string(env), "\x00"), "HOME="+s.home) {
			continue // it has ended, or it's another test's
		}
		pid, err := strconv.Atoi(filepath.Base(filepath.Dir(file)))
		if err != nil {
			return nil, err
		}
		pids = append(pids, pid)
	}
	if len(pids) > 0 {
		s.detached = slices.Clone(pids)
	}
	return pids, nil
}
