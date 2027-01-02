//go:build linux || darwin

package lg

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

const (
	showFilm = "[show.old_film]\nservice='Netflix'\nid='movie:814111000001'\n"
	showNews = "[show.news]\nservice='Plex'\nid='show/never-export-this'\n"
	showClip = "[show.clip]\nservice='YouTube'\nid='dQw4w9WgXcQ'\n"
	showGone = "[show.arabic]\nservice='Shahid'\nid='series-49924394247189'\n" // the simulated LG hasn't got Shahid
)

func (h *home) paletteConfig(tables ...string) {
	h.t.Helper()
	h.ConfigTOML("apps=['YouTube','Netflix']\n" + tvSettings("living", "lg", h.host) + strings.Join(tables, ""))
}

// The palette has the same shows as the buttons, in the same order, after the TV's apps. It says what a button
// says, and keeps the title to itself.
func TestPaletteHasTheSavedShowsOfTheButtons(t *testing.T) {
	h := newTV(t)
	h.paletteConfig(showFilm, showGone, showNews, showClip)
	var buttons struct {
		Apps []struct {
			Label     string
			Available bool
		}
		Shows []struct {
			Name, Service string
			AppOnly       bool `json:"app_only"`
		}
	}
	must(t, json.Unmarshal([]byte(h.Run("rimokon", "apps", "--refresh", "--json").Out), &buttons))
	want := []string{"room living"}
	for _, a := range buttons.Apps {
		if a.Available {
			want = append(want, "app "+a.Label)
		}
	}
	before := h.state().Registrations
	rows := paletteRows(t, h.Home)
	for _, s := range buttons.Shows {
		want = append(want, "show "+s.Name)
		if row := pickRow(t, rows, "show", s.Name, "living"); row.Service != s.Service || row.AppOnly != s.AppOnly || row.State != "cached" || row.Confirm || strings.Join(row.Capabilities, ",") != "show" {
			t.Errorf("the button is %+v, the palette's row %+v", s, row)
		}
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.Kind+" "+r.Name)
	}
	if !slices.Equal(got, want) || len(buttons.Shows) != 3 {
		t.Errorf("rows %q, want %q", got, want)
	}
	if out := h.Run("rimokon", "palette", "--json").Out; strings.Contains(out, "814111000001") || strings.Contains(out, "never-export") || strings.Contains(out, "dQw4w9WgXcQ") {
		t.Errorf("a title is in %s", out)
	}
	if h.state().Registrations != before || len(h.state().Launches) != 0 {
		t.Error("opening the palette asked the TV something")
	}
}

func TestPaletteOpensASavedShow(t *testing.T) {
	h := newTV(t)
	h.paletteConfig(showFilm, showNews)
	rows := paletteRows(t, h.Home)
	film, news := pickRow(t, rows, "show", "old_film", "living"), pickRow(t, rows, "show", "news", "living")
	if film.State != "unknown" { // nobody has asked the TV for its apps
		t.Errorf("state %q", film.State)
	}
	h.with("RIMOKON_LG_HOST="+nowhere).Run("rimokon", "palette", "--run", film.ID).Want(0, "", "")
	h.Run("rimokon", "palette", "--run", news.ID).Want(0, "", "")
	sent := h.state().Launches
	if len(sent) != 2 || sent[0].ID != "netflix" || !strings.Contains(sent[0].ContentID, "%2F814111000001&") || sent[1].ID != "cdp-30" || len(sent[1].Params) != 0 {
		t.Fatalf("opened %+v", sent)
	}
	// Another title under that name, or none, isn't what was chosen
	for what, tables := range map[string][]string{
		"another film":     {strings.Replace(showFilm, "1000001", "1000002", 1), showNews},
		"another kind":     {strings.Replace(showFilm, "movie:", "series:", 1), showNews},
		"another service":  {"[show.old_film]\nservice='Plex'\nid='movie/old-film'\n", showNews},
		"a removed button": {showNews},
	} {
		h.paletteConfig(tables...)
		if r := h.Run("rimokon", "palette", "--run", film.ID); r.Code != 1 || !strings.Contains(r.Err, "the selection changed") {
			t.Errorf("%s: exit %d, %q", what, r.Code, r.Err)
		}
	}
	if sent := h.state().Launches; len(sent) != 2 {
		t.Errorf("something else opened: %+v", sent[2:])
	}
}

func TestPaletteOpensAShowOnTheTVItNames(t *testing.T) {
	h := newTwoTVs(t)
	h.appendConfig(showFilm)
	rows := paletteRows(t, h.Home)
	for i, room := range []string{"bedroom", "living"} {
		h.Run("rimokon", "palette", "--run", pickRow(t, rows, "show", "old_film", room).ID).Want(0, "", "")
		if here, there := h.state().Launches, stateOf(t, h.sim2).Launches; len(there) != 1 || there[0].ID != "netflix" || len(here) != i {
			t.Errorf("after the %s: living %+v, bedroom %+v", room, here, there)
		}
	}
}

