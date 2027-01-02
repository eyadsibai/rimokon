//go:build linux || darwin

package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
}

func privateEnv(home, path string) []string {
	env := []string{"PATH=" + path, "HOME=" + home, "TMPDIR=" + home,
		"XDG_CONFIG_HOME=" + filepath.Join(home, "config"), "XDG_STATE_HOME=" + filepath.Join(home, "state"),
		"XDG_DATA_HOME=" + filepath.Join(home, "data"), "XDG_CACHE_HOME=" + filepath.Join(home, "cache"),
		"XDG_RUNTIME_DIR=" + filepath.Join(home, "run"), "DBUS_SESSION_BUS_ADDRESS=unix:path=" + filepath.Join(home, "run/bus"),
		"DBUS_SYSTEM_BUS_ADDRESS=unix:path=" + filepath.Join(home, "run/bus"), "RIMOKON_NO_DISCOVERY=1"}
	if fonts := os.Getenv("FONTCONFIG_FILE"); fonts != "" { // other fonts than this computer's: CI has DejaVu alone
		env = append(env, "FONTCONFIG_FILE="+fonts)
	}
	return env
}

func installCommand(t *testing.T) string {
	t.Helper()
	// Join Service.qml's quoted JS fragments, including any escaped characters, as the actual button does.
	expr := section(t, qml(t, "Service"), "property string installCommand:", "\n  function runInstall")
	var command strings.Builder
	for _, literal := range regexp.MustCompile(`"(?:[^"\\]|\\.)*"`).FindAllString(expr, -1) {
		var part string
		if err := json.Unmarshal([]byte(literal), &part); err != nil {
			t.Fatal(err)
		}
		command.WriteString(part)
	}
	if command.Len() == 0 {
		t.Fatal("installCommand is empty")
	}
	return command.String()
}

// Run only the actual command-selection expression, with every package manager replaced by
// a harmless script and no host tools on PATH. No package is installed by these tests.
func runInstall(t *testing.T, tools []string, wantCode int) (calls []string, stdout string) {
	t.Helper()
	home := t.TempDir()
	fake := filepath.Join(home, "bin")
	mkdir(t, fake)
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		does := `echo "` + tool + ` $*" >>"$HOME/calls"`
		if name, says, ok := strings.Cut(tool, "="); ok {
			tool, does = name, "echo "+says
		}
		write(t, filepath.Join(fake, tool), "#!"+sh+"\n"+does+"\n", 0o755)
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bash, "-c", installCommand(t))
	cmd.Env, cmd.Dir = privateEnv(home, fake), home
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || ctx.Err() != nil {
			t.Fatalf("install selection: %v", err)
		}
		code = exit.ExitCode()
	}
	if code != wantCode {
		t.Fatalf("install selection exit %d, want %d: %s", code, wantCode, stderr.String())
	}
	data, err := os.ReadFile(filepath.Join(home, "calls"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(data) > 0 {
		calls = strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	}
	return calls, string(out)
}

func TestInstallRimokon_ArchTakesTheAURPackage(t *testing.T) {
	calls, _ := runInstall(t, []string{"pacman", "yay", "paru"}, 0)
	equal(t, "package manager", calls, []string{"yay -S --needed rimokon-bin"})
	calls, _ = runInstall(t, []string{"pacman", "paru", "nix"}, 0)
	equal(t, "package manager", calls, []string{"paru -S --needed rimokon-bin"})
	calls, out := runInstall(t, []string{"pacman", "nix"}, 1)
	if len(calls) != 0 {
		t.Errorf("unexpected package manager calls: %v", calls)
	}
	contains(t, out, "aur.archlinux.org/packages/rimokon-bin")
}

func TestInstallRimokon_ElsewhereNixThenHomebrewThenTheGuide(t *testing.T) {
	calls, _ := runInstall(t, []string{"nix", "brew"}, 0)
	equal(t, "package manager", calls, []string{"nix profile install github:eyadsibai/rimokon"})
	calls, _ = runInstall(t, []string{"brew"}, 0)
	equal(t, "package manager", calls, []string{"brew install eyadsibai/tap/rimokon"})
	calls, out := runInstall(t, nil, 1)
	if len(calls) != 0 {
		t.Errorf("unexpected package manager calls: %v", calls)
	}
	contains(t, out, "https://github.com/eyadsibai/rimokon#install")
}

// Update Rimokon is the same button. One that's from Nix is upgraded there, whatever else the computer has: to install it
// again says that it's there already, and leaves the old one.
func TestUpdateOfARimokonFromNix(t *testing.T) {
	for _, others := range [][]string{nil, {"pacman", "yay"}, {"brew"}} {
		calls, _ := runInstall(t, append([]string{"rimokon=0.1", "readlink=/nix/store/abc-rimokon/bin/rimokon", "nix"}, others...), 0)
		equal(t, "with "+strings.Join(others, " "), calls, []string{"nix profile upgrade rimokon"})
	}
	calls, _ := runInstall(t, []string{"rimokon=0.1", "readlink=/usr/bin/rimokon", "nix", "pacman", "yay"}, 0)
	equal(t, "one from the AUR", calls, []string{"yay -S --needed rimokon-bin"})
}

// The widget can be there before the program. Its panel installs Rimokon in a terminal, and goes on
// by itself once it's there, however it came.
func TestPanelInstallsRimokonAndGoesOn(t *testing.T) {
	for how, press := range map[string]string{"a click": "press needs", "Return": "key Return"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			looks, calls := useDesk(t, map[string]string{"": home(denOn, denOnly, noSpeaker), "-not-yet": ""},
				[]string{"open", "hurry", "see Install Rimokon", "idle", press}, "den · On · YouTube · TV speakers 12")
			if l := looks[4]; !l.has("Rimokon", "Not installed yet") || !slices.Equal(l.Stops, []string{"needs", "refresh"}) || l.Lit {
				t.Errorf("before the program is there: %+v", l)
			}
			if l := looks[5]; l.Open || !l.Lit {
				t.Errorf("once it is there: %+v", l)
			}
			ran, asked, _ := strings.Cut(calls, "\n")
			contains(t, ran, "terminal: ", "rimokon-bin")
			contains(t, asked, "status --json\n")
			excludes(t, calls, "remote --window\n")
		})
	}
}

