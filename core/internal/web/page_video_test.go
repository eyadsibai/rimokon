package web

import (
	"os/exec"
	"strings"
	"testing"
)

// What plays on the TV by its own word has a card: a YouTube video's title, channel and place (#264). Not
// while an input shows, and not while it's the cast itself, by the same rule as in the apps. Where the server
// can have the TV jump in it, there are ten seconds back and forward, for the video that's shown.
func TestPage_ShowsTheVideoOnTheTV(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page's video card")
	}
	text := pageText(t)
	out, err := exec.Command(node, "-e", inWords(t)+pageCard+`
let state = null, asked = 0;
const sent = [], poll = () => asked++, setTimeout = (what) => what();
const inTurn = async (queue, action, body) => sent.push([queue, action, body]);
`+pageSection(t, text, "function el(tag", "let switching")+pageSection(t, text, "async function jumpVideo(", "\n}")+"\n}"+`
const say = (what, playing, strip = {}, more = {}) => {
  showVideo({ tv: { id: "living_room", on: true, app: "a.youtube", app_name: "YouTube", playing }, ...more }, strip);
  const shown = (id) => $(id).hidden ? "-" : $(id).textContent;
  console.log(what + ": " + ($("video").hidden ? "nothing" : [shown("video-state"), $("video-more").hidden ? "-" : shown("video-by"), shown("video-title"),
    shown("video-time"), $("video-bar-box").hidden ? "no bar" : $("video-bar").style.width].join(" | ") +
    ($("video-back").hidden && $("video-forward").hidden ? "" : ", with jumps")));
};
const ferries = { app: "YouTube", title: "<b>Ferries</b>", channel: "Boats", state: "playing", position: 75, duration: 300 };
const youtube = { mode: "youtube" }, cast = (c) => ({ cast: { state: "playing", tv: "living_room", ...c } });
say("a video", ferries, youtube);
say("paused", { ...ferries, state: "paused" }, youtube);
say("loading", { ...ferries, state: "buffering", position: 0 }, youtube);
say("an ad", { ...ferries, state: "ad", position: 3, duration: 15 }, youtube);
say("no length", { title: "Ferries", channel: "", state: "playing", position: 3725, duration: null }, youtube);
say("no place", { title: "Ferries", channel: "", state: "playing", position: null, duration: null }, youtube);
say("no title yet", { ...ferries, title: "", channel: "" }, youtube);
say("no title, by its app's ID", { ...ferries, app: "a.youtube", title: "", channel: "" }, youtube);
say("no title, in another app", { ...ferries, app: "a.radio", title: "", channel: "" }, youtube);
say("nothing", null, youtube);
say("stopped", { ...ferries, state: "stopped" }, youtube);
say("an input", ferries, { mode: "hdmi" });
say("another app that says it", ferries, { mode: "basic" });
say("the cast itself", ferries, youtube, cast({}));
say("the cast, paused", ferries, youtube, cast({ state: "paused", tv: undefined }));
say("a cast that waits", ferries, youtube, cast({ state: "paused", waiting: true }));
say("a cast elsewhere", ferries, youtube, cast({ tv: "den" }));
say("a cast that failed", ferries, youtube, cast({ state: "error" }));
const several = (...tvs) => cast({ tv: undefined, group: tvs.map(([name, state]) => ({ name, state })) });
say("a cast on several, this TV too", ferries, youtube, several(["den", "playing"], ["living_room", "playing"]));
say("a cast on several other TVs", ferries, youtube, several(["den", "playing"], ["bedroom", "playing"]));
say("a cast on several that's over on this TV", ferries, youtube, several(["den", "playing"], ["living_room", "stopped"]));
say("the sound of this computer, on a speaker", ferries, youtube, cast({ tv: undefined, stop_only: true, bluetooth: { name: "JBL Go 3" } }));
say("the sound of this computer, on this TV", ferries, youtube, cast({ stop_only: true, bluetooth: { name: "living_room" } }));
showVideo({}, {}); console.log("no TV: " + $("video").hidden);
const jumps = (p) => ({ tv: { id: "living_room", can_jump: true, playing: p } });
say("one to jump in", ferries, youtube, jumps({ ...ferries, id: "f1" }));
say("then one that isn't", ferries, youtube);
state = jumps({ ...ferries, id: "f1" });
(async () => {
  await jumpVideo(-10);
  state = jumps({ ...ferries, id: "b2" });
  await jumpVideo(10);
  console.log(JSON.stringify(sent) + ", asked again " + asked);
})();
`).CombinedOutput()
	want := `a video: Playing | Boats | <b>Ferries</b> | 1:15 / 5:00 | 25%
paused: Paused | Boats | <b>Ferries</b> | 1:15 / 5:00 | 25%
loading: Loading | Boats | <b>Ferries</b> | 0:00 / 5:00 | 0%
an ad: Ad | - | <b>Ferries</b> |  | no bar
no length: Playing | - | Ferries | 1:02:05 | no bar
no place: Playing | - | Ferries |  | no bar
no title yet: Playing | - | YouTube | 1:15 / 5:00 | 25%
no title, by its app's ID: Playing | - | YouTube | 1:15 / 5:00 | 25%
no title, in another app: Playing | - | a.radio | 1:15 / 5:00 | 25%
nothing: nothing
stopped: nothing
an input: nothing
another app that says it: Playing | Boats | <b>Ferries</b> | 1:15 / 5:00 | 25%
the cast itself: nothing
the cast, paused: nothing
a cast that waits: Playing | Boats | <b>Ferries</b> | 1:15 / 5:00 | 25%
a cast elsewhere: Playing | Boats | <b>Ferries</b> | 1:15 / 5:00 | 25%
a cast that failed: Playing | Boats | <b>Ferries</b> | 1:15 / 5:00 | 25%
a cast on several, this TV too: nothing
a cast on several other TVs: Playing | Boats | <b>Ferries</b> | 1:15 / 5:00 | 25%
a cast on several that's over on this TV: Playing | Boats | <b>Ferries</b> | 1:15 / 5:00 | 25%
the sound of this computer, on a speaker: Playing | Boats | <b>Ferries</b> | 1:15 / 5:00 | 25%
the sound of this computer, on this TV: nothing
no TV: true
one to jump in: Playing | Boats | <b>Ferries</b> | 1:15 / 5:00 | 25%, with jumps
then one that isn't: Playing | Boats | <b>Ferries</b> | 1:15 / 5:00 | 25%
[["keys","video",{"by":-10,"id":"f1"}],["keys","video",{"by":10,"id":"b2"}]], asked again 2
`
	if err != nil || string(out) != want {
		t.Errorf("%v: the page shows\n%s, want\n%s", err, out, want)
	}
	pageSection(t, pageSection(t, text, "function render(s)", "\n}"), "showVideo(s, strip)", ";")
	for _, button := range []string{`id="video-back" data-jump="-10"`, `id="video-forward" data-jump="10"`, "b.dataset.jump) jumpVideo(Number(b.dataset.jump))"} {
		if !strings.Contains(text, button) {
			t.Errorf("the page has no %s", button)
		}
	}
}