// A scene with a saved show in it is offered as any other, for each TV that it can run on.
func TestPaletteRunsASceneWithASavedShow(t *testing.T) {
	h := newTV(t)
	h.paletteConfig(showFilm, showNews)
	h.scene("evening", "vol 9\nshow old_film\n")
	h.scene("lost", "vol 9\nshow nothing_saved\n")
	rows := paletteRows(t, h.Home)
	if slices.ContainsFunc(rows, func(r paletteRow) bool { return r.Name == "lost" }) {
		t.Error("a scene with a show that isn't saved is offered")
	}
	scene := pickRow(t, rows, "scene", "evening", "living")
	h.paletteConfig(strings.Replace(showFilm, "1000001", "1000002", 1), showNews)
	if r := h.Run("rimokon", "palette", "--run", scene.ID); r.Code != 1 || h.state().Volume != 12 {
		t.Errorf("another title under the name: exit %d, volume %d", r.Code, h.state().Volume)
	}
	h.paletteConfig(showFilm, showNews)
	h.Run("rimokon", "palette", "--run", scene.ID).Want(0, "", "")
	if s := h.state(); s.Volume != 9 || len(s.Launches) != 1 || s.Launches[0].ID != "netflix" {
		t.Errorf("volume %d, opened %+v", s.Volume, s.Launches)
	}
	// A timer still has nothing to do with shows
	if r := h.Run("rimokon", "schedule", "add", "daily", "20:00", "-t", "living", "evening"); r.Code == 0 {
		t.Error("a schedule took a show")
	}
}

// An app that the palette opens starts with its own volume, as from its button, and so does a saved show.
func TestPaletteUsesTheAppsStartupVolume(t *testing.T) {
	h := newTV(t)
	h.paletteConfig(showFilm, tvCaps+"\napp_startup={netflix=20}\n")
	for _, c := range []struct{ kind, name string }{{"show", "old_film"}, {"app", "Netflix"}} {
		h.sim.Set(to{"volume": 10})
		row := pickRow(t, paletteRows(t, h.Home), c.kind, c.name, "living")
		h.Run("rimokon", "palette", "--run", row.ID).Want(0, "", "")
		if got := h.state().Volume; got != 20 {
			t.Errorf("%s: volume %d", c.kind, got)
		}
	}
	// Where it can't be set, each opens with the volume as it was, and a line says so (#789)
	h.sim.Set(to{"clear": true, "volume": 10, "errors": to{"ssap://audio/setVolume": "500 no"}})
	for i, c := range []struct{ kind, name string }{{"show", "old_film"}, {"app", "Netflix"}} {
		row := pickRow(t, paletteRows(t, h.Home), c.kind, c.name, "living")
		h.Run("rimokon", "palette", "--run", row.ID).
			WantMatch(0, "^$", `rimokon: warning: opened Netflix, but couldn't set its startup volume \(20\): .*500 no.*\n`)
		if s := h.state(); len(s.Launches) != i+1 || s.Volume != 10 {
			t.Errorf("%s: opened %+v, volume %d", c.kind, s.Launches, s.Volume)
		}
	}
	// Above the limit of right now the app stays closed
	h.paletteConfig(strings.ReplaceAll(tvCaps, "max=25", "max=15") + "\napp_startup={netflix=20}\n")
	h.Run("rimokon", "palette", "--run", pickRow(t, paletteRows(t, h.Home), "app", "Netflix", "living").ID).
		Want(1, "", "rimokon: couldn't run that action; check the selected devices and try again\n")
	if s := h.state(); len(s.Launches) != 2 {
		t.Errorf("opened %+v", s.Launches)
	}
}

// What goes wrong is said in the palette's own words, without an address.
func TestPaletteSaysThatAShowDidNotOpen(t *testing.T) {
	h := newTV(t)
	h.paletteConfig(showFilm, showNews)
	rows := paletteRows(t, h.Home)
	const didnt = "rimokon: couldn't run that action; check the selected devices and try again\n"
	h.sim.Set(to{"errors": to{"ssap://system.launcher/launch": "500 no such app"}})
	for _, name := range []string{"old_film", "news"} {
		h.Run("rimokon", "palette", "--run", pickRow(t, rows, "show", name, "living").ID).Want(1, "", didnt)
	}
	h.sim.Set(to{"errors": to{}, "power": "off"})
	for _, name := range []string{"old_film", "news"} {
		h.Run("rimokon", "palette", "--run", pickRow(t, rows, "show", name, "living").ID).Want(1, "", didnt)
	}
	if sent := h.state().Launches; len(sent) != 0 {
		t.Errorf("opened %+v", sent)
	}
}
