//go:build linux

package linuxapp

import (
	"strings"
	"testing"
)

func TestRenamedAppVolumeFallbackRequiresMissingTarget(t *testing.T) {
	for _, tc := range []struct {
		answer   string
		fallback bool
	}{{"Target not found.", true}, {"omarchy-shell is not responding", false}} {
		t.Run(tc.answer, func(t *testing.T) {
			s := newSmoke(t)
			s.withProbes()
			s.write(".local/state/omarchy/current/theme/colors.toml", "foreground = \"#c0caf5\"\nbackground = \"#1a1b26\"\n", 0600)
			s.write("volume-living_room", `{"volume":39,"muted":true}`+"\n", 0600)
			s.write("bin/omarchy-shell", `#!/bin/sh
printf '%s\n' "omarchy-shell $*" >> "$HOME/calls.log"
if [ "$1" = eyad.rimokon ]; then printf '%s\n' '`+tc.answer+`' >&2; exit 1; fi
exit 0
`, 0755)
			s.start("remote")
			s.waitFor("pipe volume", func(state appState) bool { return state.Connected && state.Volume == 39 && state.Muted })
			const primary = "omarchy-shell eyad.rimokon tvVolume living_room 39 true"
			const legacy = "omarchy-shell -q eyad.beam tvVolume living_room 39 true"
			requireCalls(t, s, primary)
			if tc.fallback {
				requireCalls(t, s, legacy)
			}
			s.quit()
			want := 0
			if tc.fallback {
				want = 1
			}
			if n := strings.Count(s.calls(), legacy); n != want || strings.Count(s.calls(), primary) != 1 {
				t.Errorf("relay calls: %s", s.calls())
			}
		})
	}
}
