package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
	simlg "github.com/eyadsibai/rimokon/core/internal/sim/lg"
	simsamsung "github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

// A paired TV gives its key again each time Rimokon connects: with nothing new to save, that doesn't
// lock the settings, which another program may be changing.
func TestAKnownKeyDoesntLockTheSettings(t *testing.T) {
	lg, err := simlg.Start(simlg.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer lg.Close()
	samsung, err := simsamsung.Start(simsamsung.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer samsung.Close()
	sandbox(t, fmt.Sprintf("[tv.living]\nkind = 'lg'\nhost = '%s'\n[tv.bed]\nkind = 'samsung'\nhost = '%s'\n", lg.Host(), samsung.Host()))
	for _, tv := range []string{"living", "bed"} {
		for _, args := range [][]string{{"tv", "pair"}, {"key", "UP"}} { // (the first ones may learn its address)
			if code, _, errs, _ := runRimokon(t, append([]string{"-t", tv}, args...)...); code != 0 {
				t.Fatalf("%s, %v: %s", tv, args, errs)
			}
		}
		lock := filepath.Join(config.StateDir(), "settings.lock")
		if err := os.Remove(lock); err != nil {
			t.Fatalf("%s: pairing didn't lock the settings: %v", tv, err)
		}
		if tv == "bed" { // (this one gives its token again only when it has forgotten who has it)
			token, ok := pair.Load(pair.Path("samsung", tv, "token"))
			if !ok {
				t.Fatal("no token was saved")
			}
			if err := samsung.Set(map[string]any{"forget": true, "next_token": token}); err != nil {
				t.Fatal(err)
			}
		}
		if code, _, errs, _ := runRimokon(t, "-t", tv, "key", "DOWN"); code != 0 {
			t.Fatalf("%s: %s", tv, errs)
		}
		if _, err := os.Stat(lock); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: a key press locked the settings (%v)", tv, err)
		}
	}
}
