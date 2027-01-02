package web

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
)

// A name may be one very long word: of an app, a saved title, a scene, a TV, a speaker, a channel. The usual page stays as wide as the
// phone, and each name stays on its button.
func TestTheUsualPageWithLongNames(t *testing.T) {
	const long = "FootballInternationalLiveStreamHighlightsAndRepeatsOnDemand"
	status, err := json.Marshal(object{
		"tv": object{"id": long, "backend": "lg", "reachable": true, "on": true, "volume": 12, "app": "1", "app_name": long, "sleep_in": 300, "kind_name": long,
			"can_cast": false, "can_type": true, "schedule": object{"at": "2027-01-02T21:00:00Z", "command": "app", "app": long},
			"playing": object{"state": "playing", "title": long, "by": long, "position": 60, "duration": 120}},
		"tvs":     []object{{"id": long, "current": true, "can_cast": true}, {"id": "b" + long, "can_cast": true}},
		"speaker": object{"id": long, "host": "192.0.2.1", "reachable": true, "volume": 20},
		"scenes":  []object{{"name": "a", "description": long}},
		"shows":   []object{{"name": long, "service": "netflix"}, {"name": "b", "service": "netflix"}},
		"apps":    []object{{"id": "1", "label": "a"}, {"id": "2", "label": long}, {"id": "3", "label": "My " + long}},
		"cast":    object{"state": "playing", "title": long, "tv": long, "position": 60, "duration": 120, "error": long},
	})
	must(t, err)
	_, rimokon := newFake(t)
	address := serving(t, &Server{Rimokon: rimokon, keyNow: func() string { return "key" }}) + "/?t=key"
	b := startBrowser(t)
	for _, p := range []phone{{width: 320, text: 1}, {width: 375, text: 1}, {width: 430, text: 1}, {width: 375, text: 2}} {
		b.as(p)
		b.open(address)
		var said struct {
			Width, Scroll float64
			Words         int
			Out           []string // the names that leave their button, or the page
		}
		b.run(fmt.Sprintf(`(() => {
  const long = %q, page = document.documentElement, out = [];
  let words = 0;
  render(%s);
  toast(long);
  const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  while (walk.nextNode()) {
    const text = walk.currentNode, e = text.parentElement, range = document.createRange(), room = e.closest("button") || page;
    if (!text.data.includes(long) || e.closest("script, select, .chips") || !e.checkVisibility()) continue;
    words++;
    range.selectNodeContents(text);
    const at = range.getBoundingClientRect(), within = room.getBoundingClientRect();
    let cut = false; // (a name on one line ends in …)
    for (let box = e; box && box !== room; box = box.parentElement) cut ||= getComputedStyle(box).overflowX !== "visible";
    if (!cut && (at.left < within.left - 1 || at.right > within.right + 1)) out.push((e.id || e.parentElement.id || e.tagName) + ": " + Math.round(at.left) + " to " + Math.round(at.right));
  }
  return { width: page.clientWidth, scroll: page.scrollWidth, words, out };
})()`, long, status), &said)
		if said.Width != float64(p.width) || said.Scroll > said.Width || len(said.Out) != 0 || said.Words < 10 {
			t.Errorf("a phone of %d px, text %v: the page is %v px wide, and what's on it is %v; %d long names, and these don't fit: %q", p.width, p.text, said.Width, said.Scroll, said.Words, said.Out)
		}
	}
}

// A saved name has underscores where a person writes spaces. The page shows the spaces: for a TV or a speaker, and also for a scene
// that says nothing about itself, for each TV of a cast on several or of a presentation, and for what a schedule does next.
func TestPage_ShowsSavedNamesWithSpaces(t *testing.T) {
	runPage(t, `
const tv = { id: "living_room", backend: "lg", reachable: true, on: true }, scenes = [{ name: "good_night" }, { name: "film", description: "Lights_off, film on" }];
const group = [{ name: "living_room", state: "playing", message: "" }, { name: "guest_room", state: "error", message: "The TV refused the_video" }];
const next = { at: new Date(Date.now() + 6e4).toISOString(), scene: "good_night" };
const p = await open("/", "en", { tv: { ...tv, schedule: next }, scenes, cast: { state: "playing", title: "my_film.mkv", tv: "guest_room" } });
const all = (id) => p.made[id].children.map((e) => e.textContent);
assert.equal(p.made["tv-name"].textContent, "living room");
assert.deepEqual(all("scenes"), ["good night", "Lights_off, film on"]);
await p.tap(p.made.scenes.children[0]);
assert.deepEqual(p.asked.at(-1), ["scene", { name: "good_night" }]);
assert(p.made.next.textContent.startsWith("Next: scene good night · "), p.made.next.textContent);
assert.equal(p.made["now-state"].textContent + ": " + p.made["now-title"].textContent, "Casting on guest room: my_film.mkv");
await p.answer({ tv, cast: { state: "playing", title: "a.mp4", group: group.map((t) => ({ ...t, message: "" })) } });
assert.deepEqual(all("now-group"), ["living room playing · guest room error"]);
await p.answer({ tv, present: { page: 1, pages: 4, tvs: ["living_room", "guest_room"] } });
assert.deepEqual(all("now-group"), ["living room · guest room"]);
`)
}

// What plays has a line for its title alone, and the time stands under the bar: on a narrow phone 25 letters are there in full, for a
// cast and for a video of the TV's own app. The keys on both sides of the bar make the card no taller than it was.
func TestTheUsualPageShowsTitlesInFull(t *testing.T) {
	_, rimokon := newFake(t)
	b := startBrowser(t)
	b.as(phone{width: 320, text: 1})
	b.open(serving(t, &Server{Rimokon: rimokon, keyNow: func() string { return "key" }}) + "/?t=key")
	var said struct {
		Cut  []string  // the titles that end in "…"
		Rows []float64 // how high the bar's row is, of both cards
		Time []string
	}
	b.run(`(async () => {
  await document.fonts.load("800 16px Rounded", "The");
  const tv = { id: "den", backend: "lg", on: true, reachable: true, can_jump: true, app: "youtube", app_name: "YouTube" }, at = { state: "playing", title: "The Last Crossing, part 2", position: 5025, duration: 6300 };
  const cut = [], rows = [], time = [];
  for (const [id, s] of [["now", { tv, cast: { ...at, tv: "den" } }], ["video", { tv: { ...tv, playing: at } }]]) {
    render(s);
    const title = $(id + "-title");
    if (title.scrollWidth > title.clientWidth) cut.push(id);
    rows.push(document.querySelector("#" + id + " .jumps").getBoundingClientRect().height);
    time.push($(id + "-time").textContent);
  }
  return { cut, rows, time };
})()`, &said)
	if len(said.Cut) != 0 || !slices.Equal(said.Rows, []float64{48, 48}) || !slices.Equal(said.Time, []string{"1:23:45 / 1:45:00", "1:23:45 / 1:45:00"}) {
		t.Errorf("%+v", said)
	}
}
