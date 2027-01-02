//go:build linux || darwin

package speakers

import (
	"os"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// A mode belongs to the linked output. Stopping an activity must
// leave alone a mode somebody changed meanwhile.
func TestActivityRestoresOnlyTheModeItSet(t *testing.T) {
	for _, receiver := range []string{"study", "avr", "avr-movie"} {
		t.Run(receiver, func(t *testing.T) {
			h := newLinked(t, "study")
			var before, wanted, other string
			if receiver == "study" {
				h.programs(nil)
				before, wanted, other = "straight", "sci_fi", "munich"
			} else {
				_, _, table := newDenon(t)
				h.configured("avr", []string{table})
				h.Stub("ip", `[ "$1 $2" = "neigh show" ] || exit 1; echo "$3 dev lan0 lladdr `+lg.DefaultMAC+` REACHABLE"`)
				h.Stub("arp", "exit 1")
				before, wanted, other = "stereo", "direct", "pure_direct"
				if receiver == "avr-movie" {
					wanted = "movie"
				}
			}
			check := func(want string) {
				t.Helper()
				got := h.Rimokon("sound-mode")
				if got.Code != 0 || !strings.Contains(got.Out, "* "+want+"\n") {
					t.Fatalf("want %q, got %+v", want, got)
				}
			}
			must(t, os.MkdirAll(h.Path("config/rimokon/scenes"), 0700))
			h.File("config/rimokon/scenes/late", "sound-mode "+wanted+"\n", 0600)
			check(before)
			if r := h.Rimokon("-t", "=living", "activity", "late"); r.Code != 0 {
				t.Fatalf("start: %s", r.Err)
			}
			if receiver == "avr-movie" {
				// MS MOVIE picks a mode that depends on the source.
				check("dolby_pl2_c")
			} else {
				check(wanted)
			}
			if r := h.Rimokon("-t", "=living", "activity", "stop"); r.Code != 0 {
				t.Fatalf("stop: %s", r.Err)
			}
			check(before)

			if r := h.Rimokon("-t", "=living", "activity", "late"); r.Code != 0 {
				t.Fatalf("restart: %s", r.Err)
			}
			h.Rimokon("sound-mode", other).Want(0, "", "")
			stopped := h.Rimokon("-t", "=living", "activity", "stop")
			if stopped.Code != 0 || !strings.Contains(stopped.Out+stopped.Err, "changed by someone else") {
				t.Errorf("after someone changed the mode: %+v", stopped)
			}
			check(other)
		})
	}
}
