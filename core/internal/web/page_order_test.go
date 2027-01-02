package web

import (
	"encoding/xml"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

// The arrows, the volume and the playback keys are pressed without looking, so what comes and goes stands
// after them: a cast, a video, a timer or another TV to move to pushes no key down (#264).
func TestPage_NothingMovesTheKeys(t *testing.T) {
	text := pageText(t)
	parts := pageParts(t, pageSection(t, text, `<main id="full">`, "</main>"))
	// The demo's card is there from the start, and its line has room for its longest text
	if want := []string{"header", "demo-card", "ring", "audio", "playback"}; len(parts) < len(want) || !slices.Equal(parts[:len(want)], want) {
		t.Errorf("the page starts with %q, want %q", parts, want)
	}
	for _, id := range []string{"inputs", "group", "video", "now", "move-card", "sleep", "next"} {
		if !slices.Contains(parts, id) {
			t.Errorf("the page has no %s of its own among %q", id, parts)
		}
	}
	if want := "#demo-state{min-height:2.8em}"; !strings.Contains(text, want) {
		t.Errorf("the demo's line can grow, and push the keys down: no %s", want)
	}
}

// pageParts are the parts that the page is made of, in their order: each one's id, or its tag.
func pageParts(t *testing.T, main string) []string {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(main + "</main>"))
	d.Strict, d.AutoClose, d.Entity = false, xml.HTMLAutoClose, xml.HTMLEntity
	var parts []string
	for deep := 0; ; {
		token, err := d.Token()
		if errors.Is(err, io.EOF) {
			return parts
		}
		if err != nil {
			t.Fatal(err)
		}
		switch tag := token.(type) {
		case xml.StartElement:
			if deep++; deep != 2 { // 1 is main
				continue
			}
			name := tag.Name.Local
			for _, a := range tag.Attr {
				if a.Name.Local == "id" {
					name = a.Value
				}
			}
			parts = append(parts, name)
		case xml.EndElement:
			deep--
		}
	}
}

// Once in a while the computer can't say how the TV is, for one answer. The page says so, and the rest stays as it is: the TV's
// name, its level and every button, also the scenes and the apps, which went and came back before. What's cast is known all the same.
func TestPage_AnAnswerWithoutTheTVMovesNothing(t *testing.T) {
	runPage(t, `
const tvs = [{ id: "living_room", current: true, can_cast: true }, { id: "den", can_cast: true }];
const home = { tv: { id: "living_room", backend: "lg", reachable: true, on: true, volume: 12, app_name: "YouTube", app: "youtube", can_type: true, can_youtube_search: true, sleep_in: 300 },
  tvs, scenes: [{ name: "movie" }], shows: [{ name: "news", service: "netflix" }], apps: [{ id: "12", label: "Netflix" }], cast: {},
  contextual: { instance: "i", sequence: 1, mode: "youtube", route: "tv", source: "s1", controls: [{ action: "search_youtube", enabled: true }] } };
const room = { tv: {}, tvs: [], speaker: { id: "kitchen", host: "192.0.2.9", reachable: true, volume: 25 }, cast: {}, apps: [],
  contextual: { instance: "i", sequence: 1, mode: "speaker", route: "speaker", source: "s2", controls: ["volume_up", "volume_down", "mute", "pause"].map((action) => ({ action, enabled: true })) } };
const error = "rimokon status took too long to answer", failed = { error, cast: {}, pinned: false, apps: [] };
for (const first of [home, room]) {
  const p = await open("/", "en", first), { made } = p;
  const ids = Object.keys(made).filter((id) => made[id] && !["toast", "tv-state"].includes(id) && !/^(now|s-)/.test(id));
  const shown = () => ids.map((id) => [id, made[id].hidden, made[id].disabled, made[id].textContent, made[id].placeholder, made[id].children.map((b) => b.textContent)]);
  const before = shown(), says = made["tv-state"].textContent;
  await p.answer(failed);
  assert.equal(made["tv-state"].textContent, error);
  assert.deepEqual(shown(), before);
  await p.answer({ ...failed, cast: { state: "playing", title: "film.mkv", tv: "living_room" } });
  assert.deepEqual([made["tv-state"].textContent, made.now.hidden, made["now-title"].textContent], [error, false, "film.mkv"]);
  await p.answer(first);
  assert.deepEqual([made["tv-state"].textContent, made.now.hidden], [says, true]);
  assert.deepEqual(shown(), before);
}
// Nothing is known yet: it says what's wrong
const p = await open("/", "en", failed);
assert.equal(p.made["tv-state"].textContent, error);
`)
}