// What's needed first has one button, which opens a terminal for it, and Return presses it.
func TestPanelDoesWhatIsNeededFirst(t *testing.T) {
	den := home(denOn, denOnly, noSpeaker)
	for name, c := range map[string]struct{ status, terminal string }{
		"set up": {`{` + noTV + noSpeaker + `"setup":{"configured":false}}`, "rimokon setup"},
		"pair":   {with(den, `"can_level"`, `"paired":false,"can_level"`), "rimokon -t =den pair"},
		"update": {with(den, can, ""), installCommand(t)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			looks, calls := useDesk(t, map[string]string{"": c.status}, []string{"open", "idle", "key Return", "asked " + c.terminal}, "")
			if n := strings.Count(calls, "terminal: "); n != 1 {
				t.Errorf("%d terminals were opened:\n%s", n, calls)
			}
			if looks[3].Open {
				t.Error("the panel stays open over the terminal")
			}
		})
	}
}

// What kept the remote from opening is said, and isn't remembered: the next press asks again. That
// it can is remembered, so the press after that doesn't.
func TestPanelAsksAgainWhetherTheRemoteOpens(t *testing.T) {
	looks, calls := useDesk(t, map[string]string{"": home(denOn, denOnly, noSpeaker), "-window": "rimokon: the remote window needs Quickshell (qs)"},
		[]string{"open", "see The remote needs Quickshell (pacman -S quickshell)", "idle", "press remote", "rest", "idle", "open", "see den", "idle", "press remote", "rest", "idle"}, "")
	if looks[5].Open || !looks[8].Open || looks[11].Open {
		t.Errorf("open: %t with the remote there, %t when asked to, and %t with the remote there again", looks[5].Open, looks[8].Open, looks[11].Open)
	}
	if n := strings.Count(calls, "remote --window --check\n"); n != 2 {
		t.Errorf("asked whether the remote opens %d times, want 2:\n%s", n, calls)
	}
	if n := strings.Count(calls, "-t =den remote --window\n"); n != 2 {
		t.Errorf("opened the remote %d times, want 2:\n%s", n, calls)
	}
}

