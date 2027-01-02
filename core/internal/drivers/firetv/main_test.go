package firetv

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestMain gives the tests a scratch home, and nothing of the user's: no settings, no keys and no real TV.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "rimokon-firetv-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for k, v := range map[string]string{"HOME": home, "XDG_CONFIG_HOME": filepath.Join(home, "config"),
		"XDG_STATE_HOME": filepath.Join(home, "state"), "XDG_DATA_HOME": filepath.Join(home, "share"),
		"XDG_CACHE_HOME": filepath.Join(home, "cache"), "XDG_RUNTIME_DIR": filepath.Join(home, "run"),
		"RIMOKON_TV": "", "RIMOKON_FIRETV_HOST": "", "RIMOKON_NO_DISCOVERY": "1", "RIMOKON_TEST_KEY_WAIT": "3600", "RIMOKON_TEST_NO_WOL": "1"} {
		os.Setenv(k, v)
	}
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
