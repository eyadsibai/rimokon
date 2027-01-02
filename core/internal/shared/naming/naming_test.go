package naming

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPath(t *testing.T) {
	for _, c := range []struct {
		name string
		make func(now, before string) error
		old  bool
	}{
		{"neither", func(string, string) error { return nil }, false},
		{"the old one", func(_, before string) error { return os.Mkdir(before, 0o700) }, true},
		{"the new one", func(now, _ string) error { return os.Mkdir(now, 0o700) }, false},
		{"both", func(now, before string) error {
			return cmpErr(os.MkdirAll(now+"/keys", 0o700), os.Mkdir(before, 0o700))
		}, false},
		{"both, the new one empty", func(now, before string) error { return cmpErr(os.Mkdir(now, 0o700), os.Mkdir(before, 0o700)) }, true},
		{"the new one empty, the old name a link to it", func(now, before string) error {
			return cmpErr(os.Mkdir(now, 0o700), os.Symlink("rimokon", before))
		}, false},
		{"the new one a link to an empty folder", func(now, before string) error {
			return cmpErr(os.Symlink(filepath.Dir(before)+"/empty", now), cmpErr(os.Mkdir(filepath.Dir(before)+"/empty", 0o700), os.Mkdir(before, 0o700)))
		}, false},
		{"the new one a file", func(now, before string) error { return cmpErr(os.WriteFile(now, nil, 0o600), os.Mkdir(before, 0o700)) }, false},
		{"the new one, a link to itself", func(now, before string) error {
			return cmpErr(os.Symlink("rimokon", now), os.Mkdir(before, 0o700))
		}, true},
		{"the old one, a link to nothing", func(_, before string) error { return os.Symlink("gone", before) }, true},
		{"the new one, a link to nothing", func(now, before string) error {
			return cmpErr(os.Symlink("gone", now), os.Mkdir(before, 0o700))
		}, false},
	} {
		base := t.TempDir()
		now, before := filepath.Join(base, "rimokon"), filepath.Join(base, "beam")
		if err := c.make(now, before); err != nil {
			t.Fatal(err)
		}
		want := now
		if c.old {
			want = before
		}
		if got := Path(base); got != want {
			t.Errorf("%s: %s, want %s", c.name, got, want)
		}
	}
}

func cmpErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// A process that has run since before the move finds the folder where it is now.
func TestPathIsNotRemembered(t *testing.T) {
	base := t.TempDir()
	if err := os.Mkdir(filepath.Join(base, "beam"), 0o700); err != nil {
		t.Fatal(err)
	}
	before := Path(base)
	if err := os.Rename(before, filepath.Join(base, "rimokon")); err != nil {
		t.Fatal(err)
	}
	if got := Path(base); got != filepath.Join(base, "rimokon") {
		t.Errorf("after the move: %s", got)
	}
}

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
	for _, old := range []string{"BEAM_TV", "BEAM_TV_living", "BEAM_SONOS", "BEAM_LIBRARY_home", "BEAM_NO_DISCOVERY", "BEAM_TEST_X", "LGTV_HOST",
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
	for _, name := range []string{"TV", "HOME", "HTTP_PROXY", "BEAM", "BEAM_", "BEAM_TV_", "BEAM_TVS", "BEAM_RUNNER", "CAST_DIR", "LGTV_X", "RIMOKON_TV"} {
		if IsOld(name) {
			t.Errorf("%s is no old name of ours", name)
		}
	}
}
