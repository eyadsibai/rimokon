//go:build linux || darwin

package samsung

import (
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

func TestShowNoGuessedSamsungTags(t *testing.T) {
	h := newTV(t)
	h.input("https://www.netflix.com/title/814111000001\n").Rimokon("shows", "add", "family", "--kind", "series").Want(0, "saved family\n", "")
	h.Rimokon("show", "family").Want(0, "Opening Netflix. Choose the title there. Rimokon doesn't know a way yet to open it directly on this TV.\n", "")
	got := h.state().Launches
	if len(got) != 1 || got[0].MetaTag != "" || got[0].AppID != "3201907018807" || got[0].ActionType == "DEEP_LINK" {
		t.Fatalf("Netflix didn't get one plain launch: %v", got)
	}
}
func TestShowYouTubeButtonOnSamsung(t *testing.T) {
	h := newTV(t)
	h.input("https://youtu.be/"+video+"?si=marker\n").Rimokon("shows", "add", "music").Want(0, "saved music\n", "")
	h.Rimokon("show", "music").Want(0, "Asked YouTube to open it.\n", "")
	h.wantLaunches(playsVideo)
}

func TestShowCanOpenAnExactlyListedServiceWithoutGuessingTheAppID(t *testing.T) {
	h := newTV(t)
	h.input("https://shahid.mbc.net/en/movies/name/movie-122?key=marker\n").Rimokon("shows", "add", "night").Want(0, "saved night\n", "")
	h.sim.Set(to{"apps": [][]any{{"other.test", "Shahid Extras", 2}, {"tv.player", "Shahid", 2}}})
	h.Rimokon("show", "night").Want(0, "Opening Shahid. Choose the title there. Rimokon doesn't know a way yet to open it directly on this TV.\n", "")
	h.wantLaunches(overREST("tv.player"))
	h.sim.Set(to{"clear": true, "apps": [][]any{{"other.test", "Shahid Extras", 2}}})
	if h.Rimokon("show", "night").Code == 0 {
		t.Fatal("accepted a partial service name")
	}
	h.wantLaunches()
}

// Many of these TVs never say which apps they have. Then nobody knows where Shahid is, and its button says so.
func TestShowSaysWhichAppCannotBeFoundWithoutAList(t *testing.T) {
	h := newTV(t)
	h.sim.Set(unlisted)
	h.input("https://shahid.mbc.net/en/movies/name/movie-122\n").Rimokon("shows", "add", "night").Want(0, "saved night\n", "")
	h.Rimokon("show", "night").Want(2, "", "rimokon: this TV can't list its apps, so Rimokon can't find Shahid on it; open it with the TV's own remote\n")
	h.wantLaunches()
}

// A playlist names no clip, and nobody has seen a TV open one. Only the app is asked for.
func TestShowOfAPlaylistOpensYouTubeAlone(t *testing.T) {
	h := newTV(t)
	h.input("https://www.youtube.com/playlist?list=PLrAXtmErZgOeiKm4sgNOknGvNjby9efdf&si=marker\n").Rimokon("shows", "add", "songs").Want(0, "saved songs\n", "")
	h.Rimokon("show", "songs").Want(0, "Opening YouTube. Choose the title there. Rimokon doesn't know a way yet to open it directly on this TV.\n", "")
	h.wantLaunches(overREST("111299001912"))
}

// The same show opens its own service, whichever that is, and nothing else.
func TestShowOpensEachServicesOwnApp(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"apps": [][]any{{"111299001912", "YouTube", 2}, {"3201907018807", "Netflix", 2}, {"3201910019365", "Prime Video", 2}, {"3201512006963", "Plex", 2}, {"3202204027038", "Disney+", 2}, {"tv.player", "Shahid", 2}}})
	var want []samsung.Launch
	for _, c := range []struct{ name, link, service, id string }{
		{"disney", "https://www.disneyplus.com/browse/entity-8e06a8b7-d667-4e31-939d-f40a6dd78a88", "Disney+", "3202204027038"},
		{"plex", "https://watch.plex.tv/show/a-show/season/2", "Plex", "3201512006963"},
		{"prime", "https://app.primevideo.com/detail?gti=amzn1.dv.gti.1f1322dd-9340-4847-81b9-cb81fb6b5cf0", "Prime Video", "3201910019365"},
		{"netflix", "https://www.netflix.com/browse?jbv=814111000001", "Netflix", "3201907018807"},
		{"shahid", "https://shahid.mbc.net/ar/player/movies/x/id-49924394247189", "Shahid", "tv.player"},
	} {
		h.input(c.link+"\n").Rimokon("shows", "add", c.name).Want(0, "saved "+c.name+"\n", "")
		h.Rimokon("show", c.name).Want(0, "Opening "+c.service+". Choose the title there. Rimokon doesn't know a way yet to open it directly on this TV.\n", "")
		want = append(want, overREST(c.id))
	}
	h.wantLaunches(want...)
}
