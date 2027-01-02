package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDispatchSettingsRefuseShellLibraryAddress(t *testing.T) {
	home := sandbox(t)
	t.Setenv("RIMOKON_FIXTURE_ORIGIN", "")
	marker := filepath.Join(home, "ran")
	write(t, ConfigFile(), `if true; then
RIMOKON_FIXTURE_ORIGIN=http://127.0.0.1:9
fi
RIMOKON_LIBRARY_jf="jellyfin $RIMOKON_FIXTURE_ORIGIN user=u2 server=jf-1"
touch "`+marker+`"
`)
	_, err := ReadDispatchSettings()
	var notPlain NotPlain
	if !errors.As(err, &notPlain) || notPlain.Path != ConfigFile() || notPlain.Line != 1 {
		t.Fatalf("shell settings returned %v", err)
	}
	if got := os.Getenv("RIMOKON_FIXTURE_ORIGIN"); got != "" {
		t.Errorf("shell setting leaked into environment: %q", got)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Errorf("shell ran: %v", err)
	}
}
