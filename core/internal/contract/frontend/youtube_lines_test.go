//go:build linux || darwin

package frontend

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The Mac app goes by the program's own lines while a video or a search starts on the TV: each phrase that
// it looks for is in the one line that it's for. (The Linux windows and the phone page run with them.)
func TestTheMacKnowsTheProgramsLines(t *testing.T) {
	lines, known := map[string]string{}, map[string][]string{}
	decode(t, []byte(read(t, "tests", "youtube_lines.json")), &lines)
	for _, file := range []string{"RemoteSession.swift", "Caster.swift"} {
		for _, m := range regexp.MustCompile(`\b(?:said|line)\.contains\("([^"]+)"\)`).FindAllStringSubmatch(read(t, "macos", "Sources", "Rimokon", file), -1) {
			known[m[1]] = nil
			for name, line := range lines {
				if strings.Contains(line, m[1]) {
					known[m[1]] = append(known[m[1]], name)
				}
			}
		}
	}
	want := map[string][]string{
		"turning it on": {"waking"}, "wasn't sent again": {"left"}, "didn't say what's on screen": {"unsure"},
		"who's watching": nil, // which the LG driver's own test has
	}
	if !maps.EqualFunc(known, want, slices.Equal) {
		t.Errorf("the Mac looks for %q in the program's lines, want %q", known, want)
	}
}
