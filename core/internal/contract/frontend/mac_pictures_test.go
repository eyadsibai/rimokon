//go:build linux || darwin

package frontend

import (
	"encoding/json"
	"image/jpeg"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// macPictures is a home with the stand-in rimokon that's behind the Mac app's CI pictures. screenshots.sh tells it
// what's going on by files in the folder SHOTS.
func macPictures(t *testing.T, going map[string]string) *contract.Home {
	t.Helper()
	h := contract.New(t)
	h.File("bin/stand-in", read(t, "macos", "ci-stub", "rimokon"), 0o755)
	folder(t, h.Path("shots"))
	for name, word := range going {
		h.File("shots/"+name, word, 0o600)
	}
	return h.With("SHOTS=" + h.Path("shots"))
}

func folder(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
}

type macStatus struct {
	TV struct {
		ID, Endpoint string
		AppName      string  `json:"app_name"`
		WakeTarget   *string `json:"wake_target"`
		Schedule     struct{ At, Command string }
	}
	TVs        []any
	Contextual struct {
		Mode, Target string
		Controls     []any
	}
	Speaker struct {
		ID       string
		KindName string `json:"kind_name"`
		CanGroup bool   `json:"can_group"`
	}
	Speakers []struct {
		ID      string
		CanCast bool `json:"can_cast"`
	}
	Scenes []struct{ Name string }
}

func standInStatus(t *testing.T, h *contract.Home) (status macStatus) {
	t.Helper()
	if r := h.Run("stand-in", "status", "--json", "--target"); r.Code != 0 || json.Unmarshal([]byte(r.Out), &status) != nil {
		t.Fatalf("status: exit %d: %q", r.Code, r.Out)
	}
	return status
}

// When the stand-in doesn't answer what the app asks, the pictures still come out, of an app that's looking for its TV.
func TestMacPicturesStandIn(t *testing.T) {
	h := macPictures(t, map[string]string{"cast": "none"})
	status := standInStatus(t, h)
	if status.TV.Endpoint == "" || status.TV.WakeTarget == nil {
		t.Error("the app's remote won't connect without the TV's endpoint and wake_target")
	}
	if status.TV.Schedule.Command == "" || !strings.HasSuffix(status.TV.Schedule.At, ":00Z") {
		t.Errorf("nothing is coming up: %+v", status.TV.Schedule)
	}
	if c := status.Contextual; status.TV.AppName != "Netflix" || c.Mode != "basic" || c.Target != status.TV.ID || len(c.Controls) != 0 {
		t.Errorf("%s has the remote's keys %+v", status.TV.AppName, c)
	}
	// The current speaker is one of the speakers, or it isn't in the app's choice of devices. The Cast window offers a Sonos
	if len(status.Speakers) != 1 || status.Speakers[0].ID != status.Speaker.ID || !status.Speakers[0].CanCast || status.Speaker.KindName == "" {
		t.Errorf("the speaker is %+v, of %+v", status.Speaker, status.Speakers)
	}
	// The button of a scene with a command's name runs the command
	folder(t, h.Path("config/rimokon/scenes"))
	for _, scene := range status.Scenes {
		h.File("config/rimokon/scenes/"+scene.Name, "tv off\n", 0o600)
	}
	if r := h.Rimokon("scenes"); len(status.Scenes) == 0 || r.Code != 0 || r.Err != "" {
		t.Errorf("the scenes %+v: %s", status.Scenes, r.Err)
	}
	r := h.Run("stand-in", "-t", "="+status.TV.ID, "tv", "pipe", "--target")
	if !strings.Contains(r.Out, `"ready":true`) || !strings.Contains(r.Out, `"endpoint":"`+status.TV.Endpoint+`"`) {
		t.Errorf("the pipe says %q", r.Out)
	}
}

func TestMacPicturesOfWhatsOn(t *testing.T) {
	for on, want := range map[string]struct{ app, mode, action string }{
		"youtube": {"YouTube", "youtube", "search_youtube"},
		"input":   {"HDMI 2", "hdmi", "inputs"},
	} {
		// What was chosen last is in front, also of a film that's cast
		for _, cast := range []string{"none", "elsewhere", ""} {
			status := standInStatus(t, macPictures(t, map[string]string{"on": on, "cast": cast}))
			controls, err := json.Marshal(status.Contextual.Controls)
			if err != nil || status.TV.AppName != want.app || status.Contextual.Mode != want.mode || !strings.Contains(string(controls), want.action) {
				t.Errorf("with %s on the TV: %s, %s, %s", on, status.TV.AppName, status.Contextual.Mode, controls)
			}
		}
	}
}

// What's cast is one of the library's films, each of which has its picture beside the stand-in.
func TestMacPicturesOfFilms(t *testing.T) {
	h := macPictures(t, nil)
	var videos []struct{ Path, Name, Thumb string }
	if r := h.Run("stand-in", "cast", "videos"); json.Unmarshal([]byte(r.Out), &videos) != nil || len(videos) < 4 {
		t.Fatalf("the caster has no videos to show: %q", r.Out)
	}
	names := map[string]string{} // by the films' paths
	for _, v := range videos {
		names[v.Path] = v.Name
		f, err := os.Open(contract.Repo("macos", "ci-stub", "films", filepath.Base(v.Thumb)))
		if err != nil {
			t.Error(err)
			continue
		}
		if size, err := jpeg.DecodeConfig(f); err != nil || size.Width != 320 || size.Height != 180 {
			t.Errorf("%s: %dx%d, %v", v.Thumb, size.Width, size.Height, err)
		}
		f.Close()
		if filepath.Dir(v.Thumb) != h.Path("shots") {
			t.Errorf("the picture of %s is sought at %s", v.Name, v.Thumb)
		}
	}
	// As the caster says it: a file by its own name, and the TV's media player in front
	watch := h.Program("stand-in", "cast", "watch")
	h.Until("the caster's first line", func() bool { return strings.Contains(watch.Out(), "\n") })
	var cast struct {
		State, Title, Src, TV string
		Queue                 []struct{ Title, Src string }
	}
	line, _, _ := strings.Cut(watch.Out(), "\n")
	if json.Unmarshal([]byte(line), &cast) != nil || cast.State != "playing" || cast.Title == "" || names[cast.Src] != cast.Title || len(cast.Queue) != 3 {
		t.Errorf("what's cast: %q", line)
	}
	for _, next := range cast.Queue {
		if next.Title == "" || names[next.Src] != next.Title {
			t.Errorf("%+v isn't in the library", next)
		}
	}
	if status := standInStatus(t, h); cast.TV != status.TV.ID || status.TV.AppName != "Media player" {
		t.Errorf("%s has the film, and %s shows %s", cast.TV, status.TV.ID, status.TV.AppName)
	}
}

// With the file speakers among the pictures it's a home without a TV, whose speaker has a group to show.
func TestMacPicturesOfSpeakers(t *testing.T) {
	h := macPictures(t, map[string]string{"speakers": ""})
	status := standInStatus(t, h)
	if len(status.TVs) != 0 || status.Speaker.ID == "" || !status.Speaker.CanGroup {
		t.Fatalf("%+v", status)
	}
	var group struct {
		Speakers []struct {
			ID      string
			With    bool
			CanJoin bool `json:"can_join"`
		}
	}
	r := h.Run("stand-in", "-s", "="+status.Speaker.ID, "speaker", "group", "--json")
	if err := json.Unmarshal([]byte(r.Out), &group); err != nil || len(group.Speakers) != 2 || !group.Speakers[0].With || !group.Speakers[0].CanJoin || group.Speakers[1].With || !group.Speakers[1].CanJoin {
		t.Errorf("one should play along, and one not: %v: %q", err, r.Out)
	}
	watch := h.Program("stand-in", "cast", "watch")
	h.Until("the caster's first line", func() bool { return strings.Contains(watch.Out(), "\n") })
	if !strings.Contains(watch.Out(), `"state":"idle"`) {
		t.Errorf("a home without a TV has on it %s", watch.Out())
	}
}

// Only GitHub's Mac runs the script that takes the pictures. Here the Mac's own commands are stand-ins, and a picture
// says which window it is, and what was on and cast as it was taken.
func TestMacPicturesAreTaken(t *testing.T) {
	h := macPictures(t, nil).With("CI=true")
	title := map[string]string{} // of each window, as the app calls it
	for _, window := range regexp.MustCompile(`Window\("([^"]+)", id: "(\w+)"\)`).FindAllStringSubmatch(read(t, "macos", "Sources", "Rimokon", "RimokonApp.swift"), -1) {
		title[window[2]] = window[1]
	}
	h.File("windows", "1\tRimokon\t\t320\t425\t25\n2\tRimokon\t"+title["remote"]+"\t400\t720\t0\n9\tFinder\t"+title["cast"]+"\t900\t500\t0\n", 0o600)
	h.Stub("swiftc", `printf '#!/bin/sh\ncat "$HOME/windows"\n' >"$3"; chmod 755 "$3"`)
	h.Stub("sleep", "")
	h.Stub("open", "")
	h.Stub("osascript", `[ "$1" != - ] || grep -qF 'window "`+title["remote"]+`"' || exit 1
case "$*" in
  *"Forward 10 seconds") echo +10 >"$SHOTS/sought" ;;
  *Queue) printf '3\tRimokon\t`+title["cast"]+`\t900\t520\t0\n' >>"$HOME/windows" ;;
esac`)
	h.Stub("screencapture", `window="the screen"
for file; do case $file in -l*) window=${file#-l} ;; esac; done
app=$("$HOME/.local/bin/rimokon" status --json --target | jq -r '(.tv.app_name // "no TV") + (if .tv.backend == "androidtv" then " on an Android TV" else "" end)')
on=$("$HOME/.local/bin/rimokon" cast watch | head -n 1 | jq -r '.tv // "nowhere"')
printf '%s: %s, cast %s' "$window" "$app" "$on" >"$file"`)
	script := "bash '" + contract.Repo("macos", "ci-stub", "screenshots.sh") + "' pictures"
	r := h.Script("cd && " + script).Wait()
	if r.Code != 0 || r.Err != "" || strings.Contains(r.Out, "no jump") || strings.Contains(r.Out, "no Cast window") {
		t.Errorf("exit %d: %s%s", r.Code, r.Out, r.Err)
	}
	for name, want := range map[string]string{
		"panel.png":                 "1: Media player, cast living_room",
		"screen-panel.png":          "the screen: Media player, cast living_room",
		"remote.png":                "2: Netflix, cast nowhere",
		"remote-youtube.png":        "2: YouTube, cast nowhere",
		"remote-input.png":          "2: HDMI 2, cast nowhere",
		"remote-cast.png":           "2: Media player, cast living_room",
		"remote-cast-elsewhere.png": "2: Netflix, cast bedroom",
		"cast.png":                  "3: Media player, cast living_room",
		"screen.png":                "the screen: Media player, cast living_room",
		"remote-speaker.png":        "2: no TV, cast nowhere",
		"remote-speaker-group.png":  "2: no TV, cast nowhere",
		"remote-listens.png":        "2: Netflix on an Android TV, cast nowhere",
		"remote-talk.png":           "2: Netflix on an Android TV, cast nowhere",
		// By the names that the README, the guide and the website know them by
		"assets/mac-panel.png":  "1: Media player, cast living_room",
		"assets/mac-remote.png": "2: Netflix, cast nowhere",
		"assets/mac-cast.png":   "3: Media player, cast living_room",
	} {
		if shown, err := os.ReadFile(h.Path("pictures", name)); string(shown) != want {
			t.Errorf("%s shows %q (%v), not %q", name, shown, err, want)
		}
	}
	// The same picture twice: nothing opened, and nothing was said
	for _, missed := range []string{"remote-speaker-group.png shows no group", "remote-talk.png shows no talking"} {
		if !strings.Contains(r.Out, missed) {
			t.Errorf("it doesn't say that %s: %s", missed, r.Out)
		}
	}
	for _, film := range []string{"last-crossing.jpg", "kites.jpg"} {
		if _, err := os.Stat(h.Path("shots", film)); err != nil {
			t.Error(err)
		}
	}
	// On somebody's own Mac it would put the stand-in in the place of their rimokon
	h.File(".local/bin/rimokon", "theirs", 0o755)
	if r := h.With("CI=").Script("cd && " + script).Wait(); r.Code == 0 || !strings.Contains(r.Err, "CI") {
		t.Errorf("on somebody's own Mac: exit %d, %q", r.Code, r.Err)
	}
	if theirs, err := os.ReadFile(h.Path(".local/bin/rimokon")); string(theirs) != "theirs" {
		t.Errorf("their rimokon is gone: %v", err)
	}
}