// It could open when the panel asked, and can't any more: Quickshell went since then. The panel, which got out of the
// way, comes back with the reason, and the next press asks anew.
func TestPanelComesBackWhenTheRemoteDoesntOpen(t *testing.T) {
	const why = "The remote needs Quickshell (pacman -S quickshell)"
	looks, calls := useDesk(t, map[string]string{"": home(denOn, denOnly, noSpeaker), "-gone": "rimokon: the remote window needs Quickshell (qs)"},
		[]string{"open", "see den", "idle", "press remote", "see " + why, "idle", "press remote", "gone den", "idle"}, "")
	if looks[3].has(why) || !looks[5].Open || looks[8].Open {
		t.Errorf("before the press %+v,\nonce it didn't open %+v,\nand once it did %+v", looks[3], looks[5], looks[8])
	}
	// As the panel opens, as it's back, and before the next try
	if n := strings.Count(calls, "remote --window --check\n"); n != 3 {
		t.Errorf("asked whether the remote opens %d times, want 3:\n%s", n, calls)
	}
	if n := strings.Count(calls, "-t =den remote --window\n"); n != 2 {
		t.Errorf("opened the remote %d times, want 2:\n%s", n, calls)
	}
}

// A remote that can't open says why in the panel, which comes back for that.
func TestPanelSaysWhyTheRemoteDoesntOpen(t *testing.T) {
	looks, calls := useDesk(t, map[string]string{"": home(denOn, denOnly, noSpeaker), "-no-window": "rimokon: the remote window needs Quickshell (qs)"},
		[]string{"rest", "call remote", "see The remote needs Quickshell (pacman -S quickshell)"}, "den")
	if !looks[3].Open {
		t.Errorf("nothing shows: %+v", looks[3])
	}
	if got := asked(calls); len(got) != 0 {
		t.Errorf("rimokon was asked %q", got)
	}
}

func TestTidy_QMLLint(t *testing.T) {
	const lint = "/usr/lib/qt6/bin/qmllint"
	omarchy := os.Getenv("OMARCHY_PATH")
	if omarchy == "" {
		omarchy = "/usr/share/omarchy"
	}
	shell := filepath.Join(omarchy, "shell")
	for _, path := range []string{lint, filepath.Join(shell, "Commons/qmldir")} {
		st, err := os.Stat(path)
		needQML(t, err == nil && st.Mode().IsRegular(), "needs qmllint and Omarchy's shell")
	}
	home := t.TempDir()
	mkdir(t, filepath.Join(home, "run"))
	mkdir(t, filepath.Join(home, "qs"))
	for _, module := range []string{"Commons", "Ui"} {
		if err := os.Symlink(filepath.Join(shell, module), filepath.Join(home, "qs", module)); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	args := append([]string{"-I", home, "-I", "/usr/lib/qt6/qml"}, matchingFiles(t, "*.qml")...)
	cmd := exec.CommandContext(ctx, lint, args...)
	cmd.Env, cmd.Dir = privateEnv(home, "/usr/bin:/bin"), home
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if ctx.Err() != nil || err != nil && !errors.As(err, &exit) {
		t.Fatalf("qmllint: %v", err)
	}
	// qmllint exits 1 when it has warnings: any other exit, or one with no warning said, is a
	// failed run, not a clean one
	said := false
	// These are outer IDs/model roles in QML delegates and Omarchy's untyped Style/bar members.
	for _, line := range strings.Split(string(out), "\n") {
		said = said || strings.HasPrefix(line, "Warning") || strings.HasPrefix(line, "Error")
		if (strings.HasPrefix(line, "Warning") || strings.HasPrefix(line, "Error")) && !strings.HasSuffix(line, "[unqualified]") && !strings.HasSuffix(line, "[missing-property]") {
			t.Error(line)
		}
	}
	if err != nil && (exit.ExitCode() != 1 || !said) {
		t.Fatalf("qmllint: %v, with no warning to say why:\n%s", err, out)
	}
}

// needQML skips a test that needs Quickshell, qmllint or Omarchy's shell when they aren't
// here, or fails it under RIMOKON_PLUGIN_QML=1: the checks job's step that installs them (ci.yml)
// sets it, so they can't quietly stop running there. The other strict runs don't have them.
func needQML(t *testing.T, ok bool, why string) {
	t.Helper()
	if ok {
		return
	}
	if os.Getenv("RIMOKON_PLUGIN_QML") == "1" {
		t.Fatalf("%s (RIMOKON_PLUGIN_QML is set)", why)
	}
	t.Skip(why)
}
