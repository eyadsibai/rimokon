//go:build linux || darwin

package linuxapp

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/recorder"
)

// The programs that the tests start from this one's file: what records a voice, and the qml command that
// plain_launcher_test.go has in Qt's place.
func TestMain(m *testing.M) {
	contract.Main(m, contract.Programs{"pw-record": recorder.PipeWire, "qml6": standInQt})
}

const macMessage = "rimokon: on a Mac, the remote and the caster are in the Mac app (Rimokon, in the menu bar)\n"

func choicesHome(t *testing.T) *contract.Home {
	t.Helper()
	h := appHome(t)
	// A request for a named TV is written without its random id, and answered as an app
	// already on that TV answers
	h.Stub("qs", `if [ "$6" = request ]; then
  req=$7
  field() { printf '%s' "$req" | sed -n "s/.*\"$1\":\([^,}]*\).*/\1/p" | tr -d '"'; }
  printf '%s %s %s %s window=%s toggle=%s tv=%s kind=%s|%s|%s\n' "$1" "$2" "$3" "$4 $5 $6" "$(field window)" "$(field toggle)" "$(field name)" "$(field kind)" "${RIMOKON_TV:-}" "${RIMOKON_SPEAKER:-}" > "$HOME/choices"
  printf '{"id":"%s","result":"raised","tv":"%s"}\n' "$(field id)" "$(field name)"
  exit 0
fi
printf '%s|%s|%s\n' "$*" "${RIMOKON_TV:-}" "${RIMOKON_SPEAKER:-}" > "$HOME/choices"
exit 0`)
	return h
}

func wantChoices(t *testing.T, h *contract.Home, args []string, want string) {
	t.Helper()
	wantChoicesSaid(t, h, args, want, "")
}

func wantChoicesSaid(t *testing.T, h *contract.Home, args []string, want, said string) {
	t.Helper()
	if runtime.GOOS == "darwin" {
		h.Rimokon(args...).Want(1, "", macMessage)
		if _, err := os.Stat(h.Path("choices")); !os.IsNotExist(err) {
			t.Errorf("Quickshell was asked on a Mac: %v", err)
		}
		return
	}
	h.Rimokon(args...).Want(0, said, "")
	got, err := os.ReadFile(h.Path("choices"))
	if err != nil || strings.ReplaceAll(string(got), h.Path("install/app"), "APP") != want {
		t.Errorf("rimokon %q: qs got %q, want %q (%v)", args, got, want, err)
	}
}

func TestWindowDispatch(t *testing.T) {
	h := choicesHome(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"remote", "--window"}, "-p APP ipc call rimokon open remote||\n"},
		{[]string{"cast", "--window", "--toggle"}, "-p APP ipc call rimokon toggle cast||\n"},
		{[]string{"gui"}, "-p APP ipc call rimokon open cast||\n"},
		{[]string{"-s", "den speaker", "remote", "--window"}, "-p APP ipc call rimokon open remote||den speaker\n"},
	} {
		wantChoices(t, h, tc.args, tc.want)
	}
}

func TestWindowAfterTVPick(t *testing.T) {
	h := choicesHome(t)
	h.ConfigTOML("default = 'den'\n[tv.den]\nkind = 'lg'\nhost = '127.250.250.250'\n[tv.bedroom]\nkind = 'lg'\nhost = '127.250.250.250'\n")
	// A TV named goes to a running app as a typed reference it must acknowledge; a new
	// app starts with it. With none named, a running app is only asked to open the window,
	// and a new one starts on the default.
	for _, tc := range []struct {
		args       []string
		want, said string
	}{
		{[]string{"-t", "den", "remote", "--window"}, "-p APP ipc call rimokon request window=remote toggle=false tv=den kind=lg|den|\n", "the remote is controlling den\n"},
		{[]string{"--tv=bedroom", "cast", "--window", "--toggle"}, "-p APP ipc call rimokon request window=cast toggle=true tv=bedroom kind=lg|bedroom|\n", "the caster is controlling bedroom\n"},
		{[]string{"bed", "remote", "--window"}, "-p APP ipc call rimokon request window=remote toggle=false tv=bedroom kind=lg|bedroom|\n", "the remote is controlling bedroom\n"},
		{[]string{"-t", "bed", "remote", "--window"}, "-p APP ipc call rimokon request window=remote toggle=false tv=bedroom kind=lg|bedroom|\n", "the remote is controlling bedroom\n"},
		{[]string{"-t", "den", "gui"}, "-p APP ipc call rimokon request window=cast toggle=false tv=den kind=lg|den|\n", "the caster is controlling den\n"},
		{[]string{"remote", "--window"}, "-p APP ipc call rimokon open remote|den|\n", ""},
	} {
		wantChoicesSaid(t, h, tc.args, tc.want, tc.said)
	}
	_ = os.Remove(h.Path("choices"))
	h.Rimokon("attic", "remote", "--window").Want(1, "", "rimokon: no TV named attic (rimokon tvs lists them)\n")
	h.Rimokon("-t", "attic", "remote", "--window").Want(2, "", "rimokon: no TV called 'attic' (known: den, bedroom)\n")
	if _, err := os.Stat(h.Path("choices")); !os.IsNotExist(err) {
		t.Errorf("unknown TV reached the app: %v", err)
	}
}

