package web

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The page says why a cast failed, until the next one starts, and what the TV didn't do while one
// plays (#903). It says which of the queue it is and that there are subtitles, as the apps do (#264). Previous and Next are there where they do something:
// not in a broadcast, which refuses them, and no Next for one video. Its input is the caster's own lines, which a test in internal/caster keeps as they
// are. A message can come from outside, so it only ever goes in as text.
func TestPage_SaysWhyACastFailed(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page's cast card")
	}
	kept, err := os.ReadFile(filepath.Join("..", "caster", "testdata", "watch-lines.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(kept)), "\n")
	if len(lines) != 10 {
		t.Fatalf("%d lines from the caster, want 10", len(lines))
	}
	text := pageText(t)
	code := pageSection(t, text, "function el(tag", "let switching")
	const setup = pageCard
	const exercise = `
const [preparing, refused, failed, oneOfTwo, none, radio, inRooms, song] = lines, out = [];
const show = (c) => { showCast(c); out.push(card()); };
show(failed); show(preparing); show(refused); show(oneOfTwo); show(none);
show({ state: "paused", title: "a.mp4", message: refused.message, position: 60, duration: 600 });
show({ state: "playing", title: "a.mp4", message: "", position: 61, duration: 600 });
show({ state: "error", title: "", message: "" });
show({ state: "stopped", title: "a.mp4", message: "Lost the TV" });
show({});
show({ state: "error", title: "<img src=x>", message: "<img src=x onerror=alert(1)>", group: [{ name: "<b>", state: "error", message: "<i>" }] });
show(radio); show(inRooms); show(song);
show({ state: "paused", waiting: true, title: "later.mp4", duration: 60 });
const queue = [{ title: "a" }, { title: "b" }, { title: "c" }];
show({ state: "playing", title: "b.mkv", position: 5, duration: 60, index: 1, queue, subtitles: true });
show({ state: "paused", title: "a.mkv", tv: "den", index: 0, queue: queue.slice(0, 1), subtitles: true });
show({ state: "error", title: "c.mkv", message: "gone", index: 2, queue, subtitles: false });
showCast({ state: "playing", title: "a.mp4", tv: "living_room" }, "bedroom"); out.push(card().state);
showCast({ state: "error", title: "a.mp4", tv: "living_room" }, "bedroom"); out.push(card().state);
showCast({ state: "playing", title: "a.mp4", tv: "bedroom" }, "bedroom"); out.push(card().state);
showCast(failed); writes = 0; $("now-why").textContent; const before = $("now-why");
const set = Object.getOwnPropertyDescriptor(E.prototype, "textContent").set; let again = 0;
Object.defineProperty(before, "textContent", { get() { return this.own; }, set(v) { again++; set.call(this, v); } });
showCast(failed); out.push(again);        // said once, not at each poll: a screen reader would repeat it
console.log(JSON.stringify(out));
`
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	home := t.TempDir()
	cmd := exec.CommandContext(ctx, node, "-e", inWords(t)+setup+code+"\nconst lines = ["+strings.Join(lines, ",")+"];\n"+exercise)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "TMPDIR=" + home, "PATH=" + filepath.Dir(node) + ":/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var got, want []any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := json.Unmarshal([]byte(`[
		{"state": "Couldn't play", "more": "", "title": "broken.mp4", "why": "can't read broken.mp4: broken: Invalid data found", "failed": true,
		 "time": "", "bar": false, "toggle": "Try again", "buttons": "toggle stop", "tvs": []},
		null,
		{"state": "Casting", "more": "", "title": "a.mp4", "why": "The TV didn't take the jump to 3:20", "failed": false,
		 "time": "0:00 / 10:00", "bar": true, "toggle": "Pause", "buttons": "prev- toggle stop back forward", "tvs": []},
		{"state": "Casting", "more": "", "title": "a.mp4", "why": "", "failed": false,
		 "time": "0:00 / 10:00", "bar": true, "toggle": "Pause", "buttons": "toggle stop resync back forward", "tvs": ["a playing", "b error: The TV refused the video"]},
		{"state": "Couldn't play", "more": "", "title": "a.mp4", "why": "No TV could play it: Lost the TV", "failed": true,
		 "time": "", "bar": false, "toggle": "Try again", "buttons": "toggle", "tvs": ["a error: Lost the TV", "b error: The TV refused the video"]},
		{"state": "Paused", "more": "", "title": "a.mp4", "why": "The TV didn't take the jump to 3:20", "failed": false,
		 "time": "1:00 / 10:00", "bar": true, "toggle": "Resume", "buttons": "prev toggle stop back forward", "tvs": []},
		{"state": "Casting", "more": "", "title": "a.mp4", "why": "", "failed": false,
		 "time": "1:01 / 10:00", "bar": true, "toggle": "Pause", "buttons": "prev toggle stop back forward", "tvs": []},
		{"state": "Couldn't play", "more": "", "title": "", "why": "", "failed": true,
		 "time": "", "bar": false, "toggle": "Try again", "buttons": "toggle stop", "tvs": []},
		null,
		null,
		{"state": "Couldn't play", "more": "", "title": "<img src=x>", "why": "<img src=x onerror=alert(1)>", "failed": true,
		 "time": "", "bar": false, "toggle": "Try again", "buttons": "toggle", "tvs": ["<b> error: <i>"]},
		{"state": "Casting", "more": "", "title": "Radio", "why": "", "failed": false,
		 "time": "Live", "bar": false, "toggle": "Pause", "buttons": "toggle stop", "tvs": []},
		{"state": "Casting on kitchen, guest bath", "more": "", "title": "Radio", "why": "", "failed": false,
		 "time": "Live", "bar": false, "toggle": "Pause", "buttons": "toggle stop", "tvs": []},
		{"state": "Casting", "more": "", "title": "A song · An artist", "why": "", "failed": false,
		 "time": "0:00 / 3:20", "bar": true, "toggle": "Pause", "buttons": "prev- toggle stop back forward", "tvs": []},
		{"state": "Paused", "more": "", "title": "later.mp4", "why": "", "failed": false,
		 "time": "0:00 / 1:00", "bar": true, "toggle": "Resume", "buttons": "toggle stop", "tvs": []},
		{"state": "Casting", "more": " · 2 of 3 · subtitles", "title": "b.mkv", "why": "", "failed": false,
		 "time": "0:05 / 1:00", "bar": true, "toggle": "Pause", "buttons": "prev toggle next stop back forward", "tvs": []},
		{"state": "Paused", "more": " · subtitles", "title": "a.mkv", "why": "", "failed": false,
		 "time": "0:00", "bar": false, "toggle": "Resume", "buttons": "prev- toggle stop back forward", "tvs": []},
		{"state": "Couldn't play", "more": " · 3 of 3", "title": "c.mkv", "why": "gone", "failed": true,
		 "time": "", "bar": false, "toggle": "Try again", "buttons": "prev toggle next- stop", "tvs": []},
		"Casting on living room", "Couldn't play on living room", "Casting",
		0]`), &want); err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("the page did\n%s", out)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			g, _ := json.Marshal(got[i])
			w, _ := json.Marshal(want[i])
			t.Errorf("cast %d shows\n%s, want\n%s", i, g, w)
		}
	}
	for _, line := range []string{`<p class="why" id="now-why" role="status" dir="auto" hidden></p>`, `<b id="now-title" dir="auto">`} {
		if !strings.Contains(text, line) {
			t.Errorf("the page has no %s", line)
		}
	}
}

// pageCard stands in for the document around the cast card.
const pageCard = `
let writes = 0;
class E {
  constructor(tag) { this.tag = tag; this.kids = []; this.own = ""; this.attrs = {}; this.style = {}; this.hidden = false; this.classes = new Set();
    this.classList = { toggle: (c, on) => { this.classes[on ? "add" : "delete"](c); } }; }
  set textContent(v) { this.own = String(v); this.kids = []; writes++; }
  get textContent() { return this.own + this.kids.map((k) => k.textContent).join(""); }
  set innerHTML(_) { throw new Error("text from outside went in as HTML"); }
  insertAdjacentHTML() { throw new Error("text from outside went in as HTML"); }
  append(...k) { this.kids.push(...k.map((x) => typeof x === "string" ? Object.assign(new E(), { own: x }) : x)); }
  replaceChildren(...k) { this.own = ""; this.kids = []; this.append(...k); writes++; }
  setAttribute(k, v) { this.attrs[k] = v; }
  removeAttribute(k) { delete this.attrs[k]; }
  get children() { return this.kids; }
  querySelector() { return this.use ??= new E(); }
  querySelectorAll() { return buttons; }
  addEventListener(what, done) { this[what] = done; }
}
globalThis.document = { createElement: (tag) => new E(tag) };
const buttons = ["prev", "toggle", "next", "stop", "resync", "back", "forward"].map((cast) => Object.assign(new E(), { dataset: { cast } }));
const all = { "now-toggle": buttons[1] }, $ = (id) => all[id] ??= new E();
const card = () => $("now").hidden ? null : {
  state: $("now-state").textContent, more: $("now-more").textContent, title: $("now-title").textContent,
  why: $("now-why").hidden ? "" : $("now-why").textContent, failed: $("now").classes.has("failed"),
  time: $("now-time").hidden ? "" : $("now-time").textContent, bar: !$("now-bar-box").hidden,
  toggle: $("now-toggle").attrs["aria-label"], buttons: buttons.filter((b) => !b.hidden).map((b) => b.dataset.cast + (b.disabled ? "-" : "")).join(" "), // "-" is a grey one
  tvs: $("now-group").hidden ? [] : $("now-group").kids.length ? $("now-group").kids.map((k) => k.textContent) : [$("now-group").textContent] };
`
