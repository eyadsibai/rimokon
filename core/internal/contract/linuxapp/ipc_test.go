//go:build linux || darwin

package linuxapp

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
)

func appHome(t *testing.T) *contract.Home {
	t.Helper()
	h := contract.New(t)
	if err := os.MkdirAll(h.Path("install/app"), 0700); err != nil {
		t.Fatal(err)
	}
	h.File("install/app/shell.qml", "// The IPC stand-in implements this app.\n", 0644)
	h.ForbidTools("omarchy-shell", "cast")
	return h.With("RIMOKON_APP_DIR=" + h.Path("install/app"))
}

func fakeQS(h *contract.Home, running, answers bool) {
	if running {
		h.File("qs-up", "", 0600)
	}
	reply := "exit 0"
	if !answers {
		reply = "exit 1"
	}
	h.Stub("qs", `case "$*" in
  *" ipc show") [ -e "$HOME/qs-up" ]; exit $? ;;
  *" ipc call rimokon state")
    if [ -e "$HOME/qs-up" ]; then
      printf '%s\n' "$*" >> "$HOME/qs-state-calls"
      if [ -e "$HOME/qs-wrong-window" ] && [ ! -e "$HOME/qs-first-state" ]; then
        : > "$HOME/qs-first-state"
        printf '%s\n' '{"windows":["cast"]}'
      else
        printf '%s\n' '{"windows":["remote","cast"]}'
      fi
      exit 0
    fi
    exit 255 ;;
  *" ipc call "*)
    printf '%s|%s\n' "${RIMOKON_WINDOW:-}" "$*" >> "$HOME/qs-calls"
    [ -e "$HOME/qs-up" ] || exit 255
    `+reply+` ;;
esac
printf '%s|%s\n' "${RIMOKON_WINDOW:-}" "$*" >> "$HOME/qs-calls"
: > "$HOME/qs-up"
exit 0`)
}

func callLog(t *testing.T, h *contract.Home) string {
	t.Helper()
	calls, err := os.ReadFile(h.Path("qs-calls"))
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(calls), h.Path("install/app"), "APP")
}

func linuxOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the Quickshell app runs on Linux")
	}
}

func TestNativeWindowExisting(t *testing.T) {
	linuxOnly(t)
	h := appHome(t)
	fakeQS(h, true, true)
	h.Rimokon("cast", "--window").Want(0, "", "")
	h.Rimokon("remote", "--window", "--toggle").Want(0, "", "")
	if got := callLog(t, h); got != "|-p APP ipc call rimokon open cast\n|-p APP ipc call rimokon toggle remote\n" {
		t.Errorf("qs calls %q", got)
	}
}

func TestNativeWindowStartsAndWaitsForRequestedWindow(t *testing.T) {
	linuxOnly(t)
	h := appHome(t)
	fakeQS(h, false, true)
	h.File("qs-wrong-window", "", 0600)
	h.Rimokon("remote", "--window", "--toggle").Want(0, "", "")
	if got := callLog(t, h); got != "|-p APP ipc call rimokon toggle remote\n|-p APP ipc call rimokon open remote\nremote|--no-duplicate -p APP\n|-p APP ipc call rimokon open remote\n" {
		t.Errorf("qs calls %q", got)
	}
	states, err := os.ReadFile(h.Path("qs-state-calls"))
	if err != nil || strings.Count(string(states), "ipc call rimokon state") != 2 {
		t.Fatalf("success before the requested window appeared: %q (%v)", states, err)
	}
}

func TestNativeWindowWithoutWritableLock(t *testing.T) {
	linuxOnly(t)
	h := appHome(t)
	fakeQS(h, false, true)
	h.File("blocked", "", 0600)
	h.With("XDG_RUNTIME_DIR="+h.Path("blocked/run")).Rimokon("remote", "--window").Want(0, "", "")
	if got := callLog(t, h); got != "|-p APP ipc call rimokon open remote\nremote|--no-duplicate -p APP\n" {
		t.Errorf("qs calls %q", got)
	}
}

