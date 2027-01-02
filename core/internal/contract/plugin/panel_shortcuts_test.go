//go:build linux || darwin

package plugin

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// shortcuts is what can be bound to a key, as `omarchy-shell eyad.rimokon <command>`, and what each has
// the program asked, or a terminal. The ones without that only answer, or open the panel.
var shortcuts = []struct{ call, asks string }{
	{"remote", "-t =den remote --window --toggle"},
	{"caster", "-t =den cast --window"},
	{"togglePower", "-t =den tv off"},
	{"volumeUp", "-t =den vol 17"},
	{"volumeDown", "-t =den vol 7"},
	{"toggleMute", "-t =den mute"},
	{"toggleScreen", "-t =den screen on"},
	{"mirrorScreen", "-t =den screen mirror"},
	{"extendScreen", "-t =den screen extend"},
	{"toggleHeadless", "-t =den headless on"},
	{"scene movie", "-t =den movie"},
	{"setup", "terminal: rimokon setup"},
	{"install", "terminal: if command -v pacman >/dev/null; then"},
	{"toggle", ""}, {"open", ""}, {"close", ""}, {"status", ""}, {"refresh", ""},
}

// Every command in the guide's table of them is there, and does what the table says.
func TestTheWidgetsShortcutsDoWhatTheGuideSays(t *testing.T) {
	omarchyShell(t)
	table := section(t, read(t, contract.Repo("docs", "omarchy-and-mac.md")), "`omarchy-shell eyad.rimokon <command>`:\n", "\n\nThe ")
	var named, tried []string
	for _, row := range strings.Split(table, "\n") {
		cell, _, _ := strings.Cut(strings.TrimPrefix(row, "| "), " | ")
		for _, m := range regexp.MustCompile("`([a-zA-Z]+)").FindAllStringSubmatch(cell, -1) {
			named = append(named, m[1])
		}
	}
	for _, c := range shortcuts {
		name, _, _ := strings.Cut(c.call, " ")
		tried = append(tried, name)
	}
	slices.Sort(named)
	slices.Sort(tried)
	equal(t, "what the guide names", slices.DeleteFunc(named, func(name string) bool { return name == "omarchy" }), tried)

	after := strings.Replace(panelDen, `"volume":12`, `"volume":77`, 1)
	for _, c := range shortcuts {
		if c.asks == "" {
			continue
		}
		t.Run(c.call, func(t *testing.T) {
			t.Parallel()
			presses, last := []string{"see TV ON", "idle", "call " + c.call, "idle"}, "den"
			if strings.Contains(c.asks, "vol") || strings.Contains(c.asks, "mute") {
				presses, last = presses[:3], "77" // it waits a moment for more of them
			}
			_, calls := usePanel(t, map[string]string{"": panelDen, "-after": after}, presses, last)
			asked := slices.DeleteFunc(strings.Split(calls, "\n"), func(call string) bool {
				return call == "" || call == "mpris" || call == "remote --window --check" || strings.HasSuffix(call, "status --json")
			})
			if len(asked) != 1 || c.call != "install" && asked[0] != c.asks || !strings.HasPrefix(asked[0], c.asks) {
				t.Errorf("it asked %q, want %q", asked, c.asks)
			}
		})
	}
	t.Run("the panel", func(t *testing.T) {
		t.Parallel()
		looks, _ := usePanel(t, map[string]string{"": panelDen}, []string{"see TV ON", "call close", "call open", "call toggle", "call toggle"}, "den")
		for i, open := range []bool{true, true, false, true, false, true} {
			if looks[i].Open != open {
				t.Errorf("look %d: the panel is open: %v, want %v", i, looks[i].Open, open)
			}
		}
	})
	t.Run("the summary", func(t *testing.T) {
		t.Parallel()
		looks, calls := usePanel(t, map[string]string{"": panelDen}, []string{"see TV ON", "idle", "call status", "call refresh", "idle"}, "den")
		equal(t, "the summary", looks[3].Said, "TV on")
		if n := strings.Count(calls, "status --json\n"); n < 2 {
			t.Errorf("the TV was asked %d times:\n%s", n, calls)
		}
	})
}

// The remote has the TV's volume at once, from its line to the TV, and tells the widget by the same way.
func TestTheWidgetIsToldTheTVsVolume(t *testing.T) {
	looks, calls := usePanel(t, map[string]string{"": panelDen}, []string{"see 12", "call tvVolume bedroom 44 true", "call tvVolume den 31 false"}, "31")
	if looks[2].has("44") || !looks[2].has("12") {
		t.Errorf("another TV's volume shows: %+v", looks[2])
	}
	excludes(t, calls, " vol ", "mute")
}
