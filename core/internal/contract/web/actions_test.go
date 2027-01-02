//go:build linux || darwin

package web

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

func tvStatus(id, backend string) object {
	return object{"tv": object{"id": id, "backend": backend}}
}

func (w *remote) tv(id, backend string) {
	w.t.Helper()
	w.answer(object{"rimokon status --json --remote-controls": tvStatus(id, backend)})
}

func TestTheCommandEachRuns(t *testing.T) {
	w := running(t)
	w.answer(object{"rimokon status --json --remote-controls": plus(tvStatus("living", "samsung"), object{"tvs": []any{}, "scenes": []any{}}),
		"cast status --json": object{"state": "playing", "index": 0, "queue": []object{{"title": "One", "src": "/v/1"}, {"title": "Two", "src": "/v/2"}}}})
	w.scene("movie")
	w.statusWithApps()
	for i, tc := range []struct {
		action string
		body   object
		argv   string
		in     string
	}{
		{"power", object{"on": true}, "rimokon tv on", ""},
		{"power", object{"on": false}, "rimokon tv off", ""},
		{"sleep", object{"cancel": true}, "rimokon tv off --cancel", ""},

		{"media", object{"cmd": "pause"}, "rimokon tv pause", ""},
		{"volume", object{"step": "up"}, "rimokon vol up", ""},
		{"volume", object{"mute": true}, "rimokon mute", ""},
		{"volume", object{"mute": false}, "rimokon unmute", ""},
		{"app", object{"app": "amazon"}, "rimokon tv app amazon", ""},
		{"scene", object{"name": "movie"}, "rimokon movie", ""},
		{"cast", object{"cmd": "next"}, "cast next", ""},
		{"cast", object{"cmd": "resync"}, "cast resync", ""},
		{"cast", object{"cmd": "back"}, "cast seek -10", ""},
		{"cast", object{"cmd": "forward"}, "cast seek +10", ""},
		{"cast", object{"cmd": "jump", "n": 2, "src": "/v/2"}, "cast jump 2", ""},
		{"use", object{"tv": "bedroom"}, "rimokon use bedroom", ""},

		{"youtube", object{"id": "dQw4w9WgXcQ"}, "rimokon tv youtube --stdin", "dQw4w9WgXcQ\n"},
		{"search", object{"q": "s3cret search"}, "rimokon tv ytsearch --stdin", "s3cret search\n"},
		{"tvsearch", object{"q": "s3cret search"}, "rimokon youtube search --on-tv --stdin", "s3cret search\n"},
		{"link", object{"url": "https://example.com/v?token=s3cret"}, "rimokon cast --stdin", "https://example.com/v?token=s3cret\n"},
		{"link", object{"url": "https://example.com/s3cret", "all": true}, "rimokon cast --all --stdin", "https://example.com/s3cret\n"},
		{"move", object{"from": "living", "to": "bedroom"}, "rimokon -t =living move =bedroom", ""},
	} {
		t.Logf("case %d: %s", i+1, tc.action)
		w.accepted(tc.action, tc.body)
		w.lastCommand(strings.Fields(tc.argv), tc.in)
	}
}

// Without a pipe, the keys and what's typed go to a command each.
func TestTheCommandsWithoutAPipe(t *testing.T) {
	w := running(t)
	w.tv("living", "chromecast")
	w.action("status", object{})
	for _, tc := range []struct {
		action   string
		body     object
		argv, in string
	}{
		{"key", object{"key": "ok"}, "rimokon tv key ENTER", ""},
		{"key", object{"key": "back"}, "rimokon tv key BACK", ""},
		{"key", object{"key": "mute"}, "rimokon tv key MUTE", ""},
		{"type", object{"text": "s3cret ", "enter": true}, "rimokon tv type --enter --stdin", "s3cret \n"},
		{"type", object{"text": "-x"}, "rimokon tv type --stdin", "-x\n"},
	} {
		w.accepted(tc.action, tc.body)
		w.lastCommand(strings.Fields(tc.argv), tc.in)
	}
}

