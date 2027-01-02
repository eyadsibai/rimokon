//go:build linux || darwin

package roku

import (
	"regexp"
	"strings"
	"testing"
)

func TestShowUsesOnlyTheDeclaredRokuType(t *testing.T) {
	h := newTV(t)
	const movie = "8e06a8b7-d667-4e31-939d-f40a6dd78a88"
	h.set(map[string]any{"apps": []map[string]string{{"id": "12", "name": "Netflix"}, {"id": "291097", "name": "Disney Plus"}}})
	for _, tc := range []struct{ label, service, id, kind, link string }{
		{"family", "12", "81411100", "series", "https://www.netflix.com/title/81411100"},
		{"film", "291097", movie, "movie", "https://www.disneyplus.com/video/" + movie},
		{"episode", "12", "80017467", "episode", "https://www.netflix.com/watch/80017467"},
	} {
		h.Input(tc.link+"?account=marker\n").Run("rimokon", "shows", "add", tc.label, "--kind", tc.kind).Want(0, "saved "+tc.label+"\n", "")
		h.Run("rimokon", "show", tc.label).WantMatch(0, "Asked .* to open it.\n", "")
		sent := h.sim.State().Launches
		if len(sent) == 0 {
			t.Fatal("not sent")
		}
		a := sent[len(sent)-1]
		if a.ID != tc.service || len(a.Params) != 2 || a.Params.Get("mediaType") != tc.kind || a.Params.Get("contentId") != tc.id {
			t.Fatalf("unexpected launch: %v", a)
		}
	}
}

func TestShowWithoutAKindDoesNotGuessOnRoku(t *testing.T) {
	h := newTV(t)
	h.set(map[string]any{"apps": []map[string]string{{"id": "12", "name": "Netflix"}}})
	h.Input("https://www.netflix.com/title/814111000001\n").Run("rimokon", "shows", "add", "film").Want(0, "saved film\n", "")
	h.Run("rimokon", "show", "film").Want(0, "Opening Netflix. Choose the title there. If it's a movie, series or episode, remove the button and save it again with --kind movie, series or episode, and Rimokon asks this TV for it.\n", "")
	if sent := h.sim.State().Launches; len(sent) != 1 || sent[0].ID != "12" || len(sent[0].Params) != 0 {
		t.Fatalf("guessing the title type: %v", sent)
	}
}

// A playlist names no clip, and nobody has seen a TV open one. Only the app is asked for.
func TestShowOfAPlaylistOpensYouTubeAlone(t *testing.T) {
	h := newTV(t)
	h.set(map[string]any{"apps": []map[string]string{{"id": "837", "name": "YouTube"}}})
	h.Input("https://www.youtube.com/playlist?list=PLrAXtmErZgOeiKm4sgNOknGvNjby9efdf&si=marker\n").Run("rimokon", "shows", "add", "songs").Want(0, "saved songs\n", "")
	h.Run("rimokon", "show", "songs").Want(0, "Opening YouTube. Choose the title there. Rimokon doesn't know a way yet to open it directly on this TV.\n", "")
	if sent := h.sim.State().Launches; len(sent) != 1 || sent[0].ID != "837" || len(sent[0].Params) != 0 {
		t.Errorf("expected just YouTube, got %v", sent)
	}
}

// A title is asked of its channel without looking whether the Roku has it. It answers 404 then.
func TestShowNamesTheChannelThatTheRokuDoesNotHave(t *testing.T) {
	h := newTV(t)
	h.set(map[string]any{"apps": []map[string]string{{"id": "4242", "name": "Netflix Extras"}}})
	for _, c := range []struct{ name, link, kind, says string }{
		{"film", "https://www.netflix.com/title/814111000001", "movie", "the TV doesn't have Netflix"},
		{"family", "https://www.netflix.com/title/814111000001", "", "this TV didn't list Netflix"},
		{"clip", "https://youtu.be/dQw4w9WgXcQ", "", "the TV doesn't have YouTube"},
		{"news", "https://watch.plex.tv/show/the-news", "", "the TV doesn't have Plex"},
	} {
		args := []string{"shows", "add", c.name}
		if c.kind != "" {
			args = append(args, "--kind", c.kind)
		}
		h.Input(c.link+"\n").Run("rimokon", args...).Want(0, "saved "+c.name+"\n", "")
		h.Run("rimokon", "show", c.name).Want(1, "", "rimokon: "+c.says+"\n")
	}
	if sent := h.sim.State().Launches; len(sent) != 0 {
		t.Errorf("something else opened: %v", sent)
	}
}