// Opening a window is a command that uses settings. It must refuse malformed
// settings before any IPC action, while the capability probe still works.
func TestWindowRejectsInvalidSettingsBeforeDispatch(t *testing.T) {
	h := choicesHome(t)
	h.ConfigTOML("[cast\n")
	want := "rimokon: " + h.Path("config/rimokon/config.toml") + ":1: invalid TOML settings\n"
	for _, args := range [][]string{{"gui"}, {"remote", "--window"}, {"cast", "--window", "--toggle"}} {
		h.Rimokon(args...).Want(2, "", want)
	}
	if _, err := os.Stat(h.Path("choices")); !os.IsNotExist(err) {
		t.Errorf("invalid settings reached the app: %v", err)
	}
	if runtime.GOOS == "darwin" {
		h.Rimokon("remote", "--window", "--check").Want(1, "", macMessage)
	} else {
		h.Rimokon("remote", "--window", "--check").Want(0, "the remote window opens with "+h.Path("bin/qs")+"\n", "")
	}
	if _, err := os.Stat(h.Path("choices")); !os.IsNotExist(err) {
		t.Errorf("capability check reached the app: %v", err)
	}
}

func TestWindowUsage(t *testing.T) {
	h := choicesHome(t)
	h.Rimokon("remote", "--window", "--big").Want(2, "", "rimokon: usage: rimokon remote --window [--toggle | --check]\n")
	h.Rimokon("cast", "--window", "--toggle", "--check").Want(2, "", "rimokon: usage: rimokon cast --window [--toggle | --check]\n")
	h.Rimokon("gui", "ignored", "extra argument").Want(2, "", "rimokon: usage: rimokon gui   (the caster window, as rimokon cast --window)\n")
	if _, err := os.Stat(h.Path("choices")); !os.IsNotExist(err) {
		t.Errorf("bad options reached the app: %v", err)
	}
}

func TestWindowHelp(t *testing.T) {
	h := contract.New(t)
	res := h.Rimokon("help", "all")
	if res.Code != 0 || !strings.Contains(res.Out, "--window --check") {
		t.Fatalf("window capability missing from help: exit %d", res.Code)
	}
}

func TestWindowFindsPackagedApp(t *testing.T) {
	linuxOnly(t)
	for _, tc := range []struct{ name, bin, app string }{
		{"AUR and Nix", "lib/rimokon/bin", "share/rimokon/apps/linux"},
		{"Homebrew, .deb and .rpm (#773)", "bin", "share/rimokon/apps/linux"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := choicesHome(t).Without("RIMOKON_APP_DIR")
			prefix := h.Path("install/usr")
			bin, app := filepath.Join(prefix, tc.bin), filepath.Join(prefix, tc.app)
			for _, dir := range []string{bin, app} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Link(h.Path("install/bin/rimokon"), filepath.Join(bin, "rimokon")); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(app, "shell.qml"), []byte("// stand-in\n"), 0644); err != nil {
				t.Fatal(err)
			}
			h.Run("../install/usr/"+tc.bin+"/rimokon", "remote", "--window").Want(0, "", "")
			got, err := os.ReadFile(h.Path("choices"))
			if err != nil || string(got) != "-p "+app+" ipc call rimokon open remote||\n" {
				t.Errorf("packaged app: %q (%v)", got, err)
			}
		})
	}
}

func TestWindowFindsCheckoutApp(t *testing.T) {
	linuxOnly(t)
	h := choicesHome(t).Without("RIMOKON_APP_DIR")
	app := h.Path("apps/linux") // relative to the scratch executable in install/bin
	if err := os.MkdirAll(app, 0700); err != nil {
		t.Fatal(err)
	}
	h.File("apps/linux/shell.qml", "// stand-in\n", 0644)
	h.Rimokon("remote", "--window").Want(0, "", "")
	got, err := os.ReadFile(h.Path("choices"))
	if err != nil || string(got) != "-p "+app+" ipc call rimokon open remote||\n" {
		t.Errorf("checkout app: %q (%v)", got, err)
	}
}

func TestWindowMissingApp(t *testing.T) {
	h := contract.New(t)
	for _, args := range [][]string{{"remote", "--window"}, {"remote", "--window", "--check"}} {
		if runtime.GOOS == "darwin" {
			h.Rimokon(args...).Want(1, "", macMessage)
		} else {
			h.Rimokon(args...).Want(5, "", "rimokon: the remote app isn't installed; update or reinstall Rimokon\n")
		}
	}
}

