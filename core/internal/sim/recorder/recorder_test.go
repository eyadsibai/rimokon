package recorder

import (
	"os"
	"path/filepath"
	"testing"
)

// A test reads the log while a recorder writes it: what isn't whole yet isn't in it.
func TestReadLogWhileItsWritten(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	const first = `{"name":"pw-record","argv":["-"],"pid":7,"at":"2027-01-02T13:00:00Z"}`
	for _, c := range []struct {
		written string
		entries int
	}{
		{"", 0},
		{first[:30], 0},
		{first, 0},
		{first + "\n", 1},
		{first + "\n" + first[:30], 1},
		{first + "\n" + first + "\n", 2},
	} {
		if err := os.WriteFile(log, []byte(c.written), 0o600); err != nil {
			t.Fatal(err)
		}
		if entries, err := ReadLog(log); err != nil || len(entries) != c.entries {
			t.Errorf("after %q: %v, %v; want %d", c.written, entries, err, c.entries)
		}
	}
	if entries, err := ReadLog(log + "-none"); err != nil || entries != nil {
		t.Errorf("without one: %v, %v", entries, err)
	}
}
