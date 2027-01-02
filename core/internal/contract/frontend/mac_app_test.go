//go:build linux || darwin

package frontend

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
)

// macFake is the rimokon that the Mac app's tests run (macos/Tests/AppTests): it writes down each
// command, and answers with what the files in its home say. An answer that's held waits, as it was
// when it was asked for, until the test lets it go.
func macFake(t *testing.T) *contract.Home {
	t.Helper()
	h := contract.New(t)
	h.Stub("rimokon", `printf '%s\n' "$*" >> "$HOME/calls"
[ -z "$RIMOKON_PRESS" ] || printf '%s %s\n' "$RIMOKON_PRESS" "$*" >> "$HOME/presses"
late() { # the TV doesn't take a press in time
  [ -n "$RIMOKON_PRESS" ] && [ -e "$HOME/late" ] || return 0
  echo 'rimokon: not sent, the TV is taking too long' >&2
  exit 1
}
held() {
  [ -e "$HOME/hold-$1" ] || return 0
  : > "$HOME/held-$1"
  while [ -e "$HOME/hold-$1" ]; do sleep 0.05; done
}
case "$*" in
  *'status --json --target'*)
    code=$(cat "$HOME/status-code")
    answer=$(cat "$HOME/status.json")
    held status
    [ "$code" != 0 ] || printf '%s\n' "$answer"
    exit "$code"
    ;;
  *'tv input --json')
    answer=$(cat "$HOME/inputs.json")
    held inputs
    printf '%s\n' "$answer"
    ;;
  *'speaker group --json')
    answer=$(cat "$HOME/group.json")
    held group
    printf '%s\n' "$answer"
    ;;
  *'speaker join ='*|*'speaker leave')
    held change
    if [ -s "$HOME/change-says" ]; then cat "$HOME/change-says" >&2; exit 1; fi
    ;;
  *'tv app '*) held app ;;
  *'show '*) held show ;;
  *'tv youtube --stdin') held youtube ;;
  'speakers --json') cat "$HOME/speakers.json" ;;
  'tvs --json') cat "$HOME/tvs.json" ;;
  *' move ='*) cat "$HOME/move-says"; exit "$(cat "$HOME/move-code")" ;;
  *'apps --json') held apps
                   if [ -e "$HOME/apps.json" ]; then cat "$HOME/apps.json"; exit 0; fi
                   echo '{"checked": true, "apps": []}' ;;
  *' mute') held mute; late ;;
  *' unmute') late ;;
  *'tv rew'|*'tv ff') held key; late ;;
  *' vol '*) held vol; late ;;
  *'tv pipe'*)
    trap '' TERM # it takes what it was sent last, and ends with its stdin
    printf '%s\n' "${RIMOKON_NO_PAIRING:-0}" >> "$HOME/pipes-not-pairing"
    if [ -s "$HOME/pipe-fails" ]; then cat "$HOME/pipe-fails" >&2; exit 1; fi
    if [ -e "$HOME/pipe-names" ]; then cat "$HOME/pipe-names"; else echo '{"target": {"id": "living", "endpoint": "receiver-a:3001"}}'; fi
    held pipe
    echo '{"ready": true}'
    if [ -e "$HOME/pipe-says" ]; then cat "$HOME/pipe-says"; else echo '{"volume": 32, "muted": true}'; fi
    if [ -s "$HOME/pipe-drops" ]; then cat "$HOME/pipe-drops" >&2; fi
    echo $$ > "$HOME/pipe.pid"
    exec cat >> "$HOME/pipe-got"
    ;;
esac`)
	h.Stub("cast", `case "$1" in
  watch) while cat "$HOME/cast.json" 2>/dev/null; do sleep 0.1; done ;;
  *) printf 'cast %s\n' "$*" >> "$HOME/calls" ;;
esac`)
	return h
}

