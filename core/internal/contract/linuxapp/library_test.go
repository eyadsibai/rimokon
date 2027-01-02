//go:build linux

package linuxapp

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/mediaserver"
)

// clicksOn clicks the middle of these words, as they stand in the window.
func (s *person) clicksOn(words string) {
	s.t.Helper()
	at := s.sees(s.at, words, func(l looked) bool { return l.text(words) }).Places[words]
	s.clicks(control{X: at.X + at.Width/2, Y: at.Y + at.Height/2})
}

// The caster goes through a media server by its folders and pages. The library's commands are the real
// program's here, against a simulated server whose pages have one thing each.
func TestTheCasterBrowsesAMediaServer(t *testing.T) {
	t.Parallel()
	sim := mediaserver.Start(t)
	sim.Set("short_page", "yes")
	sim.Set("folder_last", "yes")
	s := newPerson(t, fakeStatus)
	s.withJobs(false)
	s.at = "cast"
	rimokon := contract.New(t).Path("install/bin/rimokon")
	s.rimokonIs(`case "$*" in log*) ;; *--stdin)`, `case "$*" in log*) ;; "library list"*|"library browse"*|"library search"*) exec '`+rimokon+`' "$@" ;; *--stdin)`)
	s.write("config/rimokon/config.toml", "[library.nas]\nkind = 'dlna'\nurl = '"+sim.Description()+"'\nserver = '"+mediaserver.UDN+"'\n", 0600)
	s.opens()

	// shows waits for a page: where it is, and the one thing that's there
	shows := func(where, name string) {
		t.Helper()
		s.sees("cast", name+" at "+where, func(l looked) bool {
			for _, other := range []string{"Arrival", "Films", "Other film", "A second film", "Holiday"} {
				if l.text(other) != (other == name) {
					return false
				}
			}
			return l.text(where)
		})
	}
	s.clicksOn("nas")
	shows("nas", "Arrival")
	s.clicksOn("‹") // there's nothing before it
	shows("nas", "Arrival")
	s.clicksOn("›")
	shows("nas", "Films")
	s.clicksOn("›") // nor after this
	shows("nas", "Films")
	s.clicksOn("Films")
	shows("nas / Films", "Other film")
	s.clicksOn("›")
	shows("nas / Films", "A second film")
	s.clicksOn("‹")
	shows("nas / Films", "Other film")
	s.clicksOn("↑") // back to the page that it's on
	shows("nas", "Films")
	s.clicksOn("‹")
	shows("nas", "Arrival")
	s.clicksOn("›")
	shows("nas", "Films")
	s.does("looking around", deed{runs: "(library browse .*)*"})

	// What plays is what the program calls it: a film, or the whole folder
	var page struct{ Items []struct{ Src, ID string } }
	look := func(args ...string) (string, string) {
		t.Helper()
		cmd := exec.Command(rimokon, append([]string{"library", "browse", "--library", "nas", "--json"}, args...)...)
		cmd.Env = s.env
		out, err := cmd.Output()
		if err != nil || json.Unmarshal(out, &page) != nil || len(page.Items) != 1 {
			t.Fatalf("library browse %q: %s (%v)", args, out, err)
		}
		return page.Items[0].Src, page.Items[0].ID
	}
	_, folder := look("--offset", "1")
	film, _ := look("--container", folder)
	plays := func(how, command, given string) {
		t.Helper()
		if j := s.job(); j.command != command || j.given != given+"\n" {
			t.Errorf("%s ran %q with %q, want %q with %q", how, j.command, j.given, command, given)
		}
	}
	s.types("↓ f")
	plays("f on a folder", "cast play --folder --stdin", "library:"+folder)
	s.types("⏎")
	shows("nas / Films", "Other film")
	s.types("⏎")
	plays("Enter on a film", "cast play --stdin", film)
	s.types("a")
	plays("a on a film", "cast add --stdin", film)

	// A search is for the server, and nobody else sees what for
	s.types("/ a r r i v a l")
	s.sees("cast", "what the search finds", func(l looked) bool { return l.text("Arrival") && !l.text("Other film") && !l.text("‹") })
	s.types("⏎")
	arrival, _ := look()
	plays("Enter in the search", "cast play --stdin", arrival)
	if calls := s.calls(); !strings.Contains(calls, "rimokon library search --json --library nas --stdin\n") || strings.Contains(calls, "arrival") {
		t.Errorf("the search isn't on its stdin: %s", calls)
	}
	s.types("Esc")
	shows("nas / Films", "Other film")

	// The server goes away
	sim.Stop()
	s.clicksOn("↑")
	s.sees("cast", "why there's nothing", func(l looked) bool {
		return l.text("cannot reach the DLNA server") && !l.text("Other film") && !l.text("Films")
	})
	s.quit()
}
