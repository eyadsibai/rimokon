//go:build linux

package linuxapp

import (
	"slices"
	"strings"
	"testing"
)

const unpairedStatus = `{"tv":{"id":"living_room","backend":"lg","reachable":false,"paired":false,"reason":"not_paired","power":"","on":false},"tvs":[{"id":"living_room","kind":"lg","default":true}],"setup":{"configured":true}}`

const runPair = "Not paired: run rimokon pair"

// Opening the remote has the TV ask, as a person wants it then. The tries after that are the window's own.
func TestRemoteWindowAsksOnceAndSaysTheTVIsntPaired(t *testing.T) {
	s := newSmoke(t)
	s.withColourProbe()
	s.write("status.json", unpairedStatus, 0600)
	s.write("bin/rimokon", strings.Replace(fakeRimokon, `  "tv pipe")
`, `  "tv pipe")
    echo "asks=${RIMOKON_NO_PAIRING:-yes}" >> "$HOME/calls.log"; echo "rimokon: pairing refused: 403 User denied access" >&2; exit 1 ;;
  "tv pipe never")
`, 1), 0755)
	s.start("remote")
	requireCalls(t, s, "asks=yes", "asks=1")
	if seen := s.colours(); !slices.ContainsFunc(seen.Texts, func(x seenText) bool { return x.Text == runPair }) {
		t.Errorf("the window doesn't say it: %+v", seen.Texts)
	}
	s.quit()
	if n := strings.Count(s.calls(), "asks=yes"); n != 1 {
		t.Errorf("the window had the TV ask %d times", n)
	}
	if strings.Contains(s.calls(), "tv on") {
		t.Error("it woke a TV that's on")
	}
}
