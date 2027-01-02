package main

import (
	"os"
	"testing"
)

func TestDispatch(t *testing.T) {
	// nothing here reads the developer's settings or TVs: only --help and refusals run
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home+"/config")
	t.Setenv("XDG_STATE_HOME", home+"/state")
	t.Setenv("RIMOKON_TV", "")
	t.Setenv("RIMOKON_LG_HOST", "")
	t.Setenv("RIMOKON_NO_DISCOVERY", "1") // no LAN lookups, in this binary or what it runs
	t.Setenv("XDG_RUNTIME_DIR", home+"/run")
	t.Setenv("RIMOKON_SCRIPT", "")
	cases := []struct {
		argv []string
		code int
	}{
		{[]string{"/x/rimokon", "--help"}, 0},
		{[]string{"/x/rimokon", "tv", "--help"}, 0},
		// Names it had: none of them is a command
		{[]string{"/usr/bin/beam", "--help"}, 127},
		{[]string{"/usr/bin/cast", "--help"}, 127},
		{[]string{"/x/cast", "status"}, 127},
		{[]string{"/x/dlna", "--help"}, 127},
		{[]string{"/x/tv-screen", "--help"}, 127},
		{[]string{"beam-core", "rimokon", "--help"}, 127},
		{[]string{"/x/lgtv", "--help"}, 127},
		{[]string{"/x/androidtv", "on"}, 127},
		// Nor what this program is run as by itself, for the Linux windows without Quickshell
		{[]string{"/x/rimokon-window", "-p", "."}, 127},
	}
	for _, c := range cases {
		if got := run(c.argv); got != c.code {
			t.Errorf("run(%q) = %d, want %d", c.argv, got, c.code)
		}
	}
}

// A checkout has no links to the program by another name.
func TestACheckoutHasOneCommand(t *testing.T) {
	for _, name := range []string{"beam-core", "cast", "dlna", "tv-screen"} {
		if _, err := os.Lstat("../../../.local/bin/" + name); !os.IsNotExist(err) {
			t.Errorf(".local/bin/%s is there: %v", name, err)
		}
	}
}
