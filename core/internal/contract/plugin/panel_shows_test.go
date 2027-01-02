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
	looks, calls := usePanel(t, map[string]string{"": panelDen}, []string{"twice family night"}, "Netflix opens. Choose family night there.")
	if n := strings.Count(calls, " show "); n != 1 {
		t.Errorf("started %d times:\n%s", n, calls)
	}
	contains(t, calls, "-t =den show family_night\n")
	if !looks[0].has("Netflix") {
		t.Errorf("the button doesn't say where the show is: %+v", looks[0])
	}
}

// Some services open only their app, where the show is to be chosen. That's said once it opens: the
// button has no mark for it.
func TestPanelsShowHasNoMarkWhenOnlyItsAppOpens(t *testing.T) {
	marked := strings.Replace(panelDen, `"app_only":false`, `"app_only":true`, 1)
	if marked == panelDen {
		t.Fatal("den's show is another")
	}
	plain, _ := usePanel(t, map[string]string{"": panelDen}, nil, "family night")
	got, _ := usePanel(t, map[string]string{"": marked}, nil, "family night")
	equal(t, "the panel", got, plain)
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
