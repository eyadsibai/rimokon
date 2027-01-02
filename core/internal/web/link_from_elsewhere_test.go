package web

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// The link is opened from a chat, or by a phone's camera: for the browser, somebody else's page sends it there. It has to
// open the page all the same, and the browser's own list of what was visited doesn't get the key.
func TestTheLinkOpensFromSomewhereElse(t *testing.T) {
	b := startBrowser(t)
	f, owner := newFake(t)
	f.status = `{"tv": {"id": "living_room", "backend": "lg", "reachable": true, "on": true, "volume": 12, "muted": false}}`
	simple := simplePage(t, owner)
	s := fixedServer(t)
	_, key := pass(t, s, 3*time.Hour, 40)
	for name, address := range map[string]string{
		"the page":           strings.Replace(simple, "/simple?", "/?", 1),
		"with large buttons": simple,
		"a guest's":          serving(t, s) + "/guest?t=" + key,
	} {
		t.Run(name, func(t *testing.T) {
			b.t = t
			b.open(`data:text/html,<a href="` + address + `">the TV's remote</a>`)
			b.events = nil
			b.run(`document.querySelector("a").click()`, nil)
			for !slices.Contains(b.events, "Page.loadEventFired") {
				b.read("the page")
			}
			var got struct {
				Address string
				Buttons int
				Says    string
			}
			b.run(`({ address: location.pathname + location.search, buttons: document.querySelectorAll("button").length, says: document.body.innerText.slice(0, 80) })`, &got)
			if got.Buttons < 5 || strings.Contains(got.Address, "?") {
				t.Errorf("it's at %s, with %d buttons, and says %q", got.Address, got.Buttons, got.Says)
			}
		})
	}
}
