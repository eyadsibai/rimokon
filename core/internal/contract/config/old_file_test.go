//go:build linux || darwin

package config

import (
	"os"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// The plain settings file of v0.10 and older isn't read any more (#621). With it alone there, a command
// doesn't go on as with no settings at all: it would look for a TV by itself, and could turn off another
// one than the file's. It stops, writes nothing, and says what to do. Help, the version and doctor still
// answer.
func TestAnOldSettingsFileStopsEveryCommand(t *testing.T) {
	const old, text = "config/rimokon/config", "RIMOKON_TV=desk\nRIMOKON_TV_desk='cec auto'\n"
	h := contract.New(t)
	h.File(old, text, 0o600)
	told := "rimokon: " + h.Path(old) + " is from v0.10 or older and isn't read any more; set your TVs up again: rimokon setup\n"
	for _, args := range [][]string{{"tvs"}, {"status"}, {"status", "--json"}, {"on"}, {"off"}, {"vol"}, {"vol", "5"}, {"desk", "off"}, {"-t", "desk", "off"},
		{"tv", "type", "--", "--help"}, {"cast", "status"}, {"cast", "watch"}, {"cast", "play", "a.mkv"}, {"seek", "5"}, {"explain", "on"}, {"settings"},
		{"settings", "migrate"}, {"scenes"}, {"schedule", "list"}, {"logs"}, {"web"}, {"mpris"}, {"mcp"}, {"screen", "status"}, {"remote", "--window"},
		{"--widget-status"}, {"--complete", "tvs"}, {"discover"}, {"library", "list"}, {"alert", "hi"}, {"move", "x"}, {"nosuch"}} {
		h.Rimokon(args...).Want(2, "", told)
	}
	h.With("RIMOKON_TV=desk").Rimokon("off").Want(2, "", told)
	for _, args := range [][]string{{"--help"}, {"help"}, {"help", "all"}, {"cast", "--help"}, {"tv", "--help"}, {"off", "--help"}, {"--version"}, {"version"}} {
		if r := h.Rimokon(args...); r.Code != 0 || r.Out == "" || r.Err != "" {
			t.Errorf("%v: exit %d, %q, %q", args, r.Code, r.Out, r.Err)
		}
	}
	if state, err := os.ReadDir(h.Path("state/rimokon")); err != nil || len(state) != 0 {
		t.Errorf("the state folder has %v (%v)", state, err)
	}

	said := h.Rimokon("doctor")
	if n := strings.Count(said.Out, h.Path(old)+" "); said.Code != 1 || n != 1 || !strings.Contains(said.Out, "v0.10") || !strings.Contains(said.Out, "rimokon setup") {
		t.Errorf("doctor names the old file %d times, exit %d:\n%s", n, said.Code, said.Out)
	}
	if got, err := os.ReadFile(h.Path(old)); err != nil || string(got) != text {
		t.Errorf("the old file is %q now (%v)", got, err)
	}

	// The way on, and after that the old file is no trouble
	for _, args := range [][]string{{"settings", "move"}, {"setup", "127.0.0.1"}} {
		if r := h.Rimokon(args...); strings.Contains(r.Err, "v0.10") {
			t.Errorf("%v: %+v", args, r)
		}
	}
	h.ConfigTOML("default = 'tv'\n[tv.tv]\nkind = 'cec'\nhost = 'auto'\n")
	h.Rimokon("tvs").WantMatch(0, `(?s).*tv .*`, "")
	if said := h.Rimokon("doctor").Out; strings.Contains(said, h.Path(old)+" ") {
		t.Errorf("doctor names a backup beside the settings:\n%s", said)
	}
}
