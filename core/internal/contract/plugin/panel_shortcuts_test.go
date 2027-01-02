//go:build linux || darwin

package plugin

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// Every command in the guide's table of them, for `omarchy-shell eyad.rimokon <command>`, is there and does what the
// table says. They're all asked for in one home, where the TV is on and a cast is paused on the second of its videos.
func TestTheWidgetsShortcutsDoWhatTheGuideSays(t *testing.T) {
	install := installCommand(t)
	type shortcut struct {
		call, asks string
		then       []string // what to wait for, if not for the program's end
	}
	shortcuts := []shortcut{
		{"remote", "-t =den remote --window --toggle", nil},
		{"caster", "-t =den cast --window", nil},
		{"previous", "cast prev", nil},
		{"next", "cast next", nil},
		{"playPause", "cast resume", nil},
		{"toggleMute", "-t =den mute", nil},
		{"scene movie", "-t =den movie", nil},
		{"extendScreen", "-t =den screen extend", nil},
		{"mirrorScreen", "-t =den screen mirror", nil},
		{"toggleScreen", "-t =den screen off", nil}, // as it's on by now
		{"toggleHeadless", "-t =den headless on", nil},
		{"volumeUp", "-t =den vol 82", nil}, // the status after the mute says 77
		{"volumeDown", "-t =den vol 72", nil},
		{"togglePower", "-t =den tv off", nil},
		{"setup", "terminal: rimokon setup", []string{"asked rimokon setup"}},
		{"install", "terminal: " + install, []string{"asked " + install}},
	}
	table := section(t, read(t, contract.Repo("docs", "omarchy-and-mac.md")), "`omarchy-shell eyad.rimokon <command>`:\n", "\n\nThe ")
	var named, want []string
	tried := []string{"toggle", "open", "close", "status", "refresh"} // below
	for _, row := range strings.Split(table, "\n") {
		cell, _, _ := strings.Cut(strings.TrimPrefix(row, "| "), " | ")
		for _, m := range regexp.MustCompile("`([a-zA-Z]+)").FindAllStringSubmatch(cell, -1) {
			named = append(named, m[1])
		}
	}
	steps := []string{"rest"}
	for _, c := range shortcuts {
		name, _, _ := strings.Cut(c.call, " ")
		tried, want = append(tried, name), append(want, c.asks)
		steps = append(append(append(steps, "call "+c.call), c.then...), "idle")
		if strings.HasPrefix(name, "volume") || name == "toggleMute" {
			steps = append(steps, "home after") // or the next one starts from what this one made of it
		}
	}
	slices.Sort(named)
	slices.Sort(tried)
	equal(t, "what the guide names", slices.DeleteFunc(named, func(name string) bool { return name == "omarchy" }), tried)

	status := home(denOn, denOnly, cast("paused", 2, 3, 4), noSpeaker)
	_, calls := useDesk(t, map[string]string{"": status, "-after": with(status, `"volume":12`, `"volume":77,"muted":false`)}, steps, "")
	if got := asked(calls); !slices.Equal(got, want) {
		t.Errorf("it asked %q,\nwant %q", got, want)
	}

	looks, calls := useDesk(t, map[string]string{"": status}, []string{"rest", "call open", "see den", "call close", "call toggle", "see den", "call toggle", "idle", "call status", "call refresh", "idle"}, "")
	for i, open := range map[int]bool{1: false, 3: true, 4: false, 6: true, 7: false} {
		if looks[i].Open != open {
			t.Errorf("look %d: the panel is open: %t, want %t", i, looks[i].Open, open)
		}
	}
	equal(t, "the summary", looks[9].Said, "den · On · casting · Holiday · TV speakers 12")
	if n := strings.Count(calls, "status --json\n"); n != 4 { // at the start, each time the panel opens, and when it was told to
		t.Errorf("the TV was asked %d times:\n%s", n, calls)
	}
}

// The remote has the TV's volume at once, from its line to the TV, and tells the widget by the same way.
func TestTheWidgetIsToldTheTVsVolume(t *testing.T) {
	looks, calls := useDesk(t, map[string]string{"": home(denOn, denOnly, noSpeaker)}, []string{"open", "see 12", "call tvVolume bedroom 44 true", "rest", "call tvVolume den 31 false", "see 31", "idle"}, "31")
	if looks[4].has("44") || !looks[4].has("12") {
		t.Errorf("another TV's volume shows: %+v", looks[4])
	}
	if got := asked(calls); len(got) != 0 {
		t.Errorf("rimokon was asked %q", got)
	}
}
