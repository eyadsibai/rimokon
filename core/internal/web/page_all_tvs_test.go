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

const (
	notInStep       = "TVs that play together aren't in step: one can be a second or two ahead of another."
	notInStepArabic = "أجهزة التلفاز التي تعمل معًا لا تتزامن تمامًا: قد يسبق أحدها الآخر بثانية أو ثانيتين."
)

// inNode runs a page's code with what stands in for the browser around it, and is the JSON that it prints.
func inNode(t *testing.T, code string) []any {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	home := t.TempDir()
	cmd := exec.CommandContext(ctx, node, "-e", code)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "TMPDIR=" + home, "PATH=" + filepath.Dir(node) + string(os.PathListSeparator) + "/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var got []any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return got
}

func wanted(t *testing.T, got []any, want string) {
	t.Helper()
	var each []any
	if err := json.Unmarshal([]byte(want), &each); err != nil {
		t.Fatal(err)
	}
	for i := range max(len(got), len(each)) {
		var g, w any
		if i < len(got) {
			g = got[i]
		}
		if i < len(each) {
			w = each[i]
		}
		if !reflect.DeepEqual(g, w) {
			t.Errorf("%d: it's %v, want %v", i, g, w)
		}
	}
}

// On all TVs is pressed: the link goes to every TV, and the box is free for the next. It's there for two TVs that can
// take the link: a YouTube link opens in the app of one that takes no video. Beside it stands that they aren't in step.
func TestPage_ALinkOnAllTVs(t *testing.T) {
	code := pageSection(t, pageText(t), "// ---- pasted links:", "async function search()")
	wanted(t, inNode(t, `
class E { constructor() { this.value = ""; this.textContent = ""; this.hidden = false; } addEventListener(what, done) { this[what] = done; } setAttribute() {} }
const all = {}, $ = (id) => all[id] ??= new E();
let lastStart = 0;
const demo = false, inTurn = () => {}, search = () => {}, out = [], asked = [], said = [], toast = (m) => said.push(m);
let state = null, answer = { ok: true };
const act = async (action, body) => { asked.push([action, body]); return answer; };
`+code+`
const lg = { can_cast: true }, roku = { can_cast: false, can_cast_youtube: true }, cable = { can_cast: false };
const offers = (link, ...tvs) => {
  state = { tv: {}, tvs };
  $("text").value = link; showAbilities(state, false, []);
  return [!$("do-link-all").hidden, !$("all-note").hidden];
};
const film = "https://example.com/a.mp4", video = "https://youtu.be/dQw4w9WgXcQ";
out.push([film, video, "https://www.youtube.com/playlist?list=PL1", "cats"].map((typed) => offers(typed, lg, roku, cable)[0]));
out.push(offers(film, lg, lg), offers(video, lg, cable));
out.push(offers(video, roku, roku));
(async () => {
  out.push($("all-note").textContent);
  await $("do-link-all").click();
  out.push(asked.splice(0), $("text").value, $("all-note").hidden);
  answer = null;             // it didn't work: the link stays
  offers(film, lg, lg);
  await $("do-link-all").click();
  out.push(asked.splice(0), $("text").value);
  Object.defineProperty(globalThis, "navigator", { value: { language: "ar-SA" }, configurable: true });
  offers(film, lg, lg);
  out.push($("all-note").textContent, said);
  console.log(JSON.stringify(out));
})();
`), `[[false, true, false, false], [true, true], [false, false], [true, true],
		"`+notInStep+`",
		[["link", {"url": "https://youtu.be/dQw4w9WgXcQ", "all": true}]], "", true,
		[["link", {"url": "https://example.com/a.mp4", "all": true}]], "https://example.com/a.mp4",
		"`+notInStepArabic+`", ["Casting to every TV…", "Casting to every TV…"]]`)
}

// Re-sync is pressed, and the other buttons of a cast: each asks the caster for what it says.
func TestPage_TheCastsButtonsArePressed(t *testing.T) {
	text := pageText(t)
	words := pageSection(t, text, `<div class="transport">`, "</div>")
	var pressed []string
	for _, button := range strings.Split(words, "<button")[1:] {
		_, rest, ok := strings.Cut(button, `data-cast="`)
		cmd, _, closed := strings.Cut(rest, `"`)
		if !ok || !closed {
			continue
		}
		if cmd == "resync" && !strings.Contains(button, `aria-label="Line the TVs up again"`) {
			t.Errorf("the button doesn't say what it does: %s", button)
		}
		pressed = append(pressed, cmd)
	}
	buttons, err := json.Marshal(pressed)
	if err != nil {
		t.Fatal(err)
	}
	got := inNode(t, `
let press = null, state = {};
const document = { addEventListener: (what, done) => { if (what === "click") press = done; } };
const asked = [], act = (action, body) => asked.push([action, body.cmd]), onRooms = false;
`+pageSection(t, text, "const castAct =", "\n")+`
`+pageSection(t, text, "document.addEventListener(\"click\", (e) => {\n  const b", `$("demo-sample")`)+`
for (const cast of `+string(buttons)+`) press({ target: { closest: () => ({ dataset: { cast } }) } });
console.log(JSON.stringify(asked));
`)
	var want []any
	for _, cmd := range pressed {
		want = append(want, []any{"cast", cmd})
	}
	if !reflect.DeepEqual(got, want) || !strings.Contains(string(buttons), `"resync"`) {
		t.Errorf("the buttons %s ask for %v", buttons, got)
	}
}

