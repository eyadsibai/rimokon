//go:build linux || darwin

package caster

import (
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
	"github.com/eyadsibai/rimokon/core/internal/sim/simtest"
)

// A clip whose start hangs is given to the TV once more, and only once. Then the words say what came of Play. One
// that's somebody else's by then is left alone.
func TestAClipWhoseStartHangs(t *testing.T) {
	slow, wait := clipSlow, patternWait
	clipSlow, patternWait = 300*time.Millisecond, 2*time.Second
	t.Cleanup(func() { clipSlow, patternWait = slow, wait })
	const never = "the TV didn't start showing the screen pattern, and never answered Play"
	for _, c := range []struct {
		name   string
		hangs  int
		theirs bool
		loads  int
		err    string
	}{
		{"once", 1, false, 2, ""},
		{"each time", 9, false, 2, never},
		{"another's video by then", 1, true, 1, never},
	} {
		t.Run(c.name, func(t *testing.T) {
			simtest.Alone(t)
			tv, err := lg.Start(lg.Options{DLNA: true})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { tv.Close() })
			tv.HangStarts(c.hangs)
			r, err := checkReceiver(t.Context(), tv.Host(), false, 0, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := r.load(t.Context(), "White", "http://"+tv.Host()+":9/white.mp4"); err != nil {
				t.Fatal(err)
			}
			if c.theirs {
				tv.Names(func(string) string { return "http://192.0.2.7/somebody/elses.mp4" })
			}
			said := ""
			if err := waitPattern(t.Context(), r, true); err != nil {
				said = err.Error()
			}
			if said != c.err {
				t.Errorf("it said %q, not %q", said, c.err)
			}
			loads := 0
			for _, action := range tv.State().DLNA.Actions {
				if action == "SetAVTransportURI" {
					loads++
				}
			}
			if loads != c.loads {
				t.Errorf("%d loads, not %d", loads, c.loads)
			}
		})
	}
}
