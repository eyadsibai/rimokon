package dlnatv

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// A guest's TV is only ever used at its address (device.Config.Pinned), and so is one that RIMOKON_CAST_HOST gives:
// nothing is searched for. Another address in RIMOKON_CAST_HOST isn't the saved TV's, so nobody is asked who is there.
func TestAPinnedTVIsntLookedFor(t *testing.T) {
	t.Setenv("RIMOKON_NO_DISCOVERY", "0")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := config.WritePrivate(filepath.Join(config.StateDir(), "known", "dlna.den.json"),
		[]byte(`{"host":"192.0.2.1","mac":"02:00:00:00:00:51","id":"uuid:its-id"}`)); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		pinned bool
		other  string
		host   string
		looks  bool
	}{
		"the saved one":               {host: "192.0.2.1", looks: true},
		"pinned":                      {pinned: true, host: "192.0.2.1"},
		"the saved address, given":    {other: "192.0.2.1", host: "192.0.2.1"},
		"another address, given":      {other: "192.0.2.2", host: "192.0.2.2"},
		"another given, while pinned": {pinned: true, other: "192.0.2.2", host: "192.0.2.2"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("RIMOKON_CAST_HOST", tc.other)
			d := New(device.Config{Kind: "dlna", Name: "den", Host: "192.0.2.1", Pinned: tc.pinned}).(*Driver)
			searches := 0
			if d.known != nil {
				d.known.ID = func(context.Context, string) (string, bool) { return "", false }
				d.known.Again = func(context.Context, func(context.Context, string) bool) string { searches++; return "" }
			} else if tc.host == "192.0.2.1" {
				t.Fatal("the saved TV can't be told from another")
			}
			if h, err := d.Host(t.Context()); h != tc.host || err != nil || (searches == 1) != tc.looks {
				t.Errorf("%q, %v, %d searches", h, err, searches)
			}
		})
	}
}