// The bookmarklet's page sends its link to all TVs when that's picked and Play now is pressed. A broadcast has no
// queue, and the page says that the TVs aren't in step. It's offered for two TVs that can take the link.
func TestSendPage_AllTVsAtOnce(t *testing.T) {
	code := pageSection(t, string(sendPage), `"use strict";`, "</script>")
	got := inNode(t, `
const run = async (link, tvs, language) => {
  class E { constructor() { this.value = ""; this.textContent = ""; this.hidden = true; this.disabled = true; this.kids = []; }
    append(k) { this.kids.push(k); } addEventListener(what, done) { this[what] = done; } }
  const all = {}, $of = (id) => all[id] ??= new E(), sent = [];
  const answer = (data) => ({ ok: true, status: 200, json: async () => ({ ok: true, data }) });
  const around = {
    document: { getElementById: $of, createElement: () => new E() }, location: { hash: "#u=" + encodeURIComponent(link) },
    history: { replaceState() {} }, navigator: { language }, window: { close() {} }, setTimeout() {},
    fetch: async (path, how) => { if (path === "/tvs") return answer({ tvs, pinned: "" }); sent.push([path, JSON.parse(how.body)]); return answer({}); },
  };
  around.globalThis = around;
  new Function(...Object.keys(around), `+"`"+strings.NewReplacer("\\", "\\\\", "`", "\\`", "${", "\\${").Replace(code)+"`"+`)(...Object.values(around));
  for (let i = 0; i < 20; i++) await null;
  const offered = all.tv.kids.map((k) => k.textContent), note = () => all.allNote.hidden ? "" : all.allNote.textContent, before = note();
  if (!offered.includes("All TVs at once")) return [offered];
  all.tv.value = "*all"; all.tv.change();
  const queue = all.queue.disabled;
  all.now.click();
  for (let i = 0; i < 20; i++) await null;
  const with_all = note();
  all.tv.value = "living"; all.tv.change();
  return [offered, before, with_all, note(), queue, all.queue.disabled, sent];
};
const living = { name: "living", current: true, can_cast: true }, den = { name: "den", can_cast: true };
const roku = { name: "roku", can_cast: false, can_cast_youtube: true }, film = "https://example.com/a.mp4";
(async () => console.log(JSON.stringify([
  await run(film, [living, den], "en-GB"),
  await run(film, [living, roku], "en-GB"),
  await run("https://youtu.be/dQw4w9WgXcQ", [living, roku], "ar"),
])))();
`)
	wanted(t, got, `[
		[["living (current)", "den", "All TVs at once"], "", "`+notInStep+`", "", true, false, [["/cast", {"url": "https://example.com/a.mp4", "mode": "now", "all": true}]]],
		[["living (current)", "roku"]],
		[["living (current)", "roku", "All TVs at once"], "", "`+notInStepArabic+`", "", true, false, [["/cast", {"url": "https://youtu.be/dQw4w9WgXcQ", "mode": "now", "all": true}]]]]`)
}

// The list of TVs says which of them take a video, and which a YouTube link alone, in their own app. One that's reached
// over a route from elsewhere isn't in a broadcast.
func TestTheListOfTVsSaysWhatEachTakes(t *testing.T) {
	_, b := newFake(t)
	b.About = func(kind string) Kind {
		return map[string]Kind{"lg": {Cast: true, YouTube: true}, "roku": {YouTube: true}}[kind]
	}
	b.run1 = func(args []string, _ time.Duration, _ string) (bool, string) {
		return strings.Join(args[1:], " ") == "tvs --json", `[{"name": "living", "kind": "lg", "host": "127.0.0.20", "current": true},
			{"name": "den", "kind": "roku", "host": "127.0.0.21"}, {"name": "away", "kind": "roku", "host": "127.0.0.22", "remote": "1"},
			{"name": "cable", "kind": "cec", "host": ""}]`
	}
	got, err := json.Marshal(b.tvList().data)
	const want = `{"pinned":"","tvs":[{"can_cast":true,"current":true,"kind":"lg","name":"living"},` +
		`{"can_cast":false,"can_cast_youtube":true,"current":false,"kind":"roku","name":"den"},` +
		`{"can_cast":false,"current":false,"kind":"roku","name":"away"},{"can_cast":false,"current":false,"kind":"cec","name":"cable"}]}`
	if err != nil || string(got) != want {
		t.Errorf("%s (%v), want %s", got, err, want)
	}
}
