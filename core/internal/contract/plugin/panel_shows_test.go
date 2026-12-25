//go:build linux || darwin

package plugin

import (
	"strings"
	"testing"
)

const (
	panelTwoTVs = `"tvs":[{"id":"den","kind":"lg","host":"d","default":true},{"id":"bedroom","kind":"lg","host":"b"}],"speaker":{},"setup":{"configured":true}`
	panelDen    = `{"tv":{"id":"den","backend":"lg","reachable":true,"on":true,"volume":12},"shows":[{"name":"family_night","service":"Netflix","app_only":false}],` + panelTwoTVs + `}`
	panelBed    = `{"tv":{"id":"bedroom","backend":"lg","reachable":true,"on":true,"volume":14},"shows":[],` + panelTwoTVs + `}`
)

func TestPanelStartsAShowOnceForTwoQuickTaps(t *testing.T) {
	_, calls := usePanel(t, map[string]string{"": panelDen}, []string{"twice family night"}, "den")
	if n := strings.Count(calls, " show "); n != 1 {
		t.Errorf("started %d times:\n%s", n, calls)
	}
	contains(t, calls, "-t =den show family_night\n")
}

// Another TV may not have the app. Until its status comes, the buttons of the TV before are gone, as
// the rest of what was known of it.
func TestPanelHasNoShowsOfTheTVBefore(t *testing.T) {
	looks, _ := usePanel(t, map[string]string{"": panelDen, "-tv-bedroom": panelBed}, []string{"bedroom"}, "bedroom")
	if !looks[0].has("family night") {
		t.Fatalf("den has no show: %+v", looks[0])
	}
	if looks[1].has("family night") {
		t.Errorf("den's show is offered for bedroom, before its status: %+v", looks[1])
	}
}