func TestWhatIsRefusedRunsNothing(t *testing.T) {
	w := running(t)
	w.scene("setup", "doctor", "off")
	for i, tc := range []struct {
		action string
		body   object
	}{
		{"power", object{"on": "yes"}}, {"power", object{}}, {"sleep", object{}}, {"sleep", object{"cancel": "yes"}}, {"sleep", object{"in": "45m"}},
		{"key", object{"key": "POWER"}}, {"key", object{}}, {"key", object{"key": []any{}}}, {"media", object{"cmd": "rm"}},
		{"media", object{"cmd": []string{"play"}}}, {"volume", object{"step": 50}}, {"volume", object{"step": []string{"up"}}},
		{"volume", object{"mute": "1"}}, {"volume", object{}}, {"app", object{"app": "prime video"}}, {"app", object{"app": "netflix; rm"}},
		{"app", object{"app": ""}}, {"app", object{"app": object{}}}, {"type", object{"text": ""}}, {"type", object{"text": "a\nb"}},
		{"type", object{"text": strings.Repeat("x", 301)}}, {"type", object{"text": 5}},
		{"type", object{"text": "https://example.com/v?token=s3cret"}}, {"search", object{"q": "a\x1b"}},
		{"search", object{"q": strings.Repeat("x", 121)}}, {"tvsearch", object{"q": "a\x1b"}}, {"tvsearch", object{"q": ""}},
		{"youtube", object{"id": "not-an-id"}}, {"youtube", object{"id": "--help"}}, {"youtube", object{}},
		{"link", object{"url": "file:///etc/passwd"}}, {"link", object{"url": "https://a b"}}, {"link", object{"url": "-x"}},
		{"link", object{"url": "https://a/" + strings.Repeat("x", 2000)}}, {"link", object{}}, {"link", object{"url": "https://a/", "all": 1}},
		{"link", object{"url": "https://a/", "all": true, "tv": "bedroom"}}, {"cast", object{"cmd": "play"}}, {"cast", object{"cmd": "quit"}},
		{"cast", object{"cmd": 1}}, {"cast", object{"cmd": "seek"}},
		{"cast", object{"cmd": "jump"}}, {"cast", object{"cmd": "jump", "n": 1}}, {"cast", object{"cmd": "jump", "n": 0, "src": "s3cret"}},
		{"cast", object{"cmd": "jump", "n": "1", "src": "s3cret"}}, {"scene", object{"name": "setup"}}, {"scene", object{"name": "doctor"}}, {"scene", object{"name": "off"}},
		{"scene", object{"name": "../scenes/off"}}, {"scene", object{"name": "movie"}}, {"scene", object{"name": "-t"}}, {"scene", object{}},
		{"use", object{"tv": "garage"}}, {"use", object{"tv": "-t"}}, {"use", object{"tv": "liv"}}, {"use", object{}},
		{"move", object{"from": "living"}}, {"move", object{"to": "bedroom"}}, {"move", object{"from": "living", "to": "bed"}},
		{"move", object{"from": "living", "to": "living"}}, {"move", object{"from": "living", "to": "--off"}},
	} {
		t.Logf("case %d: %s", i+1, tc.action)
		lacks(t, w.refused(tc.action, tc.body), "s3cret")
	}
}

func TestTheStatus(t *testing.T) {
	w := running(t)
	s := w.statusWithApps()
	jsonEqual(t, s, plus(w.answers["rimokon status --json --remote-controls"].(object), object{"cast": object{"state": "idle"}, "pinned": false, "apps": buttons}))
	if w.count("rimokon", "-t", "living", "apps", "--json") == 0 {
		t.Fatal("no app lookup for the TV named by status")
	}
	movie := object{"name": "movie", "description": "lights down"}
	w.answer(object{"rimokon status --json --remote-controls": plus(tvStatus("living", "lg"), object{"scenes": []any{
		object{"name": "mcp", "description": ""}, movie, "x",
	}})})
	jsonEqual(t, w.status()["scenes"], []any{movie, "x"})
}

