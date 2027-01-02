//go:build linux || darwin

package samsung

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// sdb that never answers, as when its TV has gone, is ended, and the TV's own list is asked (#270).
func TestSDBThatHangs(t *testing.T) {
	fresh(t, living)
	tv := newFakeTV(t)
	d := tv.driver()
	d.sdb = true
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "sdb"), []byte("#!/bin/sh\nwhile :; do :; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	old := sdbWait
	t.Cleanup(func() { sdbWait = old })
	sdbWait = 50 * time.Millisecond
	began := time.Now()
	a, err := connect(t, d).Resolve(context.Background(), []string{"tizen.br"})
	if err != nil || a.ID != "org.tizen.browser" || a.Name != "Internet" {
		t.Errorf("resolved %v, %v", a, err)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("it took %v", took)
	}
}
