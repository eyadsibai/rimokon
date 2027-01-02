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
		{"YouTube", "dQw4w9WgXcQ", []string{"lg", "samsung", "roku", "androidtv", "firetv"}},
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
		for _, kind := range []string{"lg", "samsung", "roku", "androidtv", "firetv"} {
			msg := whyOnlyApp(s, kind)
			if (msg == "") != slices.Contains(row.direct, kind) {
				t.Errorf("%s %s %s: %q", kind, s.Service, row.id, msg)
			}
			if msg != "" && (!strings.HasPrefix(msg, "Opening "+s.Service+". ") || strings.Contains(msg, row.id)) {
				t.Errorf("notice for %s: %s", kind, msg)
			}
			// Nobody has shown that an app or a TV can't: only that Rimokon doesn't know how
			if strings.Contains(msg, "can't") {
				t.Errorf("%s %s %s: %q says more than is known", kind, s.Service, row.id, msg)
			}
		}
	}
}

// What's missing can be only the kind, which the owner was unsure of. Then the notice says that, and not
// that there's no way.
func TestAnAppOnlyShowSaysWhatIsMissing(t *testing.T) {
	const noWay = ". Choose the title there. Rimokon doesn't know a way yet to open it directly on this TV."
	for _, c := range []struct{ service, id, kind, want string }{
		{"Netflix", "81411100", "lg", "Opening Netflix. Choose the title there. If it's a movie, remove the button and save it again with --kind movie, and Rimokon asks this TV for it."},
		{"Netflix", "81411100", "roku", "Opening Netflix. Choose the title there. If it's a movie, series or episode, remove the button and save it again with --kind movie, series or episode, and Rimokon asks this TV for it."},
		{"Disney+", "8e06a8b7-d667-4e31-939d-f40a6dd78a88", "roku", "Opening Disney+. Choose the title there. If it's a movie, remove the button and save it again with --kind movie, and Rimokon asks this TV for it."},
		{"Disney+", "entity-8e06a8b7-d667-4e31-939d-f40a6dd78a88", "roku", "Opening Disney+" + noWay},
		{"Netflix", "81411100", "samsung", "Opening Netflix" + noWay},
		{"Netflix", "series:81411100", "lg", "Opening Netflix" + noWay},
		{"Shahid", "series-98765", "lg", "Opening Shahid" + noWay},
		{"YouTube", "playlist/PLrAXtmErZgOeiKm4sgNOknGvNjby9efdf", "androidtv", "Opening YouTube" + noWay},
	} {
		if got := whyOnlyApp(shows.Title{Service: c.service, ID: c.id}, c.kind); got != c.want {
			t.Errorf("%s %s on %s: %q, want %q", c.service, c.id, c.kind, got, c.want)
		}
	}
}