func TestAStatusThatCannotBeHad(t *testing.T) {
	w := running(t)
	for _, tc := range []struct {
		says any
		err  string
	}{
		{"[1, 2]", notJSON}, {"not json", notJSON},
		{object{"fails": "rimokon: no TV set up"}, "no TV set up"},
	} {
		w.answer(object{"rimokon status --json --remote-controls": tc.says, "cast status --json": "nonsense"})
		s := w.status()
		equals(t, s["error"], tc.err)
		jsonEqual(t, s["cast"], object{})
		equals(t, s["pinned"], false)
	}
}

func TestAStatusIsKeptForTwoSeconds(t *testing.T) {
	w := running(t)
	w.status()
	asked := w.count("rimokon", "status", "--json", "--remote-controls")
	w.api("status", nil)
	equals(t, w.count("rimokon", "status", "--json", "--remote-controls"), asked)
}

func TestTheAppButtonsFollowTheTV(t *testing.T) {
	w := running(t)
	w.statusWithApps()
	defaults := defaultAnswers()
	for _, said := range []any{
		object{"tv": "living", "apps": defaults["rimokon -t living apps --json"].(object)["apps"]}, []int{1}, "nonsense",
		object{"tv": "bedroom", "apps": 5}, object{"apps": []any{5, "x", object{"id": 3}}},
	} {
		w.answer(object{"rimokon status --json --remote-controls": tvStatus("bedroom", "lg"), "rimokon -t bedroom apps --json": said})
		before := w.count("rimokon", "-t", "bedroom", "apps", "--json")
		jsonEqual(t, w.status()["apps"], []any{})
		w.Until("the question", func() bool { return w.count("rimokon", "-t", "bedroom", "apps", "--json") > before })
		time.Sleep(200 * time.Millisecond)
		jsonEqual(t, w.status()["apps"], []any{})
		w.refused("app", object{"app": "netflix"})
		w.answer(object{"rimokon status --json --remote-controls": defaults["rimokon status --json --remote-controls"]})
		w.statusWithApps()
	}
}

func TestATVOverHDMICECHasNoAppsAndAPipe(t *testing.T) {
	w := running(t)
	w.tv("desk", "cec")
	jsonEqual(t, w.status()["apps"], []any{})
	w.api("key", object{"key": "ok"})
	w.Until("the key", func() bool { return slices.Equal(w.piped(), []string{"key ENTER\n"}) })
	for _, c := range w.calls() {
		equals(t, slices.Contains(c.Argv, "apps"), false)
	}
}

func TestKeysAndTextGoThroughOnePipe(t *testing.T) {
	w := running(t)
	w.status()
	n := len(w.commands())
	w.api("key", object{"key": "left"})
	w.api("type", object{"text": "s3cret", "enter": true})
	w.Until("the lines", func() bool { return slices.Equal(w.piped(), []string{"key LEFT\n", "text s3cret\n", "enter\n"}) })
	equals(t, w.count("rimokon", "tv", "pipe"), 1)
	equals(t, len(w.commands()), n)
	w.api("use", object{"tv": "bedroom"})
	lastLine := func() string {
		lines := w.piped()
		return lines[len(lines)-1]
	}
	w.Until("the pipe to close", func() bool { return lastLine() == "closed" || !w.pipesRunning() })
	w.tv("bedroom", "lg")
	w.status()
	w.api("key", object{"key": "down"})
	w.Until("the key", func() bool { return lastLine() == "key DOWN\n" })
	w.answer(object{"rimokon status --json --remote-controls": defaultAnswers()["rimokon status --json --remote-controls"]})
	w.status()
	w.api("key", object{"key": "up"})
	w.Until("the key", func() bool { return lastLine() == "key UP\n" })
	equals(t, w.count("rimokon", "tv", "pipe"), 3)
}