// Quickshell's own way into the background leaves a process behind when the app ends, on a desktop that Qt has no theme
// for, as Sway: one more each time the remote was open (#162). So the launcher puts it there: on its own, away from the
// terminal and from the launcher's end.
func TestTheLauncherPutsQuickshellInTheBackground(t *testing.T) {
	linuxOnly(t)
	h := appHome(t)
	h.Stub("qs", `case "$*" in
  *" ipc call rimokon state") [ -e "$HOME/up" ] || exit 255; echo '{"windows":["remote"]}'; exit 0 ;;
  *" ipc call "*) exit 255 ;;
esac
read -r pid name state parent group session rest < /proc/$$/stat
echo "$*|$pid $session" > "$HOME/started"
: > "$HOME/up"
until [ -e "$HOME/close" ]; do sleep 0.05; done
: > "$HOME/closed"`)
	t.Cleanup(func() { h.File("close", "", 0600) })
	h.Rimokon("remote", "--window").Want(0, "", "")
	started, err := os.ReadFile(h.Path("started"))
	words, ids, _ := strings.Cut(strings.TrimSpace(string(started)), "|")
	pid, session, _ := strings.Cut(ids, " ")
	if err != nil || words != "--no-duplicate -p "+h.Path("install/app") || pid == "" || pid != session {
		t.Errorf("started as %q (%v)", started, err)
	}
	if _, err := os.Stat(filepath.Join("/proc", pid)); err != nil {
		t.Error("the app ended with the command that opened it")
	}
	h.File("close", "", 0600)
	h.Until("the app's own end", func() bool { _, err := os.Stat(h.Path("closed")); return err == nil })
}

// An app that can't be loaded is told at once, not when the time for a start is up.
func TestQuickshellThatCannotLoadTheAppIsToldAtOnce(t *testing.T) {
	linuxOnly(t)
	h := appHome(t)
	h.Stub("qs", `case "$*" in *" ipc call "*) exit 255 ;; esac
exit 254`)
	asked := time.Now()
	h.Rimokon("remote", "--window").Want(1, "", "rimokon: Quickshell didn't start the remote window; see: qs log -p "+h.Path("install/app")+"\n")
	if took := time.Since(asked); took > 8*time.Second {
		t.Errorf("it took %v", took)
	}
}

func TestNativeWindowRefusesUnresponsiveCopy(t *testing.T) {
	linuxOnly(t)
	h := appHome(t)
	fakeQS(h, true, false)
	for _, args := range [][]string{{"cast", "--window"}, {"gui"}} {
		h.Rimokon(args...).Want(1, "", "rimokon: the remote app is running but not answering; see: qs log -p "+h.Path("install/app")+"\n")
	}
	if got := callLog(t, h); got != "|-p APP ipc call rimokon open cast\n|-p APP ipc call rimokon open cast\n" {
		t.Errorf("qs calls %q", got)
	}
}

func TestNativeWindowCheckDoesNotAskQuickshell(t *testing.T) {
	linuxOnly(t)
	h := appHome(t)
	fakeQS(h, false, true)
	h.Rimokon("remote", "--window", "--check").Want(0, "the remote window opens with "+h.Path("bin/qs")+"\n", "")
	if got := callLog(t, h); got != "" {
		t.Errorf("--check ran qs: %q", got)
	}
}

func TestNativeWindowMissingQuickshellAndQt(t *testing.T) {
	linuxOnly(t)
	h := appHome(t)
	needs := "needs Quickshell (the qs command) or Qt 6's qml command: " + installhint.WindowsHint() + "\n"
	for _, tc := range []struct {
		window string
		args   []string
	}{
		{"remote", []string{"remote", "--window"}},
		{"cast", []string{"cast", "--window", "--check"}},
		{"cast", []string{"gui"}},
	} {
		h.Rimokon(tc.args...).Want(4, "", "rimokon: the "+tc.window+" window "+needs)
	}
	h.File("bin/qs", "#!/bin/sh\nexit 0\n", 0o600)
	h.Rimokon("gui").Want(4, "", "rimokon: the cast window "+needs)
}

