//go:build linux || darwin

package androidtv

import (
	"encoding/json"
	"os"
	"testing"
)

func TestShowRemoteLinkIsRebuilt(t *testing.T) {
	h := newTV(t)
	h.input("https://www.netflix.com/title/81411100?source=evil&token=private#profile\n").Rimokon("shows", "add", "family", "--kind", "series").Want(0, "saved family\n", "")
	h.Rimokon("show", "family").Want(0, "Asked Netflix to open it.\n", "")
	h.wantLaunches("https://www.netflix.com/title/81411100?source=30")
}
func TestShowADBTargetsOnlyTheTVPackage(t *testing.T) {
	h := newTV(t)
	h.withADB(nil)
	h.input("https://youtu.be/dQw4w9WgXcQ?si=marker\n").Rimokon("shows", "add", "music").Want(0, "saved music\n", "")
	h.Rimokon("show", "music").Want(0, "Asked YouTube to open it.\n", "")
	h.wantLaunches()
	h.wantADB(append(h.connectCalls(), h.shell("sh"))...)
	lines := h.adbLines("script")
	var sent []string
	if len(lines) != 1 {
		t.Fatalf("expected one private ADB script, got %d", len(lines))
	}
	must(t, json.Unmarshal([]byte(lines[0]), &sent))
	if len(sent) != 1 || sent[0] != "am start -a android.intent.action.VIEW -d 'https://www.youtube.com/watch?v=dQw4w9WgXcQ' -p com.google.android.youtube.tv </dev/null; exit $?\n" {
		t.Fatalf("wrong targeted request: %q", sent)
	}
}

const songs = "https://www.youtube.com/playlist?list=PLrAXtmErZgOeiKm4sgNOknGvNjby9efdf&si=marker\n"

// A playlist names no clip, and nobody has seen a TV open one. Only the app is asked for.
func TestShowOfAPlaylistOpensYouTubeAlone(t *testing.T) {
	h := newTV(t)
	h.Rimokon("app", "YouTube").Want(0, "", "")
	app := h.state().Launches
	h.input(songs).Rimokon("shows", "add", "songs").Want(0, "saved songs\n", "")
	h.Rimokon("show", "songs").Want(0, "Opening YouTube. Choose the title there. Rimokon doesn't know a way yet to open it directly on this TV.\n", "")
	if len(app) != 1 {
		t.Fatalf("the app's own launch: %q", app)
	}
	h.wantLaunches(app[0], app[0])
}

// The same show opens its own service, whichever that is, and nothing else. None of them gets a link.
func TestShowOpensEachServicesOwnApp(t *testing.T) {
	h := newTV(t)
	var want []string
	for _, c := range []struct{ name, link, service, app string }{
		{"disney", "https://www.disneyplus.com/browse/entity-8e06a8b7-d667-4e31-939d-f40a6dd78a88", "Disney+", "com.disney.disneyplus"},
		{"plex", "https://watch.plex.tv/show/a-show/season/2", "Plex", "com.plexapp.android"},
		{"prime", "https://app.primevideo.com/detail?gti=amzn1.dv.gti.1f1322dd-9340-4847-81b9-cb81fb6b5cf0", "Prime Video", "com.amazon.amazonvideo.livingroom"},
		{"shahid", "https://shahid.mbc.net/ar/player/movies/x/id-49924394247189", "Shahid", "net.mbc.shahidTV"},
	} {
		h.input(c.link+"\n").Rimokon("shows", "add", c.name).Want(0, "saved "+c.name+"\n", "")
		h.Rimokon("show", c.name).Want(0, "Opening "+c.service+". Choose the title there. Rimokon doesn't know a way yet to open it directly on this TV.\n", "")
		want = append(want, "market://launch?id="+c.app)
	}
	h.wantLaunches(want...)
}

// The launcher palette opens a saved show as its button does, and the TV's own port is kept. An Android TV
// gives no list of its apps to go by. One that isn't paired with this computer isn't asked to be.
func TestShowFromThePalette(t *testing.T) {
	h := newTV(t)
	h.input("https://www.netflix.com/title/814111000001\n").Rimokon("shows", "add", "family").Want(0, "saved family\n", "")
	h.input("https://watch.plex.tv/show/the-news\n").Rimokon("shows", "add", "news").Want(0, "saved news\n", "")
	var rows []struct{ ID, Kind, Name, State string }
	must(t, json.Unmarshal([]byte(h.Run("rimokon", "palette", "--json").Out), &rows))
	ids := map[string]string{}
	for _, row := range rows {
		if row.Kind == "show" && row.State == "unknown" {
			ids[row.Name] = row.ID
		}
	}
	h.Run("rimokon", "palette", "--run", ids["family"]).Want(0, "", "")
	h.Run("rimokon", "palette", "--run", ids["news"]).Want(0, "", "")
	h.wantLaunches("https://www.netflix.com/title/814111000001?source=30", "market://launch?id=com.plexapp.android")
	h.sim.Set(to{"clear": true})
	must(t, os.RemoveAll(h.Path(keys)))
	for _, name := range []string{"family", "news"} {
		h.Run("rimokon", "palette", "--run", ids[name]).Want(1, "", "rimokon: couldn't run that action; check the selected devices and try again\n")
	}
	h.wantLaunches()
}
