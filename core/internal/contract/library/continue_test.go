//go:build linux || darwin

package library

import (
	"net/http"
	"testing"
	"time"
)

// What was being watched: rimokon library continue. Each server has its own list of it, the last watched first.

func TestContinue(t *testing.T) {
	l := newLibraries(t)
	l.put()
	// Those of both, by when each was watched. An episode that wasn't begun has no time: it stays after the one before it
	l.wantIDs([]string{"jf:m2", "px:100", "px:33", "jf:e2", "px:32"}, "continue")
	l.rimokon(l.h, "continue").Want(0, `jf:m2                    Arrival (2016)  (at 30:01 of 1:56:00)
px:100                   Dune (2021)  (at 1:02:03 of 2:35:00)
px:33                    The Bear · S2E3 · Chapter 3  (not begun yet, 30 min)
jf:e2                    Severance · S1E2 · Episode 2  (at 1:02 of 50:00)
px:32                    The Bear · S2E2 · Chapter 2  (at 0:05 of 30:00)
`, "")
	l.rimokon(l.h, "continue", "--library", "px", "--limit", "1").Want(0, "px:100                   Dune (2021)  (at 1:02:03 of 2:35:00)\n", "")
	wantQuery(t, "Plex's query", l.px.last(t, "/hubs/continueWatching").Query, map[string]string{"count": "1"})
	wantQuery(t, "Jellyfin's query", l.jf.last(t, "/UserItems/Resume").Query, map[string]string{"userId": "u1", "limit": "50", "mediaTypes": "Video",
		"fields": "MediaSources,ProductionYear,ParentId,DateCreated", "enableImageTypes": "Primary,Thumb", "imageTypeLimit": "1"})
	// A row has when it was watched too, here only
	row := l.rows(l.h, "continue", "--library", "px")[0]
	wantEqual(t, "place and time", []any{row["position"], row["watched"]}, []any{float64(3723), float64(1714680000)})
	if row := l.rows(l.h, "recent", "--library", "px")[0]; row["watched"] != nil {
		t.Errorf("a row of another list has %v", row["watched"])
	}
	l.rimokon(l.h, "continue", "Dune").Want(2, "", "rimokon: usage: rimokon library continue [--json] [--library NAME] [--limit N]\n")
}

// What cast played since is where cast has it, and gone from the list once it was played to its end.
func TestContinue_TheLaterPlaceWins(t *testing.T) {
	l := newLibraries(t)
	l.putOnly("px")
	now := time.Now().Unix()
	l.writeJSON(l.positionsPath(), object{
		"library:px:100": object{"pos": 4000, "dur": 9300, "t": now, "watched": false},
		"library:px:33":  object{"pos": 0, "dur": 1800, "t": now, "watched": true},
		"library:px:32":  object{"pos": 900, "dur": 1800, "t": 1714400000, "watched": false}, // from before Plex's
	})
	l.rimokon(l.h, "continue").Want(0, `px:100                   Dune (2021)  (at 1:06:40 of 2:35:00)
px:32                    The Bear · S2E2 · Chapter 2  (at 0:05 of 30:00)
`, "")
}

func TestContinue_ThatAServerCantSay(t *testing.T) {
	l := newLibraries(t)
	l.put()
	l.jf.say("/UserItems/Resume", reply{status: http.StatusNotFound})
	const old = "rimokon: jf: this server can't say what was being watched; a newer Jellyfin can\n"
	l.rimokon(l.h, "continue", "--limit", "1").Want(0, "px:100                   Dune (2021)  (at 1:02:03 of 2:35:00)\n", old)
	l.rimokon(l.h, "continue", "--library", "jf").Want(1, "", old)
	l.px.say("/hubs/continueWatching", reply{status: http.StatusInternalServerError})
	l.rimokon(l.h, "continue").Want(1, "", old+"rimokon: px: "+l.px.URL+" answered HTTP 500\n")
	// A server with other lists of the home page, and nothing begun
	l.px.say("/hubs/continueWatching", reply{body: object{"MediaContainer": object{"size": 1, "Hub": []object{
		{"hubIdentifier": "home.movies.recent", "type": "movie", "Metadata": []object{plexMovie(nil)}}}}}})
	l.rimokon(l.h, "continue", "--library", "px").Want(0, "nothing was begun that isn't finished\n", "")
	for _, odd := range []any{object{"MediaContainer": object{"Hub": "none"}}, object{"MediaContainer": object{"Hub": []any{1}}}, []any{}} {
		l.px.say("/hubs/continueWatching", reply{body: odd})
		l.rimokon(l.h, "continue", "--library", "px").Want(1, "", "rimokon: px: "+l.px.URL+" didn't answer like a media server (it sent something else); is the address right?\n")
	}
}

// With an API key alone Jellyfin doesn't know whose list to give.
func TestContinue_WithoutAUser(t *testing.T) {
	l := newLibraries(t)
	l.putOnly("jf")
	l.h.ConfigTOML(libraryTOML("jf", "jellyfin", l.jf.URL, "", "jf-1"))
	l.token("jf", object{"url": l.jf.URL, "token": token})
	l.rimokon(l.h, "continue").Want(1, "", "rimokon: jf: without a user Jellyfin can't say what was being watched; add the library again with --user NAME\n")
	wantEqual(t, "requests", len(l.jf.requests()), 0)
}

// The windows show what was being watched before what was added last, each once. A server that can't say has the newest alone.
func TestRecent_WithWhatWasBegunFirst(t *testing.T) {
	l := newLibraries(t)
	l.put()
	newest := l.rows(l.h, "recent", "--library", "px")
	begun := l.rows(l.h, "continue", "--library", "px")
	rows := l.rows(l.h, "recent", "--begun-first", "--library", "px")
	var ids, want []any
	has := map[any]bool{}
	for _, r := range append(begun, newest...) {
		if !has[r["id"]] {
			want, has[r["id"]] = append(want, r["id"]), true
		}
	}
	for _, r := range rows {
		ids = append(ids, r["id"])
	}
	wantEqual(t, "what the window lists", ids, want)
	wantEqual(t, "the first one's place", rows[0]["position"], float64(3723))
	if len(begun) == 0 || len(want) == len(begun)+len(newest) {
		t.Fatalf("the two lists should have something, and something in common: %v, %v", begun, newest)
	}
	l.wantIDs([]string{"px:100", "px:33"}, "recent", "--begun-first", "--limit", "2", "--library", "px")
	l.px.say("/hubs/continueWatching", reply{status: http.StatusInternalServerError})
	rows = l.rows(l.h, "recent", "--begun-first", "--library", "px")
	wantEqual(t, "without what was begun", len(rows), len(newest))
	l.rimokon(l.h, "search", "--begun-first", "Dune").Want(2, "", "rimokon: unknown option '--begun-first' (rimokon library --help)\n")
}
