//go:build linux || darwin

package contract

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"
)

// InactiveScreenJSON is the screen part of rimokon status --json in a fresh
// packaged test home: Linux has no running wireless screen; macOS can't have one.
func InactiveScreenJSON() json.RawMessage {
	if runtime.GOOS != "linux" {
		return json.RawMessage(`{}`)
	}
	return json.RawMessage(`{
    "active": false,
    "mode": "",
    "layout": "",
    "output": "",
    "sunshine": false,
    "streaming": false,
    "audio": "tv"
  }`)
}

// StatusGolden reads an exact status JSON fixture with the empty screen
// placeholder filled in for the platform. Tests that have a screen keep
// their own expectations of it.
func StatusGolden(t testing.TB, name string) string {
	t.Helper()
	s := Golden(t, name)
	const empty = `"screen": {}`
	if strings.Count(s, empty) != 1 {
		t.Fatalf("fixture %s must have one empty screen placeholder", name)
	}
	return strings.Replace(s, empty, `"screen": `+string(InactiveScreenJSON()), 1)
}
