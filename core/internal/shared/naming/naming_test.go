package naming

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestSettle(t *testing.T) {
	for k, v := range map[string]string{"BEAM_TV_only_old": "old", "RIMOKON_T_ONLY_NEW": "new",
		"BEAM_TV_both": "old", "RIMOKON_TV_both": "new", "BEAM_TV_emptied": "old", "RIMOKON_TV_emptied": "",
		"BEAM_TV_empty": "", "BEAM_RUNNER": "another program's", "RIMOKON_": "not one",
		"LGTV_HOST": "old", "ROKUTV_HOST": "old", "RIMOKON_ROKU_HOST": "new", "RIMOKON_CAST_HOST": "new"} {
		t.Setenv(k, v)
	}
	old := settle()
	for k, want := range map[string]string{"BEAM_TV_only_old": "old", "BEAM_T_ONLY_NEW": "new", "BEAM_TV_both": "new",
		"BEAM_TV_emptied": "", "BEAM_TV_empty": "", "BEAM_RUNNER": "another program's", "RIMOKON_": "not one",
		"LGTV_HOST": "old", "ROKUTV_HOST": "new", "CAST_HOST": "new"} {
		if got, set := os.LookupEnv(k); !set || got != want {
			t.Errorf("%s is %q (set: %t), want %q", k, got, set, want)
		}
	}
	for _, k := range []string{"RIMOKON_T_ONLY_NEW", "RIMOKON_TV_both", "RIMOKON_TV_emptied", "RIMOKON_ROKU_HOST", "RIMOKON_CAST_HOST", "BEAM_T_UNSET"} {
		if got, set := os.LookupEnv(k); set {
			t.Errorf("%s is still set, to %q", k, got)
		}
	}
	os.Unsetenv("BEAM_T_ONLY_NEW") // (t.Setenv knows nothing of these)
	os.Unsetenv("CAST_HOST")
	for k, want := range map[string]bool{"BEAM_TV_only_old": true, "BEAM_TV_empty": true, "LGTV_HOST": true, "BEAM_TV_both": false, "BEAM_T_ONLY_NEW": false,
		"BEAM_TV_emptied": false, "BEAM_RUNNER": false, "ROKUTV_HOST": false, "CAST_HOST": false} {
		if slices.Contains(old, k) != want {
			t.Errorf("%s is among the old names: %t, want %t", k, !want, want)
		}
	}
}

// Each name that a variable had has one of now, and back.
func TestNamesOfVariables(t *testing.T) {
	for _, old := range []string{"BEAM_TV", "BEAM_TV_living", "BEAM_SONOS_arc", "BEAM_LIBRARY_home", "BEAM_NO_DISCOVERY", "BEAM_TEST_X", "LGTV_HOST",
		"TV_SCREEN_MODE", "DLNA_PORT", "CAST_HWENC", "CECTV_ADAPTER"} {
		now := NewVariable(old)
		if !strings.HasPrefix(now, "RIMOKON_") || Variable(now) != old || !IsOld(old) || IsOld(now) || NewVariable(now) != "" {
			t.Errorf("%s is %q now, which is read as %s", old, now, Variable(now))
		}
	}
	for now, old := range brands {
		if got := NewVariable(old); got != "RIMOKON_"+now {
			t.Errorf("%s is %q now, want RIMOKON_%s", old, got, now)
		}
	}
	for _, old := range []string{"BEAM_SONOS", "RIMOKON_SONOS"} {
		if now := NewVariable(old); now != "RIMOKON_SPEAKER" || !IsOld(old) {
			t.Errorf("%s is %q now (old: %t)", old, now, IsOld(old))
		}
		t.Setenv(old, "arc")
		if got := settle(); !slices.Contains(got, old) {
			t.Errorf("%s alone isn't among the old names: %q", old, got)
		}
		os.Unsetenv("BEAM_SONOS")
		t.Setenv(old, "arc")
		t.Setenv("RIMOKON_SPEAKER", "den")
		if got := settle(); slices.Contains(got, old) || os.Getenv("BEAM_SPEAKER") != "den" {
			t.Errorf("with both, the new one counts, and nothing is said of %s: %q, %q", old, got, os.Getenv("BEAM_SPEAKER"))
		}
		os.Unsetenv("BEAM_SONOS")
		os.Unsetenv("BEAM_SPEAKER")
	}
	for _, name := range []string{"TV", "HOME", "HTTP_PROXY", "BEAM", "BEAM_", "BEAM_TV_", "BEAM_TVS", "BEAM_RUNNER", "CAST_DIR", "LGTV_X", "FIRETV_HOST", "RIMOKON_TV"} {
		if IsOld(name) {
			t.Errorf("%s is no old name of ours", name)
		}
	}
}
