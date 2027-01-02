//go:build linux || darwin

package latekeys

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// rimokon web runs a command for a press the pipe doesn't take, and says how long ago it was made: the
// command does nothing once it's too late, says so once, last of all, and ends then.
func TestACommandForAPressIsNeverLate(t *testing.T) {
	commands := map[string][][]string{
		"lg":        {{"tv", "key", "UP"}, {"tv", "pause"}, {"vol", "up"}, {"mute"}},
		"androidtv": {{"tv", "key", "UP"}, {"tv", "pause"}, {"vol", "up"}, {"mute"}},
		"firetv":    {{"tv", "key", "UP"}, {"tv", "pause"}, {"vol", "up"}, {"mute"}},
		"samsung":   {{"tv", "key", "UP"}, {"tv", "pause"}, {"vol", "up"}, {"mute"}},
		"cec":       {{"tv", "key", "UP"}, {"tv", "pause"}, {"vol", "up"}},
		"roku":      {{"tv", "key", "UP"}, {"tv", "pause"}, {"vol", "up"}, {"mute"}},
	}
	for kind, all := range commands {
		if !controls(kind) {
			continue
		}
		for _, args := range all {
			t.Run(kind+"/"+strings.Join(args, " "), func(t *testing.T) {
				t.Parallel()
				d := newTV(t, kind, false, false)
				if r := d.With("RIMOKON_PRESS=9000").Rimokon(args...); r.Code != 1 || !saidOnce(r.Err) {
					t.Errorf("9 s late: exit %d, %q", r.Code, r.Err)
				}
				d.hold(simkit.Both)
				p := d.With("RIMOKON_PRESS=0").Start(args...)
				p.CloseInput()
				began := time.Now()
				if r := p.Wait(); r.Code != 1 || !saidOnce(r.Err) {
					t.Errorf("a silent TV: exit %d, %q", r.Code, r.Err)
				}
				if took := time.Since(began); took > 12*time.Second { // 3 s, and a slow computer's
					t.Errorf("it took %v", took)
				}
				d.release()
				time.Sleep(2 * time.Second)
				if did := d.did(); len(did) > 0 {
					t.Errorf("the TV did %q", did)
				}
				for try := 0; ; try++ { // (a slow computer may take 3 s over one)
					r := d.With("RIMOKON_PRESS=0").Rimokon(args...)
					if r.Code == 0 {
						break
					}
					if try == 3 || !saidOnce(r.Err) {
						t.Fatalf("a TV that answers: exit %d, %q", r.Code, r.Err)
					}
				}
				d.Until("it", func() bool { return len(d.did()) > 0 })
			})
		}
	}
}

// saidOnce says whether a command said that its press was dropped, once and last.
func saidOnce(err string) bool {
	said := ": " + notSent + "\n"
	return strings.HasSuffix(err, said) && strings.Count(err, said) == 1
}

// Volume presses that waited together are one command, over one connection.
func TestOneCommandForSeveralVolumePresses(t *testing.T) {
	for _, kind := range kinds("lg", "androidtv", "firetv", "samsung", "cec", "roku") {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			d := newTV(t, kind, false, false)
			d.With("RIMOKON_PRESS=0x3", "RIMOKON_TEST_KEY_WAIT=3600").Rimokon("vol", "up")
			want := []string{"VOLUMEUP", "VOLUMEUP", "VOLUMEUP"}
			d.Until("three steps", func() bool { return len(d.got().keys) >= 3 })
			if got := d.got().keys; !slices.Equal(got, want) {
				t.Errorf("the TV got %q", got)
			}
		})
	}
}