// The stand-in's own test, as the Mac app's run on a Mac only.
func TestMacFake(t *testing.T) {
	h := macFake(t)
	h.File("status-code", "0", 0o600)
	h.File("status.json", `{"tv": {}}`, 0o600)
	h.Run("rimokon", "-s", "=kitchen", "status", "--json", "--target").Want(0, `{"tv": {}}`+"\n", "")
	h.File("status-code", "2", 0o600)
	h.Run("rimokon", "status", "--json", "--target", "--remote-controls").Want(2, "", "")
	h.Run("rimokon", "-t", "=living", "mute").Want(0, "", "")
	h.File("late", "", 0o600)
	h.Run("rimokon", "-t", "=living", "vol", "30").Want(0, "", "")
	h.With("RIMOKON_PRESS=5x1").Run("rimokon", "-t", "=living", "vol", "up").Want(1, "", "rimokon: not sent, the TV is taking too long\n")
	if got := written(t, h.Path("presses")); got != "5x1 -t =living vol up\n" {
		t.Errorf("the presses are %q", got)
	}
	h.File("move-says", "moved\n", 0o600)
	h.File("move-code", "1", 0o600)
	h.Run("rimokon", "-t", "=living", "move", "=den").Want(1, "moved\n", "")
	p := h.Run("rimokon", "-t", "=living", "tv", "pipe", "--target") // its stdin has ended
	if p.Code != 0 || strings.Count(p.Out, "\n") != 3 {
		t.Errorf("the pipe: exit %d, %q", p.Code, p.Out)
	}
	h.File("inputs.json", `[{"id": "HDMI_1"}]`, 0o600)
	h.File("hold-inputs", "", 0o600)
	inputs := h.Program("rimokon", "-t", "=living", "tv", "input", "--json")
	h.Within(5*time.Second, "the inputs to be held", func() bool {
		_, err := os.Stat(h.Path("held-inputs"))
		return err == nil
	})
	h.File("inputs.json", `[]`, 0o600)
	if err := os.Remove(h.Path("hold-inputs")); err != nil {
		t.Fatal(err)
	}
	inputs.Wait().Want(0, `[{"id": "HDMI_1"}]`+"\n", "") // as it was asked for
	const available = `{"checked":true,"apps":[],"shows":[{"name":"family_night","service":"Netflix","app_only":true}]}`
	h.File("apps.json", available, 0600)
	h.Run("rimokon", "-t", "=living", "apps", "--json").Want(0, available, "")
	h.File("hold-show", "", 0600)
	opening := h.Program("rimokon", "-t", "=living", "show", "family_night")
	h.Within(5*time.Second, "the saved title to wait", func() bool { _, err := os.Stat(h.Path("held-show")); return err == nil })
	if err := os.Remove(h.Path("hold-show")); err != nil {
		t.Fatal(err)
	}
	opening.Wait().Want(0, "", "")
	h.File("group.json", `{"speakers": []}`, 0o600)
	h.Run("rimokon", "-s", "=kitchen", "speaker", "group", "--json").Want(0, `{"speakers": []}`+"\n", "")
	h.Run("rimokon", "-s", "=den", "speaker", "join", "=kitchen").Want(0, "", "")
	h.File("change-says", "den said no\n", 0o600)
	h.Run("rimokon", "-s", "=den", "speaker", "leave").Want(1, "", "den said no\n")
	h.Run("cast", "next").Want(0, "", "")
	h.File("cast.json", "{}\n", 0o600)
	watch := h.Program("cast", "watch")
	h.Within(5*time.Second, "the cast's lines", func() bool { return strings.Count(watch.Out(), "{}\n") > 1 })
	if err := os.Remove(h.Path("cast.json")); err != nil {
		t.Fatal(err)
	}
	watch.Wait() // it ends with its home
	pid, err := os.ReadFile(h.Path("pipe.pid"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := strconv.Atoi(strings.TrimSpace(string(pid))); err != nil {
		t.Error(err)
	}
	const want = "-s =kitchen status --json --target\nstatus --json --target --remote-controls\n-t =living mute\n-t =living vol 30\n-t =living vol up\n" +
		"-t =living move =den\n-t =living tv pipe --target\n" +
		"-t =living tv input --json\n-t =living apps --json\n-t =living show family_night\n" +
		"-s =kitchen speaker group --json\n-s =den speaker join =kitchen\n-s =den speaker leave\ncast next\n"
	if got := written(t, h.Path("calls")); got != want {
		t.Errorf("it wrote down %q", got)
	}
}

func written(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// The app knows a dropped press by how the program says it.
func TestMacKnowsADroppedPress(t *testing.T) {
	source := written(t, contract.Repo("macos", "Sources", "Beam", "LineProcess.swift"))
	if want := fmt.Sprintf("let lateReason = %q\n", keypress.ErrLate); !strings.Contains(source, want) {
		t.Errorf("LineProcess.swift has no %s", want)
	}
}
