package web

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// What's asked inside and then by its command has one time for both: a service that hangs holds the page up
// no longer than the command alone did.
func TestLookTakesNoLongerThanItsTime(t *testing.T) {
	_, b := newFake(t)
	b.run1 = nil
	dir := t.TempDir()
	rimokon := filepath.Join(dir, "rimokon")
	b.Path = func() string { return rimokon }
	if err := os.WriteFile(rimokon, []byte("#!/bin/sh\necho ran >\"${0%/*}/ran\"\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	const limit = 2 * time.Second
	for _, c := range []struct {
		name string
		hang time.Duration // how long inside takes to say that it can't tell
		runs bool
	}{{"it hangs", time.Hour, false}, {"it can't tell after a while", limit / 2, true}} {
		os.Remove(filepath.Join(dir, "ran"))
		b.Inside = func(ctx context.Context, _ ...string) (string, bool) {
			select {
			case <-ctx.Done():
			case <-time.After(c.hang):
			}
			return "", false
		}
		began := time.Now()
		if ok, out := b.look([]string{"present", "status", "--json"}, limit); ok {
			t.Errorf("%s: it says %q", c.name, out)
		}
		if took := time.Since(began); took > limit+limit/3 {
			t.Errorf("%s: it took %v, not %v", c.name, took, limit)
		}
		if _, err := os.Stat(filepath.Join(dir, "ran")); (err == nil) != c.runs {
			t.Errorf("%s: the command ran: %t", c.name, err == nil)
		}
	}
}