func TestReviewLocklessStartupForwardsTheRequestedWindow(t *testing.T) {
	linuxOnly(t)
	h := appHome(t)
	h.File("blocked", "", 0600)
	// A competing caster wins --no-duplicate. Its IPC is available, but the remote
	// exists only if the launcher forwards an idempotent open after startup.
	h.Stub("qs", `case "$*" in
  *" ipc call rimokon state")
    if [ -e "$HOME/remote-open" ]; then echo '{"windows":["cast","remote"]}'; else echo '{"windows":["cast"]}'; fi ;;
  *" ipc call rimokon open remote")
    [ -e "$HOME/caster-up" ] || exit 255
    : > "$HOME/remote-open" ;;
  *"--no-duplicate"*) : > "$HOME/caster-up" ;;
  *) exit 1 ;;
esac`)
	h.With("XDG_RUNTIME_DIR="+h.Path("blocked/run")).Rimokon("remote", "--window").Want(0, "", "")
	if _, err := os.Stat(h.Path("remote-open")); err != nil {
		t.Fatalf("startup never forwarded the remote request: %v", err)
	}
}

// An older Rimokon that comes first on the PATH isn't what a new app runs: that's the one it was opened
// by, through the same link, which an upgrade leaves where it is.
func TestANewWindowUsesTheProgramThatOpenedIt(t *testing.T) {
	linuxOnly(t)
	for name, bin := range map[string]string{"its own folder": "install/bin", "a link to it": "install/linked"} {
		t.Run(name, func(t *testing.T) {
			h := appHome(t)
			h.Stub("rimokon", "exit 99")
			if bin != "install/bin" {
				must(t, os.MkdirAll(h.Path(bin), 0o700))
				must(t, os.Symlink("../bin/rimokon", h.Path(bin, "rimokon")))
			}
			fakePathQS(h)
			h.Run("../"+bin+"/rimokon", "remote", "--window").Want(0, "", "")
			wantAppRuns(t, h, h.Path(bin, "rimokon"))
			path, err := os.ReadFile(h.Path("app-path"))
			if err != nil || !strings.HasPrefix(string(path), h.Path(bin)+":"+h.Path("bin")) {
				t.Errorf("the caller's PATH isn't kept after the program's folder: %q (%v)", path, err)
			}
		})
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// wantAppRuns checks which rimokon the app that fakePathQS started finds first.
func wantAppRuns(t *testing.T, h *contract.Home, want string) {
	t.Helper()
	got, err := os.ReadFile(h.Path("app-rimokon"))
	if err != nil || strings.TrimSpace(string(got)) != want {
		t.Errorf("the app runs %q (%v), want %s", got, err, want)
	}
}

func fakePathQS(h *contract.Home) {
	h.Stub("qs", `case "$*" in
  *" ipc call rimokon state") [ -e "$HOME/app-up" ] || exit 255; echo '{"windows":["remote"]}' ;;
  *" ipc call "*) exit 255 ;;
  *"--no-duplicate"*)
    command -v rimokon > "$HOME/app-rimokon"
    printf '%s\n' "$PATH" > "$HOME/app-path"
    : > "$HOME/app-up" ;;
  *) exit 1 ;;
esac`)
}

// In Nix what's on the PATH is a script around the program, in a package of its own that has the app. The
// program is a link in the package's lib, and the script passes its own name on.
func TestAPackagedWindowUsesThePackagesScript(t *testing.T) {
	linuxOnly(t)
	h := appHome(t).Without("RIMOKON_APP_DIR")
	prefix := h.Path("install/package")
	for _, dir := range []string{"bin", "lib/rimokon/bin", "share/rimokon/apps/linux"} {
		must(t, os.MkdirAll(filepath.Join(prefix, dir), 0o700))
	}
	h.File("install/package/share/rimokon/apps/linux/shell.qml", "// installed app\n", 0o644)
	must(t, os.Symlink("../../../../bin/rimokon", filepath.Join(prefix, "lib/rimokon/bin/rimokon")))
	h.File("install/package/bin/rimokon", "#!/bin/sh\nexit 99\n", 0o755)
	fakePathQS(h)
	app := filepath.Join(prefix, "share/rimokon/apps/linux")
	h.With("RIMOKON_APP_DIR="+app).Script(`exec -a "$HOME/install/package/bin/rimokon" "$HOME/install/package/lib/rimokon/bin/rimokon" remote --window`).Wait().Want(0, "", "")
	wantAppRuns(t, h, filepath.Join(prefix, "bin/rimokon"))
}
