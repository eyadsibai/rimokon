//go:build linux || darwin

package plugin

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/kindtable"
)

// What the bar's panel shows for each kind of TV, by what `status --json` says it can do (#863).
// RIMOKON_GOLDEN=write records testdata/panel-kinds.txt again.
func TestPanel_ShowsWhatEachKindOfTVCanDo(t *testing.T) {
	type object = map[string]any
	table := kindtable.New("lg", "samsung", "androidtv", "firetv", "roku", "chromecast", "dlna", "cec", "invented")
	statuses, steps, kinds := map[string]string{}, []string{}, []string{}
	lines := read(t, contract.Repo("core", "internal", "cli", "testdata", "kinds", "abilities.jsonl"))
	for _, line := range strings.Split(strings.TrimSpace(lines), "\n") {
		var says struct{ TV object }
		if err := json.Unmarshal([]byte(line), &says); err != nil {
			t.Fatal(err)
		}
		kind := says.TV["backend"].(string)
		for name, v := range (object{"id": "living_room", "reachable": true, "on": true, "volume": nil}) {
			says.TV[name] = v
		}
		status, err := json.Marshal(object{"tv": says.TV, "speaker": object{}, "screen": object{}, "setup": object{"configured": true}, "scenes": []any{},
			"tvs": []object{{"id": "living_room", "kind": kind, "current": true}}})
		if err != nil {
			t.Fatal(err)
		}
		statuses[""], statuses["-"+kind] = string(status), string(status)
		steps, kinds = append(steps, "home "+kind), append(kinds, kind)
	}
	// The bar alone, and then the panel
	looks, _ := useDesk(t, statuses, append(append(slices.Clone(steps), "open"), steps...), "")
	for i, kind := range kinds {
		bar, l := looks[i+1], looks[len(kinds)+i+2]
		table.Add(kind, kind, "panel", fmt.Sprintf("says %q\ncan press %q, and not %q\nicon %q: %s", l.Texts, l.Stops, l.Off, bar.Icon, bar.Tip))
	}
	table.Hold(t, contract.Repo("core", "internal", "contract", "plugin", "testdata", "panel-kinds.txt"))
}