func TestReviewWindowAvailabilityDoesNotDependOnTVSelection(t *testing.T) {
	h := choicesHome(t)
	// The capability probe must remain available for a first-run setup screen,
	// even if a previously selected TV has been forgotten.
	if runtime.GOOS == "darwin" {
		h.Rimokon("-t", "attic", "remote", "--window", "--check").Want(1, "", macMessage)
	} else {
		h.Rimokon("-t", "attic", "remote", "--window", "--check").Want(0, "the remote window opens with "+h.Path("bin/qs")+"\n", "")
	}
	if _, err := os.Stat(h.Path("choices")); !os.IsNotExist(err) {
		t.Errorf("capability check reached the app: %v", err)
	}
}

// What rimokon says for each answer a running app gives a request for a TV. It never says a
// TV is controlled unless the app says that very TV, for that very request.
func TestWindowRequestAnswers(t *testing.T) {
	linuxOnly(t)
	h := choicesHome(t)
	h.ConfigTOML("default = 'den'\n[tv.den]\nkind = 'lg'\nhost = '127.250.250.250'\n[tv.bedroom]\nkind = 'lg'\nhost = '127.250.250.251'\n")
	h.Stub("qs", `[ "$6" = request ] || exit 0
id=$(printf '%s' "$7" | sed -n 's/.*"id":"\([0-9a-f]*\)".*/\1/p')
case $(cat "$HOME/answer") in
  prompt) printf '{"id":"%s","result":"prompt","tv":"bedroom","from":"den"}\n' "$id" ;;
  closed) printf '{"id":"%s","result":"closed","tv":"den"}\n' "$id" ;;
  elsewhere) printf '{"id":"%s","result":"raised","tv":"den"}\n' "$id" ;;
  stale) printf '{"id":"0000","result":"raised","tv":"bedroom"}\n' ;;
  old) echo "Function not found." ;;
  hung) exit 3 ;;
esac`)
	const old = "rimokon: the Rimokon app that's running is older than this rimokon and can't be told which TV to use; close its windows, then run this again\n"
	for _, tc := range []struct {
		answer, window string
		code           int
		stdout, stderr string
	}{
		{"prompt", "remote", 0, "the remote asks whether to switch from den to bedroom; it stays on den until you accept\n", ""},
		{"prompt", "cast", 0, "the caster asks whether to switch from den to bedroom; it stays on den until you accept\n", ""},
		{"closed", "remote", 0, "", ""},
		{"elsewhere", "remote", 1, "", "rimokon: the remote didn't switch to bedroom (the app answered \"raised\" for \"den\")\n"},
		{"stale", "remote", 1, "", old},
		{"old", "remote", 1, "", old},
		{"hung", "remote", 1, "", "rimokon: the remote app is running but not answering; see: qs log -p " + h.Path("install/app") + "\n"},
	} {
		t.Run(tc.answer+"/"+tc.window, func(t *testing.T) {
			h.File("answer", tc.answer, 0600)
			h.Rimokon("-t", "bedroom", tc.window, "--window").Want(tc.code, tc.stdout, tc.stderr)
		})
	}
}

// An app that stayed open through an update can have another name for what it's asked: Quickshell says so,
// and that the call went well.
func TestAnAppFromBeforeAnUpdate(t *testing.T) {
	linuxOnly(t)
	h := choicesHome(t)
	h.ConfigTOML("default = 'den'\n[tv.den]\nkind = 'lg'\nhost = '127.250.250.250'\n")
	h.Stub("qs", `echo "Target not found."`)
	const older, closeIt = "rimokon: the Rimokon app that's running is older than this rimokon", "; close its windows, then run this again\n"
	h.Rimokon("remote", "--window").Want(1, "", older+closeIt)
	h.Rimokon("cast", "--window", "--toggle").Want(1, "", older+closeIt)
	h.Rimokon("-t", "den", "remote", "--window").Want(1, "", older+" and can't be told which TV to use"+closeIt)
}

// The windows open on the TV and the speaker that the variables name.
func TestAWindowGoesByTheVariables(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("the windows are the Mac app's there")
	}
	h := choicesHome(t)
	h.ConfigTOML("default = 'den'\n[tv.den]\nkind = 'lg'\nhost = '127.250.250.250'\n[tv.bedroom]\nkind = 'lg'\nhost = '127.250.250.250'\n")
	h = h.With("RIMOKON_TV=bedroom", "RIMOKON_SPEAKER=arc")
	for window, said := range map[string]string{"remote": "the remote", "cast": "the caster"} {
		h.Run("rimokon", window, "--window").Want(0, said+" is controlling bedroom\n", "")
		want := "-p APP ipc call rimokon request window=" + window + " toggle=false tv=bedroom kind=lg|bedroom|arc\n"
		got, err := os.ReadFile(h.Path("choices"))
		if err != nil || strings.ReplaceAll(string(got), h.Path("install/app"), "APP") != want {
			t.Errorf("%s: qs got %q, want %q (%v)", window, got, want, err)
		}
	}
}