// Every show says what was asked for, a clip too: its sender has nothing to say by itself.
func TestShowOfAClipSaysThatItWasAskedFor(t *testing.T) {
	h := newTV(t)
	h.Input("https://youtu.be/dQw4w9WgXcQ\n").Run("rimokon", "shows", "add", "clip").Want(0, "saved clip\n", "")
	h.Run("rimokon", "show", "clip").Want(0, "Asked YouTube to open it.\n", "")
	if sent := h.sim.State().Launches; len(sent) != 1 || sent[0].ID != "837" || sent[0].Params.Get("contentId") != "dQw4w9WgXcQ" {
		t.Errorf("sent %v", sent)
	}
}

// Roku's own names for the channels differ from the services': "Disney Plus", "Plex - Free Movies & TV".
func TestShowOpensEachServicesOwnChannel(t *testing.T) {
	h := newTV(t)
	for _, c := range []struct{ name, link, service, id string }{
		{"disney", "https://www.disneyplus.com/browse/entity-8e06a8b7-d667-4e31-939d-f40a6dd78a88", "Disney+", "291097"},
		{"plex", "https://watch.plex.tv/movie/a-film", "Plex", "13535"},
		{"prime", "https://app.primevideo.com/detail?gti=amzn1.dv.gti.1f1322dd-9340-4847-81b9-cb81fb6b5cf0", "Prime Video", "13"},
		{"netflix", "https://www.netflix.com/title/814111000001", "Netflix", "12"},
		{"songs", "https://www.youtube.com/playlist?list=PLrAXtmErZgOeiKm4sgNOknGvNjby9efdf", "YouTube", "837"},
	} {
		h.Input(c.link+"\n").Run("rimokon", "shows", "add", c.name).Want(0, "saved "+c.name+"\n", "")
		h.Run("rimokon", "show", c.name).WantMatch(0, "Opening "+regexp.QuoteMeta(c.service)+`\. Choose the title there\. .*\n`, "")
		sent := h.sim.State().Launches
		if len(sent) == 0 || sent[len(sent)-1].ID != c.id || len(sent[len(sent)-1].Params) != 0 {
			t.Errorf("%s: %v", c.name, sent)
		}
	}
}

func TestAppFindsAServiceWhateverRokuCallsItsChannel(t *testing.T) {
	h := newTV(t)
	for _, words := range []string{"Disney+", "disney plus", "Prime", "291097"} {
		h.Run("rimokon", "app", words).WantMatch(0, "launched (Disney Plus|Prime Video)\n", "")
	}
	var ids []string
	for _, l := range h.sim.State().Launches {
		ids = append(ids, l.ID)
	}
	if got := strings.Join(ids, " "); got != "291097 291097 13 291097" {
		t.Errorf("channels %q", got)
	}
	// Another channel's name can begin with the same word
	h.set(map[string]any{"apps": []map[string]string{{"id": "4343", "name": "Plex Radio"}, {"id": "13535", "name": "Plex - Free Movies & TV"}}})
	h.Run("rimokon", "app", "Plex").Want(0, "launched Plex - Free Movies & TV\n", "")
	// Without it on the Roku, nothing else opens
	h.set(map[string]any{"apps": []map[string]string{{"id": "4242", "name": "Plus Disney"}}})
	if r := h.Run("rimokon", "app", "Disney+"); r.Code == 0 || len(h.sim.State().Launches) != 5 {
		t.Errorf("exit %d, %q; %v", r.Code, r.Out, h.sim.State().Launches)
	}
}

// Rimokon knows no channel ID of these. It goes by their other names, and doesn't say that the Roku lacks one
// when it only didn't find the name.
func TestAppFindsAChannelWithoutAKnownIDByItsOtherNames(t *testing.T) {
	h := newTV(t)
	h.set(map[string]any{"apps": []map[string]string{{"id": "61322", "name": "Max"}, {"id": "31440", "name": "Paramount+"}, {"id": "4242", "name": "shahid"}}})
	for words, says := range map[string]string{"HBO Max": "Max", "paramount plus": "Paramount+", "MBC Shahid": "shahid"} {
		h.Run("rimokon", "app", words).Want(0, "launched "+says+"\n", "")
	}
	opened := len(h.sim.State().Launches)
	h.Run("rimokon", "app", "OSN").Want(1, "", "rimokon: no app matching the requested name or ID; see: rimokon tv apps\n")
	if opened != 3 || len(h.sim.State().Launches) != opened {
		t.Errorf("sent %v", h.sim.State().Launches)
	}
}