// What YouTube plays on an LG is said by its open connection, and not by its status (#264). That one
// connection is for the keys too, whatever number of times a page asks how the TV is.
func TestTheVideoOnAnLG(t *testing.T) {
	w := running(t)
	w.File("stand-in/pipe-says", `{"ready": true}
{"app": "youtube.leanback.v4", "grid": ""}
{"playing": {"app": "YouTube", "id": "f1", "title": "Ferries", "channel": "Boats", "state": "paused", "position": 61, "duration": 300}}
`, 0o600)
	on := func(app, mode string) {
		w.answer(object{"rimokon status --json --remote-controls": object{"tv": object{"id": "living", "backend": "lg", "on": true, "app": app},
			"contextual": object{"mode": mode, "target": "living", "route": "tv", "controls": []any{}}}})
	}
	title := func() any {
		playing, _ := w.status()["tv"].(object)["playing"].(object)
		return playing["title"]
	}
	on("com.webos.app.hdmi1", "hdmi")
	equals(t, title(), nil)
	equals(t, w.count("rimokon", "tv", "pipe"), 0)
	on("youtube.leanback.v4", "youtube")
	w.Until("the video", func() bool { return title() == "Ferries" })
	w.api("key", object{"key": "up"})
	w.Until("the key", func() bool { return slices.Equal(w.piped(), []string{"key UP\n"}) })
	equals(t, title(), "Ferries")
	w.accepted("video", object{"by": 10, "id": "f1"})
	w.accepted("video", object{"by": -10, "id": "f1"})
	equals(t, w.api("video", object{"by": 10, "id": "b2"})["error"], "That video isn't on any more")
	w.Until("the jumps", func() bool { return slices.Equal(w.piped(), []string{"key UP\n", "seek 71\n", "seek 61\n"}) })
	on("com.webos.app.hdmi1", "hdmi")
	equals(t, title(), nil)
	equals(t, w.count("rimokon", "tv", "pipe"), 1)
}

func TestAKeyTheTVDidntTakeIsToldSo(t *testing.T) {
	w := running(t)
	w.status()
	w.File("stand-in/pipe-not-sent", "", 0o600)
	for action, body := range map[string]object{"key": {"key": "up"}, "type": {"text": "dune", "enter": true}} {
		j := w.api(action, body)
		equals(t, j["ok"], false)
		equals(t, j["error"], "The TV isn't answering")
	}
	if got := w.piped(); slices.Contains(got, "enter\n") || len(got) != 2 {
		t.Errorf("the pipe got %q", got)
	}
	must(t, os.Remove(w.Path("stand-in/pipe-not-sent")))
	w.accepted("key", object{"key": "down"})
}

func TestTextThatMayBeLostIsNotTypedAgain(t *testing.T) {
	w := running(t)
	w.File("stand-in/pipe-breaks-at", "text dune\n", 0o600)
	w.status()
	w.api("key", object{"key": "up"})
	w.Until("the key", func() bool { return slices.Equal(w.piped(), []string{"key UP\n"}) })
	n := len(w.commands())
	for range 2 {
		j := w.api("type", object{"text": "dune", "enter": true})
		equals(t, j["error"], "The TV isn't answering")
	}
	var times int
	for _, line := range w.piped() {
		if line == "text dune\n" {
			times++
		}
	}
	if times != 2 || slices.Contains(w.piped(), "enter\n") {
		t.Fatalf("for two requests, the pipe got %q", w.piped())
	}
	for _, c := range w.commands()[n:] {
		equals(t, slices.Contains(c.Argv, "type"), false)
	}
}

func TestAYoutubeLinkPlaysInTheTVsYoutubeApp(t *testing.T) {
	w := running(t)
	play := []string{"rimokon", "tv", "youtube", "--stdin"}
	for _, url := range []string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=1&token=s3cret", " https://youtu.be/dQw4w9WgXcQ\n",
		"HTTPS://M.YOUTUBE.COM/shorts/dQw4w9WgXcQ",
	} {
		w.accepted("link", object{"url": url})
		w.lastCommand(play, strings.TrimSpace(url)+"\n")
	}
	const url = "https://youtu.be/dQw4w9WgXcQ"
	for _, tc := range []struct {
		action string
		data   any
	}{{"search", []any{}}, {"tvsearch", nil}} {
		j := w.accepted(tc.action, object{"q": " " + url})
		jsonEqual(t, j["data"], tc.data)
		w.lastCommand(play, url+"\n")
	}
	for _, kind := range []string{"dlna", "cec"} {
		w.tv(kind, kind)
		w.status()
		w.api("link", object{"url": url})
		w.lastCommand([]string{"rimokon", "cast", "--stdin"}, url+"\n")
	}
}

