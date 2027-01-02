package naming

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestOldOnes(t *testing.T) {
	for _, kv := range os.Environ() { // (a sealed run has some)
		if name, _, _ := strings.Cut(kv, "="); IsOld(name) || strings.HasPrefix(name, "RIMOKON_") {
			t.Setenv(name, "") // puts it back at the end
			os.Unsetenv(name)
		}
	}
	for k, v := range map[string]string{"BEAM_TV_only_old": "old", "RIMOKON_TV_only_new": "new",
		"BEAM_TV_both": "old", "RIMOKON_TV_both": "new", "BEAM_TV_emptied": "old", "RIMOKON_TV_emptied": "",
		"BEAM_TV_empty": "", "BEAM_RUNNER": "another program's", "RIMOKON_": "not one",
		"LGTV_HOST": "old", "ROKUTV_HOST": "old", "RIMOKON_ROKU_HOST": "new", "RIMOKON_CAST_HOST": "new"} {
		t.Setenv(k, v)
	}
	if got, want := oldOnes(), []string{"BEAM_TV_empty", "BEAM_TV_only_old", "LGTV_HOST"}; !slices.Equal(got, want) {
		t.Errorf("the old names are %q, want %q", got, want)
	}
}

// Each name that a variable had has one of now, and back.
func TestNamesOfVariables(t *testing.T) {
	for _, old := range []string{"BEAM_TV", "BEAM_TV_living", "BEAM_SONOS_arc", "BEAM_LIBRARY_home", "BEAM_NO_DISCOVERY", "BEAM_TEST_X", "LGTV_HOST",
		"TV_SCREEN_MODE", "DLNA_PORT", "CAST_HWENC", "CECTV_ADAPTER"} {
		if now := NewVariable(old); !strings.HasPrefix(now, "RIMOKON_") || !IsOld(old) || IsOld(now) || NewVariable(now) != "" {
			t.Errorf("%s is %q now", old, now)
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
		if got := oldOnes(); !slices.Contains(got, old) {
			t.Errorf("%s alone isn't among the old names: %q", old, got)
		}
		t.Setenv("RIMOKON_SPEAKER", "den")
		if got := oldOnes(); slices.Contains(got, old) {
			t.Errorf("with both, the new one counts, and nothing is said of %s: %q", old, got)
		}
		os.Unsetenv(old)
		os.Unsetenv("RIMOKON_SPEAKER")
	}
	for _, name := range []string{"TV", "HOME", "HTTP_PROXY", "BEAM", "BEAM_", "BEAM_TV_", "BEAM_TVS", "BEAM_RUNNER", "CAST_DIR", "LGTV_X", "FIRETV_HOST", "RIMOKON_TV"} {
		if IsOld(name) {
			t.Errorf("%s is no old name of ours", name)
		}
	}
}
