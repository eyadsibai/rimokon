//go:build linux || darwin

package roku

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

// The palette offers what the Roku said that it has, as the remotes' buttons do, and never asks it. Without
// that list nothing says which channels are there.
func TestPaletteOffersTheChannelsThatTheRokuListed(t *testing.T) {
	h := newTV(t)
	h.ConfigTOML(fmt.Sprintf("apps=['Plex','Netflix','Disney+']\n[tv.living]\nkind='roku'\nhost='%s'\napi_port=%d\n", h.sim.Host(), h.sim.Port()) +
		"[show.film]\nservice='Disney+'\nid='movie:8e06a8b7-d667-4e31-939d-f40a6dd78a88'\n[show.songs]\nservice='YouTube'\nid='playlist/PLrAXtmErZgOeiKm4sgNOknGvNjby9efdf'\n[show.arabic]\nservice='Shahid'\nid='series-49924394247189'\n")
	rows := func() (names []string, ids map[string]string) {
		t.Helper()
		r := h.Run("rimokon", "palette", "--json")
		var list []struct{ ID, Kind, Name, State string }
		if r.Code != 0 || json.Unmarshal([]byte(r.Out), &list) != nil {
			t.Fatalf("exit %d, %q %q", r.Code, r.Out, r.Err)
		}
		ids = map[string]string{}
		for _, row := range list {
			names, ids[row.Name] = append(names, strings.TrimSpace(row.Kind+" "+row.Name+" "+row.State)), row.ID
		}
		return names, ids
	}
	want := func(when string, want ...string) {
		t.Helper()
		if got, _ := rows(); strings.Join(got, ", ") != strings.Join(want, ", ") {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
	}
	want("never asked", "room living")

	h.set(map[string]any{"apps": []map[string]string{{"id": "12", "name": "Netflix"}, {"id": "291097", "name": "Disney Plus"}, {"id": "4242", "name": "Shahid"}}})
	h.Run("rimokon", "apps", "--json").WantMatch(0, `(?s).+`, "")
	want("asked a moment ago", "room living", "app Netflix cached", "app Disney+ cached", "show film cached", "show arabic cached")
	_, ids := rows()
	h.wantNoEffects()
	for _, name := range []string{"Disney+", "film", "arabic"} {
		h.Run("rimokon", "palette", "--run", ids[name]).Want(0, "", "")
	}
	var sent []string
	for _, l := range h.sim.State().Launches {
		sent = append(sent, strings.TrimSpace(l.ID+" "+l.Params.Get("mediaType")+" "+l.Params.Get("contentId")))
	}
	if got := strings.Join(sent, ", "); got != "291097, 291097 movie 8e06a8b7-d667-4e31-939d-f40a6dd78a88, 4242" {
		t.Errorf("opened %q", got)
	}

	saved := h.Path("state", "rimokon", "apps", "living.json")
	data, err := os.ReadFile(saved)
	if err != nil {
		t.Fatal(err)
	}
	old := regexp.MustCompile(`"at": *[0-9.]+`).ReplaceAll(data, []byte(`"at": 1000000000`))
	if err := os.WriteFile(saved, old, 0o600); err != nil {
		t.Fatal(err)
	}
	want("asked long ago", "room living", "app Netflix stale", "app Disney+ stale", "show film stale", "show arabic stale")
}