func TestAYoutubeLinkWithNoVideoSaysSoAndRunsNothing(t *testing.T) {
	w := running(t)
	for _, kind := range []string{"lg", "dlna"} {
		w.tv("living", kind)
		w.status()
		before := len(w.commands())
		for _, tc := range []struct{ url, why string }{
			{"https://www.youtube.com/playlist?list=PLs3cret", "playlist"},
			{"https://www.youtube.com/embed/videoseries?list=PLx", "playlist"},
			{"https://www.youtube.com/@s3cret?dev=abcdefghijk", "channel"},
			{"https://www.youtube.com/embed/live_stream?channel=s3cret", "channel"},
		} {
			j := w.api("link", object{"url": tc.url})
			equals(t, j["ok"], false)
			msg := j["error"].(string)
			contains(t, msg, tc.why)
			lacks(t, msg, "s3cret")
		}
		equals(t, len(w.commands()), before)
	}
}

func TestASearchKeepsOnlyVideos(t *testing.T) {
	w := running(t)
	lines := []string{"not json", "{\"id\": \"x\"}", "[1]"}
	var rows []object
	for i := range 14 {
		row := object{"id": fmt.Sprintf("abcdefghij%d", i%10), "title": fmt.Sprintf("t%d", i), "channel": "c", "duration": 60}
		lines = append(lines, asJSON(plus(row, object{"live": false})))
		rows = append(rows, row)
	}
	w.answer(object{"rimokon tv ytsearch --stdin": strings.Join(lines, "\n")})
	jsonEqual(t, w.api("search", object{"q": "rick"})["data"], rows[:12])
	w.answer(object{"rimokon tv ytsearch --stdin": object{"fails": "rimokon: YouTube search needs yt-dlp"}})
	jsonEqual(t, w.api("search", object{"q": "rick"}), object{"ok": false, "error": "YouTube search needs yt-dlp", "data": nil})
}

func TestASearchOnTheTVSaysHowItWent(t *testing.T) {
	w := running(t)
	b, err := os.ReadFile(contract.Repo("tests", "youtube_lines.json")) // what the program says
	if err != nil {
		t.Fatal(err)
	}
	var lines map[string]string
	if err := json.Unmarshal(b, &lines); err != nil {
		t.Fatal(err)
	}
	for _, how := range []string{"shown", "left", "unsure"} {
		w.answer(object{"rimokon youtube search --on-tv --stdin": lines["waking"] + "\n" + lines[how]})
		jsonEqual(t, w.api("tvsearch", object{"q": "rain"}), successful(object{"outcome": how}))
	}
}

// Whoever reads it has typed no command, and gets the sentence without the program's name in front. Another name is part of the sentence.
func TestAFailedCommandSaysWhy(t *testing.T) {
	w := running(t)
	for said, want := range map[string]string{
		"rimokon: the TV isn't answering":                    "the TV isn't answering",
		"rimokon: play failed: 401 insufficient permissions": "play failed: 401 insufficient permissions",
		"den: the TV isn't answering":                        "den: the TV isn't answering",
		"sh: 1: no such program":                             "sh: 1: no such program", // not a message of ours
	} {
		w.answer(object{"rimokon tv play": object{"fails": said}})
		jsonEqual(t, w.api("media", object{"cmd": "play"}), object{"ok": false, "error": want, "data": nil})
	}
}

func TestTheEnvironmentACommandRunsIn(t *testing.T) {
	w := running(t)
	w.api("power", object{"on": true})
	env := w.env()
	for _, k := range []string{
		"RIMOKON_TV", "RIMOKON_TV_KIND", "RIMOKON_TV_HOST", "RIMOKON_SPEAKER", "RIMOKON_SPEAKER_KIND",
		"RIMOKON_SCRIPT", "RIMOKON_ERRFILE", "RIMOKON_LOG_CMD",
	} {
		_, ok := env[k]
		if ok {
			t.Errorf("unexpected %s in command environment", k)
		}
	}
	equals(t, slices.Contains(strings.Split(env["PATH"], ":"), w.Path("bin")), true)
}
