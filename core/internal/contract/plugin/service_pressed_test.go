//go:build linux || darwin

package plugin

import (
	"slices"
	"testing"
	"time"
)

// pressed is something that the service shows as soon as it's pressed, before the TV's status says so:
// what shows it, as it was and as it is from then on.
type pressed struct {
	does, runs  string
	shows       string
	before, now any
}

func (s *aService) pressed() []pressed {
	all := []pressed{{"service.setTvPower(false)", "tv off", "service.tvOn", true, false}}
	if s.folder.name == "bar" {
		all = append(all,
			pressed{"service.cancelSleep()", "tv off --cancel", "service.sleeping", true, false},
			pressed{"service.setScreen(true)", "screen on", "service.screenActive", false, true},
			pressed{`service.setScreenLayout("mirror")`, "screen mirror", "service.screenActive", false, true},
			// What it does goes by how it was, though that changes as it starts
			pressed{"service.toggleHeadless()", "headless on", "service.screenActive", false, true},
		)
	}
	return all
}

// What's pressed shows at once, and only if it's really on its way: while something else runs it's
// turned away, and that is said. A TV that never does it has its own word back after 45 s.
func TestWhatWasPressedShowsOnceItRuns(t *testing.T) {
	inBoth(t, func(t *testing.T, s *aService) {
		asleepIn := func(d time.Duration) map[string]any {
			return map[string]any{"sleep_at": time.Now().Add(d).UTC().Format(time.RFC3339)}
		}
		for _, p := range s.pressed() {
			s.statusComes(asleepIn(time.Hour))
			s.is(p.shows, p.before)

			s.holds("*movie")
			s.js(`service.runScene("movie")`)
			s.until("service.busy", true)
			busy := len(s.ran())
			s.is(p.does+"; "+p.shows, p.before)
			s.is("service.actionStatus === "+s.json(s.word("service.stillRunning"))+".replace('%1', service.runningLabel)", true)
			s.letsGo()
			s.until("service.busy", false)
			if got := s.ran(); slices.Contains(got[min(busy, len(got)):], p.runs) {
				t.Errorf("%s was turned away, and ran: %q", p.does, got)
			}

			s.holds("*'" + p.runs + "'")
			s.is(p.does+"; "+p.shows, p.now)
			s.letsGo()
			s.until("service.busy", false)
			s.statusComes(nil) // which says what it was before
			if p.runs != "tv off --cancel" {
				s.is(p.shows, p.now)
				s.is("after(46000); "+p.shows, p.before)
			}
			if got := s.ran(); got[len(got)-1] != p.runs {
				t.Errorf("%s ran %q", p.does, got)
			}
		}
	})
}

// A second press of the switch of the virtual screen is the other way round.
func TestTheVirtualScreensSwitch(t *testing.T) {
	t.Parallel()
	s := startService(t, folders()[0]) // the widget's alone
	for _, run := range []string{"headless on", "headless off"} {
		s.js("service.toggleHeadless()")
		s.until("service.busy", false)
		s.waitFor(run, func() bool { got := s.ran(); return got[len(got)-1] == run })
		s.all["screen"] = map[string]any{"active": run == "headless on"}
		s.comes()
	}
}

// Any app on the TV can say what plays, and the bar's tooltip reads markup.
func TestWhatPlaysIsNoMarkup(t *testing.T) {
	t.Parallel()
	s := startService(t, folders()[0])
	s.statusComes(map[string]any{"playing": map[string]any{"title": `<b>Heat</b> <img src="http://films.test/a">`}})
	s.is("service.nowTitle", `‹b›Heat‹/b› ‹img src="http://films.test/a"›`)
	s.is("/[<>]/.test(service.summary)", false)
	s.is(`service.summary.includes("Heat")`, true)
}
