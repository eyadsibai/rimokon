package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/shows"
)

// Exercise the whole service/TV matrix independently of the app's
// installed state. A protocol's general launch support proves no title.
func TestShowRequestOrAppOnlyByServiceAndTV(t *testing.T) {
	cases := []struct {
		service, id string
		direct      []string
	}{
		{"Netflix", "movie:814111000001", []string{"lg", "androidtv", "roku"}},
		{"Netflix", "series:814111000001", []string{"androidtv", "roku"}},
		{"Netflix", "814111000001", []string{"androidtv"}},
		{"Disney+", "movie:8e06a8b7-d667-4e31-939d-f40a6dd78a88", []string{"roku"}},
		{"Disney+", "8e06a8b7-d667-4e31-939d-f40a6dd78a88", nil},
		{"Disney+", "entity-8e06a8b7-d667-4e31-939d-f40a6dd78a88", nil},
		{"Disney+", "play/8e06a8b7-d667-4e31-939d-f40a6dd78a88", nil},
		{"Disney+", "movies/7X592hsrOB4X", nil},
		{"Disney+", "series/1xy9TAOQ0M3r", nil},
		{"YouTube", "dQw4w9WgXcQ", []string{"lg", "samsung", "roku", "androidtv"}},
		{"YouTube", "playlist/PLrAXtmErZgOeiKm4sgNOknGvNjby9efdf", nil},
		{"Shahid", "series-123", nil},
		{"Shahid", "season-864874-864875", nil},
		{"Prime Video", "B000000001", nil},
		{"Prime Video", "amzn1.dv.gti.1f1322dd-9340-4847-81b9-cb81fb6b5cf0", nil},
		{"Plex", "movie/the_film", nil},
		{"Plex", "show/the_film/season/1/episode/2", nil},
	}
	for _, row := range cases {
		s := shows.Title{Service: row.service, ID: row.id}
		if !s.Valid() {
			t.Fatal("bad route fixture", s.Service, row.id)
		}
		for _, kind := range []string{"lg", "samsung", "roku", "androidtv"} {
			msg := whyOnlyApp(s, kind)
			if (msg == "") != slices.Contains(row.direct, kind) {
				t.Errorf("%s %s %s: %q", kind, s.Service, row.id, msg)
			}
			if msg != "" && (!strings.HasPrefix(msg, "Opening "+s.Service+". ") || strings.Contains(msg, row.id)) {
				t.Errorf("notice for %s: %s", kind, msg)
			}
		}
	}
}
