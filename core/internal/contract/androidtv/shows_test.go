//go:build linux || darwin

package androidtv

import (
	"encoding/json"
	"testing"
)

func TestShowRemoteLinkIsRebuilt(t *testing.T) {
	h := newTV(t)
	h.input("https://www.netflix.com/title/81411100?source=evil&token=private#profile\n").Beam("shows", "add", "family", "--kind", "series").Want(0, "saved family\n", "")
	h.Beam("show", "family").Want(0, "Asked Netflix to open it.\n", "")
	h.wantLaunches("https://www.netflix.com/title/81411100?source=30")
}
func TestShowADBTargetsOnlyTheTVPackage(t *testing.T) {
	h := newTV(t)
	h.withADB(nil)
	h.input("https://youtu.be/dQw4w9WgXcQ?si=marker\n").Beam("shows", "add", "music").Want(0, "saved music\n", "")
	h.Beam("show", "music").Want(0, "Asked YouTube to open it.\n", "")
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
	h.Beam("app", "YouTube").Want(0, "", "")
	app := h.state().Launches
	h.input(songs).Beam("shows", "add", "songs").Want(0, "saved songs\n", "")
	h.Beam("show", "songs").Want(0, "Opening YouTube. Choose the title there. Rimokon doesn't know a way yet to open it directly on this TV.\n", "")
	if len(app) != 1 {
		t.Fatalf("the app's own launch: %q", app)
	}
	h.wantLaunches(app[0], app[0])
}
