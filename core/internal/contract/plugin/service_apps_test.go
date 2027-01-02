//go:build linux || darwin

package plugin

import (
	"strings"
	"testing"
)

// The app's buttons for the TV's own apps come from a list that the program makes, also while the TV
// doesn't answer. A list made without it is asked for again once it's back. One that somebody asks for
// while another is made comes after that, as the settings may have changed.
func TestTheAppsAreAskedForAgain(t *testing.T) {
	t.Parallel()
	s := startService(t, folders()[1]) // the widget has no apps
	asked := func() (n int) {
		for _, line := range s.lines("ran") {
			if strings.HasSuffix(line, "apps --json") {
				n++
			}
		}
		return n
	}
	s.waitFor("question for the apps at the start", func() bool { return asked() == 1 })
	s.js("service.fastPolling = true") // as the app has it, always
	// one is how often it's asked for, by what the service does next and by the statuses after it
	one := func(what string, want int, do func()) {
		t.Helper()
		before := asked()
		do()
		for range 2 {
			s.statusComes(nil)
			s.until("processes().some(it => it.running && it.command.includes('apps'))", false)
		}
		if n := asked() - before; n != want {
			t.Errorf("%s, the apps are asked for %d times, want %d", what, n, want)
		}
	}
	back := func(on bool) map[string]any { return map[string]any{"reachable": on, "on": on} }
	for _, checked := range []string{"false", "true"} { // whether the TV itself said what's on it
		s.answer("*'apps --json'", `echo '{"checked":`+checked+`,"apps":[{"id":"n","title":"Netflix","available":true}]}'`)
		s.statusComes(back(false))
		one("by a press while the TV is away", 1, func() { s.js("service.refreshApps(true)") })
		again := map[string]int{"false": 1, "true": 0}[checked]
		one("once the TV is back, after a list with checked "+checked, again, func() { s.statusComes(back(true)) })
		s.is("service.appButtons.map(app => app.title)", []string{"Netflix"})
	}

	s.holds("*'apps --json'")
	before := asked()
	s.js("service.refreshApps(true)")
	s.waitFor("question for the apps", func() bool { return asked() == before+1 })
	one("twice while it's answered", 1, func() {
		s.js("service.refreshApps(true); service.refreshApps(true)")
		s.letsGo()
		s.letsGo()
	})
}
