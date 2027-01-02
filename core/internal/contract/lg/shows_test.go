//go:build linux || darwin

package lg

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestShowMovieUsesTheLGLauncherAndOnlyTheMovieID(t *testing.T) {
	h := newTV(t)
	h.input("https://www.netflix.com/title/81411100?trackId=marker#private\n").Rimokon("shows", "add", "movie", "--kind", "movie").Want(0, "saved movie\n", "")
	h.Rimokon("-t", "living", "show", "movie").Want(0, "Asked Netflix to open it.\n", "")
	got := h.state().Launches
	if len(got) != 1 || got[0].ID != "netflix" || got[0].ContentID == "" || got[0].Params["contentId"] != got[0].ContentID || got[0].Params["contentId"] != "m=http%3A%2F%2Fapi.netflix.com%2Fcatalog%2Ftitles%2Fmovies%2F81411100&source_type=4" {
		t.Fatalf("wrong launcher payload: %+v", got)
	}
	if !strings.Contains(h.Rimokon("apps", "--json").Out, "movie") {
		t.Fatal("saved show missing beside favourite apps")
	}
}
func TestShowAppOnlyMakesOneLaunchAndSaysWhy(t *testing.T) {
	h := newTV(t)
	h.input("https://watch.plex.tv/movie/example\n").Rimokon("shows", "add", "example").Want(0, "saved example\n", "")
	h.Rimokon("show", "example").Want(0, "Opening Plex. Choose the title there. Rimokon doesn't know a way yet to open it directly on this TV.\n", "")
	if l := h.state().Launches; len(l) != 1 || l[0].ID != "cdp-30" || len(l[0].Params) != 0 {
		t.Fatalf("expected just Plex, got %+v", l)
	}
}

func TestShowSceneChecksNamesBeforeRunningAnything(t *testing.T) {
	h := newTV(t)
	h.scene("evening", "app Netflix\nshow unknown_show\n")
	r := h.Home.Rimokon("evening")
	if r.Code == 0 || !strings.Contains(r.Err, "no such saved show") || len(h.state().Launches) != 0 {
		t.Fatalf("missing reference was not caught before opening Netflix: %+v", r)
	}
	h.input("https://watch.plex.tv/movie/example\n").Rimokon("shows", "add", "example").Want(0, "saved example\n", "")
	h.scene("family", "show example\n")
	h.Home.Rimokon("family").Want(0, "> rimokon show example\nOpening Plex. Choose the title there. Rimokon doesn't know a way yet to open it directly on this TV.\n", "")
}

func TestShowUsesTheAppsStartupVolume(t *testing.T) {
	h := newTV(t)
	h.appendConfig(tvCaps + "\napp_startup={netflix=20}")
	h.sim.Set(to{"volume": 10})
	h.input("https://www.netflix.com/title/814111000001\n").Rimokon("shows", "add", "movie", "--kind", "movie").Want(0, "saved movie\n", "")
	h.Rimokon("show", "movie").Want(0, "Asked Netflix to open it.\n", "")
	h.wantVolume(20, false)
}

func TestShowButtonsContainOnlyTheSavedNameServiceAndAppFallback(t *testing.T) {
	h := newTV(t)
	h.input("https://www.netflix.com/title/814111000001?trackId=private\n").Rimokon("shows", "add", "family", "--kind", "movie").Want(0, "saved family\n", "")
	h.input("https://watch.plex.tv/show/never_export_this_slug\n").Rimokon("shows", "add", "news").Want(0, "saved news\n", "")
	for _, args := range [][]string{{"apps", "--json"}, {"status", "--json", "--remote-controls"}} {
		r := h.Rimokon(args...)
		var page struct {
			Shows []map[string]any `json:"shows"`
		}
		if r.Code != 0 || json.Unmarshal([]byte(r.Out), &page) != nil || !reflect.DeepEqual(page.Shows, []map[string]any{{"name": "family", "service": "Netflix", "app_only": false}, {"name": "news", "service": "Plex", "app_only": true}}) || strings.Contains(r.Out, "814111000001") || strings.Contains(r.Out, "never_export_this_slug") || strings.Contains(r.Out, "private") {
			t.Errorf("wrong show buttons for %v: %+v", args, page.Shows)
		}
	}
}

// A title is asked of its app without looking whether the TV has the app.
func TestShowNamesTheAppThatTheTVDoesNotHave(t *testing.T) {
	h := newTV(t)
	h.appendConfig(twoFilms + "\n[show.news]\nservice='Plex'\nid='show/the-news'")
	h.sim.Set(to{"removed": "netflix"})
	h.Rimokon("show", "first").WantMatch(1, "", `\w+: show failed: the TV couldn't open Netflix \("netflix" was not found OR Unsupported Application Type\); check that the app is installed\n`)
	h.sim.Set(to{"removed": "cdp-30"})
	h.Rimokon("show", "news").Want(1, "", "rimokon: this TV didn't list Plex\n")
	if l := h.state().Launches; len(l) != 0 {
		t.Errorf("something else opened: %+v", l)
	}
}

// A playlist names no clip, and nobody has seen a TV open one. Only the app is asked for.
func TestShowOfAPlaylistOpensYouTubeAlone(t *testing.T) {
	h := newTV(t)
	h.input("https://www.youtube.com/playlist?list=PLrAXtmErZgOeiKm4sgNOknGvNjby9efdf&si=marker\n").Rimokon("shows", "add", "songs").Want(0, "saved songs\n", "")
	h.Rimokon("show", "songs").Want(0, "Opening YouTube. Choose the title there. Rimokon doesn't know a way yet to open it directly on this TV.\n", "")
	if l := h.state().Launches; len(l) != 1 || l[0].ID != "youtube.leanback.v4" || l[0].ContentID != "" || len(l[0].Params) != 0 {
		t.Errorf("expected just YouTube, got %+v", l)
	}
}
