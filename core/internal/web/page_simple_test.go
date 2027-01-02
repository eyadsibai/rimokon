package web

import (
	"context"
	"encoding/json"
	"maps"
	"math"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// The simple layout is for somebody who doesn't see well (#759): 7:1 between a word and what's behind
// it by day, by night and with the phone's "more contrast", words of 24 px and keys of 72 px at least.
func TestPage_TheSimpleLayoutIsReadable(t *testing.T) {
	css := pageSection(t, pageText(t), "/* ---- the simple layout", "</style>")
	colours := map[string]string{}
	schemes := 0
	for _, line := range strings.Split(css, "\n") {
		if !strings.Contains(line, ":root{--simple-bg:") {
			continue
		}
		// Day comes first, then night, then the two with more contrast: each changes what it names
		if strings.Contains(line, "more)") && !strings.Contains(line, "dark)") {
			for k, v := range day {
				colours[k] = v
			}
		}
		for _, m := range regexp.MustCompile(`--([\w-]+):#([0-9a-f]+)`).FindAllStringSubmatch(line, -1) {
			colours[m[1]] = m[2]
		}
		if schemes == 0 {
			day = map[string]string{}
			for k, v := range colours {
				day[k] = v
			}
		}
		schemes++
		for _, on := range [][2]string{{"simple-ink", "simple-bg"}, {"simple-ink", "key"}, {"on-strong", "strong"}, {"on-power", "power"}} {
			if r := contrast(t, colours[on[0]], colours[on[1]]); r < 7 {
				t.Errorf("--%s on --%s is %.1f:1 in %s", on[0], on[1], r, line)
			}
		}
		if r := contrast(t, colours["edge"], colours["simple-bg"]); r < 3 {
			t.Errorf("a key's edge is %.1f:1 in %s", r, line)
		}
	}
	if schemes != 4 {
		t.Fatalf("%d colour schemes, want day, night and the two with more contrast", schemes)
	}
	if !strings.Contains(css, ":root{--text:1rem;--word:min(max(24px,") {
		t.Error("the words have no least size")
	}
	sizes := regexp.MustCompile(`font-size:([\w.]+)|clamp\((\w+)`).FindAllStringSubmatch(css, -1)
	if len(sizes) < 4 {
		t.Errorf("only %d sizes of text", len(sizes))
	}
	for _, m := range sizes {
		if size := pixels(t, m[1]+m[2]); size < 24 {
			t.Errorf("text of %v px in %s", size, m[0])
		}
	}
	for _, m := range regexp.MustCompile(`min-height:max\((\w+)`).FindAllStringSubmatch(css, -1) {
		if size := pixels(t, m[1]); size < 72 {
			t.Errorf("a key of %v px", size)
		}
	}
	if !strings.Contains(css, "#simple button{min-height:max(72px") {
		t.Error("the keys have no least height")
	}
}

var day map[string]string

func pixels(t *testing.T, size string) float64 {
	t.Helper()
	number, scale := strings.TrimSuffix(size, "px"), 1.0
	if rem, ok := strings.CutSuffix(size, "rem"); ok {
		number, scale = rem, 16
	} else if em, ok := strings.CutSuffix(size, "em"); ok {
		number, scale = em, 24 // of a word, at its least
	}
	n, err := strconv.ParseFloat(number, 64)
	if err != nil {
		return 24 // a var(): its own value is among them
	}
	return n * scale
}

func contrast(t *testing.T, a, b string) float64 {
	t.Helper()
	light := func(hex string) float64 {
		if len(hex) == 3 {
			hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
		}
		n, err := strconv.ParseUint(hex, 16, 32)
		if err != nil || len(hex) != 6 {
			t.Fatalf("a colour that isn't one: %q", hex)
		}
		part := func(c uint64) float64 {
			v := float64(c&255) / 255
			if v <= 0.04045 {
				return v / 12.92
			}
			return math.Pow((v+0.055)/1.055, 2.4)
		}
		return 0.2126*part(n>>16) + 0.7152*part(n>>8) + 0.0722*part(n)
	}
	x, y := light(a), light(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// Which layout and language the page opens in, what's kept on the phone, and what its keys say.
func TestPage_TheSimpleLayout(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page")
	}
	text := pageText(t)
	used := map[string]bool{}
	for _, m := range regexp.MustCompile(`data-word="(\w+)"`).FindAllStringSubmatch(text, -1) {
		used["'"+m[1]+"'"] = true
	}
	if len(used) < 12 {
		t.Fatalf("only %d words on the keys", len(used))
	}
	var words []string
	for w := range used {
		words = append(words, w)
	}
	const exercise = `
const assert = require("assert").strict;
const page = (path, phone, had = {}) => {
  const store = { ...had }, all = {}, sent = [], shown = {}, polled = [];
  const make = () => ({ textContent: "", hidden: false, disabled: false, dataset: {}, on: {}, lastElementChild: { textContent: "" },
    addEventListener(k, f) { this.on[k] = f; }, click() { this.on.click?.(); }, querySelectorAll: () => [] });
  const keys = words.map((w) => { const e = make(); e.dataset.word = w; return e; });
  const $ = (id) => all[id] ??= make();
  $("simple").querySelectorAll = () => keys;
  const link = {}, document = { documentElement: {}, querySelector: () => link };
  const location = { pathname: path }, history = { replaceState: (a, b, to) => { location.pathname = to; } };
  const localStorage = { getItem: (k) => store[k] ?? null, setItem: (k, v) => { if (had.full) throw new Error("full"); store[k] = v; } };
  const navigator = { language: phone }, scrollTo = () => {}, built = {};
  const el = (tag, props, words = "") => Object.assign(make(), props, { textContent: words });
  const rebuild = (id, list, key, button) => { shown[id] = list.map(button); };
  const openApp = (b, id) => sent.push(id);
  let state = null;
  const render = () => {};
  // THE PAGE
  startSimple(() => {});
  return { $, store, sent, shown, keys, link, location, document, draw: renderSimple, said };
};
const tv = { on: true, speaker: false, apps: [], level: 12, muted: false, readOnly: false, away: false, error: "", plays: [], source: undefined };

let p = page("/", "en-GB");
assert(p.$("simple").hidden && !p.$("full").hidden, "the usual page isn't the usual one");
assert.equal(p.link.href, "/manifest.webmanifest");
assert.deepEqual(Object.keys(p.said.en).sort(), Object.keys(p.said.ar).sort());
for (const w of words) assert(p.said.en[w] && p.said.ar[w], w + " has no word");

// Its own link, on a phone in Arabic
p = page("/simple", "ar-SA");
assert(!p.$("simple").hidden && p.$("full").hidden);
assert.equal(p.document.documentElement.dir, "rtl");
assert.equal(p.document.documentElement.lang, "ar");
assert.equal(p.link.href, "/manifest.webmanifest?simple");
assert(p.keys.every((k) => k.textContent === p.said.ar[k.dataset.word]));
p.$("s-language").click();
assert.equal(p.document.documentElement.dir, "ltr");
assert(p.keys.every((k) => k.textContent === p.said.en[k.dataset.word]));
assert.equal(page("/simple", "ar", p.store).document.documentElement.lang, "en", "the language isn't kept");

// Chosen on the page, it's kept on the phone, and so is the way back
p = page("/", "en");
p.$("to-simple").click();
assert(!p.$("simple").hidden);
assert.equal(p.location.pathname, "/simple");
p = page("/", "en", p.store);
assert(!p.$("simple").hidden, "the layout isn't kept");
p.$("s-full").click();
assert(p.$("simple").hidden);
assert.equal(p.location.pathname, "/");
assert(page("/", "en", p.store).$("simple").hidden, "the way back isn't kept");
p = page("/", "en", { full: true });   // a phone that keeps nothing
p.$("to-simple").click();
assert(!p.$("simple").hidden);

// What it says of the TV, and what its keys send
p = page("/simple", "en");
const state = () => [p.$("s-state").textContent, p.$("s-power").lastElementChild.textContent, p.$("s-level").textContent, p.$("s-mute").lastElementChild.textContent];
p.draw(tv);
assert.deepEqual(state(), ["On", "Turn off", "Volume 12", "Mute"]);
p.draw({ ...tv, on: false, muted: true });
assert.deepEqual(state(), ["Off", "Turn on", "Muted", "Unmute"]);
p.draw({ ...tv, on: false, away: true, level: null });
assert.deepEqual(state(), ["Not answering", "Turn on", "", "Mute"]);
p.draw({ ...tv, error: "Not paired. On the computer, run: rimokon pair" });
assert.equal(state()[0], "Not paired. On the computer, run: rimokon pair");
p.draw({ ...tv, apps: ["a", "b", "c", "d", "e"].map((id) => ({ id, label: "App " + id })) });
assert.deepEqual(p.shown["s-apps"].map((b) => b.textContent), ["App a", "App b", "App c", "App d"]);
p.shown["s-apps"][1].click();
assert.deepEqual(p.sent, ["b"]);

// A speaker on its own: no power, arrows or apps, and its own Play and Pause only
p.draw({ ...tv, speaker: true, plays: [{ action: "pause" }], source: "s1" });
assert(p.$("s-power").hidden && p.$("s-keys").hidden && p.$("s-apps").hidden && !p.$("s-plays").hidden);
assert.deepEqual(p.shown["s-plays"].map((b) => [b.textContent, b.dataset.media, b.dataset.source]), [["Pause", "pause", "s1"]]);
p.draw({ ...tv, speaker: true, readOnly: true });
assert(p.$("s-quieter").disabled && p.$("s-louder").disabled && p.$("s-plays").hidden);
`
	section := pageSection(t, text, "// ---- the simple layout: chosen", "// ---- end of the simple layout")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	home := t.TempDir()
	cmd := exec.CommandContext(ctx, node, "-e", "const words = ["+strings.Join(words, ",")+"];"+strings.Replace(exercise, "// THE PAGE", section, 1))
	cmd.Dir, cmd.Env = home, []string{"HOME=" + home, "TMPDIR=" + home, "PATH=" + filepath.Dir(node) + ":/usr/bin:/bin"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// Every key says in words what it does: those that are in the page, each marked for its word in both languages, and those that
// the page makes.
func TestPage_EveryKeyOfTheSimpleLayoutHasAWord(t *testing.T) {
	for who, page := range map[string]string{"the owner": pageText(t), "a guest": string(forGuests(guestPage))} {
		buttons := regexp.MustCompile(`(?s)<button([^>]*)>(.*?)</button>`).FindAllStringSubmatch(pageSection(t, page, `<main id="simple"`, "</main>"), -1)
		if len(buttons) < 12 {
			t.Fatalf("%s has only %d keys", who, len(buttons))
		}
		for _, b := range buttons {
			words := strings.TrimSpace(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(b[2], ""))
			if words == "" || !strings.Contains(b[1]+b[2], "data-word=") {
				t.Errorf("%s: a key has no word: %s", who, b[0])
			}
		}
	}
}

// Which keys there are for each kind of TV, by what `status --json` says that it can do, as
// TestPage_ShowsWhatEachKindOfTVCanDo has it for the usual page: a TV for casting only has no large keys that do nothing.
func TestPage_TheSimpleLayoutForEachKindOfTV(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page")
	}
	kinds, err := os.ReadFile(filepath.Join("..", "cli", "testdata", "kinds", "abilities.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	text := pageText(t)
	code := pageSection(t, text, "// ---- the simple layout: chosen", "// ---- end of the simple layout") +
		pageSection(t, text, "function nextText(", "// ---- end of what's next") + pageSection(t, text, "function el(", "async function poll")
	const setup = `
const assert = require("assert").strict;
const mock = () => ({ children: [], dataset: {}, style: {}, textContent: "", hidden: false, lastElementChild: { textContent: "" }, classList: { toggle() {} },
  querySelector: mock, querySelectorAll: () => [], append() {}, setAttribute() {}, toggleAttribute() {}, addEventListener() {}, replaceChildren(...all) { this.children = all; } });
const elements = {}, $ = (id) => elements[id] ??= mock();
const document = { createElement: mock, createElementNS: mock, querySelector: () => null, documentElement: {} };
const location = { pathname: "/simple" }, history = { replaceState() {} }, localStorage = {}, navigator = { language: "ar" };
const demo = false, showAbilities = () => {}, showSpeakers = () => {}, syncTextButtons = () => {}, showWait = () => {}, act = () => {}, toast = () => {};
let state = null, canType, canTvSearch, active, busy;
`
	const exercise = `
const names = { "s-power": "power", "s-quieter": "quieter", "s-mute": "mute", "s-louder": "louder" };
const keys = () => {
  const one = (id) => !$(id).hidden && !$(id).disabled && names[id];
  return [one("s-power"), ...($("s-volume").hidden ? [] : ["s-quieter", "s-mute", "s-louder"].map(one)), !$("s-keys").hidden && "arrows",
    ...($("s-plays").hidden ? [] : $("s-plays").children.map((b) => (b.dataset.cast ? "cast " + b.dataset.cast : b.dataset.media))),
    !$("s-apps").hidden && "apps"].filter(Boolean).join(" ");
};
startSimple(() => {});
const out = {}, noLevel = {}, apps = [{ id: "netflix", label: "Netflix" }];
const show = (name, s) => {
  state = null; drawn = null;
  render(s);
  out[name] = keys();
  noLevel[name] = $("s-level").hidden;
  for (const b of [...$("s-plays").children, ...$("s-apps").children]) assert(b.textContent, name + ": a key has no word");
};
const box = (tv) => ({ id: "box", on: true, reachable: true, volume: 12, muted: false, ...tv });
for (const { tv } of kinds) show(tv.backend, { tv: box(tv), apps: ["lg", "samsung", "androidtv", "firetv", "roku"].includes(tv.backend) ? apps : [] });  // as the server gives them
const dlna = box(kinds.find((k) => k.tv.backend === "dlna").tv), google = box(kinds.find((k) => k.tv.backend === "chromecast").tv);
for (const state of ["playing", "paused", "loading"]) show("dlna, its cast is " + state, { tv: dlna, cast: { state, tv: "box" } });
show("dlna, a cast on another TV", { tv: dlna, cast: { state: "playing", tv: "den" } });
const sound = { state: "playing", stop_only: true, bluetooth: { name: "JBL Go 3" } };
show("dlna, this computer's sound on a speaker", { tv: dlna, cast: sound });
show("dlna, this computer's sound over Bluetooth", { tv: dlna, cast: { ...sound, tv: "box" } });
show("dlna, a cast on speakers", { tv: dlna, cast: { state: "playing", speakers: ["kitchen"] } });
const two = (...names) => ({ state: "playing", group: names.map((name) => ({ name, state: "playing" })) });
show("dlna, a cast on it and another TV", { tv: dlna, cast: two("den", "box") });
show("dlna, a cast on two other TVs", { tv: dlna, cast: two("den", "bedroom") });
show("chromecast, casting", { tv: google, cast: { state: "paused", tv: "box" } });
show("lg, off", { tv: box({ ...kinds[0].tv, on: false, volume: null }) });
assert(!$("s-level").hidden, "the place of its level goes with it");
show("chromecast, away", { tv: box({ ...google, on: false, reachable: false, volume: null }) });
const speaker = (...actions) => ({ speaker: { id: "arc", reachable: true, volume: 20 },
  contextual: { route: "speaker", source: "s1", controls: actions.map((action) => ({ action, enabled: true })) } });
show("a speaker", speaker("volume_up", "volume_down", "mute", "pause"));
show("a speaker that only mutes", speaker("mute"));

// A TV that never says its level has no empty line for it
assert.deepEqual(kinds.map((k) => k.tv.backend).filter((kind) => noLevel[kind]), ["firetv", "roku", "cec"]);

// An answer without the TV leaves the keys as they were, and says what's wrong. Then the TV is there again
show("chromecast", { tv: google });
render({ error: "rimokon status took too long" });
assert.deepEqual([keys(), $("s-state").textContent], [out.chromecast, "rimokon status took too long"]);
render({ tv: google });
assert.equal($("s-state").textContent, "يعمل");
console.log(JSON.stringify(out));
`
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	home := t.TempDir()
	cmd := exec.CommandContext(ctx, node, "-e", setup+code+"\nconst kinds = ["+strings.Join(strings.Split(strings.TrimSpace(string(kinds)), "\n"), ",")+"];\n"+exercise)
	cmd.Dir, cmd.Env = home, []string{"HOME=" + home, "TMPDIR=" + home, "PATH=" + filepath.Dir(node) + ":/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var got map[string]string
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	const volume = "quieter mute louder"
	want := map[string]string{
		"lg": "power " + volume + " arrows apps", "samsung": "power " + volume + " arrows apps", "androidtv": "power " + volume + " arrows apps",
		"firetv": "power " + volume + " arrows apps", "roku": "power " + volume + " arrows apps", "cec": "power " + volume + " arrows",
		// For casting only: nothing turns them off, and they have no arrows. One plays and pauses whatever is on it, the other a cast from here
		"chromecast": volume + " play pause", "dlna": volume, "invented": volume,
		"dlna, its cast is playing": volume + " cast pause", "dlna, its cast is paused": volume + " cast resume", "dlna, its cast is loading": volume,
		"dlna, a cast on another TV": volume, "dlna, a cast on speakers": volume, "chromecast, casting": volume + " play pause",
		"dlna, a cast on it and another TV": volume + " cast pause", "dlna, a cast on two other TVs": volume,
		// The caster only lets it be stopped
		"dlna, this computer's sound on a speaker": volume, "dlna, this computer's sound over Bluetooth": volume,
		"lg, off": "power " + volume + " arrows", "chromecast, away": volume + " play pause",
		"a speaker": volume + " pause", "a speaker that only mutes": "mute",
	}
	if !maps.Equal(got, want) {
		for name := range want {
			if got[name] != want[name] {
				t.Errorf("%s has %q, want %q", name, got[name], want[name])
			}
		}
		if len(got) != len(want) {
			t.Errorf("%q", got)
		}
	}
}

// A large key does what it says, also after an answer without the TV, which leaves the keys as they were: "Turn off" still turns
// off, and a speaker's volume still names the speaker, so that the press can't go to the TV.
func TestPage_ALargeKeyDoesWhatItSays(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page")
	}
	text := pageText(t)
	code := ""
	for _, part := range [][2]string{{"// ---- the simple layout: chosen", "// ---- end of the simple layout"}, {"function nextText(", "// ---- end of what's next"},
		{"function el(", "async function poll"}, {"async function setVolume(", "// By so many seconds"},
		{"const changesScreen =", `$("demo-sample")`},
		{`$("power").addEventListener`, "// A switch that fails"}, {`$("mute").addEventListener`, "// A pasted link plays"},
		{"// The simple layout's own keys", `document.addEventListener("visibilitychange", poll)`}} {
		code += pageSection(t, text, part[0], part[1])
	}
	const setup = `
const assert = require("assert").strict;
const mock = () => ({ children: [], dataset: {}, style: {}, on: {}, textContent: "", hidden: false, lastElementChild: { textContent: "" }, classList: { toggle() {} },
  querySelector: mock, querySelectorAll: () => [], append() {}, setAttribute() {}, toggleAttribute() {}, replaceChildren(...all) { this.children = all; },
  addEventListener(what, f) { this.on[what] = f; }, click() { this.on.click(); } });
const elements = {}, $ = (id) => elements[id] ??= mock();
const document = { ...mock(), createElement: mock, createElementNS: mock, querySelector: () => null, documentElement: {} };
const location = { pathname: "/simple" }, history = { replaceState() {} }, localStorage = {}, navigator = { language: "en" }, scrollTo = () => {};
let sent = [];
const demo = false, showAbilities = () => {}, showSpeakers = () => {}, syncTextButtons = () => {}, showWait = () => {}, toast = () => {}, poll = () => {};
const act = (...a) => sent.push(a), inTurn = async (queue, ...a) => { sent.push(a); };
let state = null, canType, canTvSearch, active, busy;
`
	const exercise = `
startSimple(() => {});
const says = () => [$("s-name").textContent, $("s-state").textContent, $("s-power").hidden ? "" : $("s-power").lastElementChild.textContent, $("s-mute").lastElementChild.textContent];
const does = () => {
  sent = [];
  if (!$("s-power").hidden) $("s-power").click();
  $("s-mute").click();
  document.on.click({ target: { closest: () => ({ dataset: { vol: "up" } }) } });
  return sent;
};
const gone = { error: "rimokon status took too long", cast: {}, pinned: false, apps: [] };  // as rimokon.go has it
const unknown = [["TV", gone.error, "Turn on", "Mute"], [["power", { on: true }], ["volume", { mute: true }], ["volume", { step: "up" }]]];
render(gone);
assert.deepEqual([says(), does()], unknown, "the first answer is without the TV");
$("s-language").click();
assert.equal($("s-name").textContent, "التلفاز", "a TV that isn't known has an English name");
$("s-language").click();

const tv = (more) => ({ tv: { id: "den", reachable: true, ...more } });
const speaker = { speaker: { id: "arc", reachable: true, volume: 20, muted: true }, tvs: [{ id: "den" }], contextual: { route: "speaker", source: "s1",
  controls: ["volume_up", "volume_down", "mute"].map((action) => ({ action, enabled: true })) } };
for (const [name, answer, words, presses] of [
  ["a TV that's on", tv({ on: true, volume: 12, muted: true }), ["den", "On", "Turn off", "Unmute"], [["power", { on: false }], ["volume", { mute: false }], ["volume", { step: "up" }]]],
  ["a TV that's off", tv({ on: false }), ["den", "Off", "Turn on", "Mute"], [["power", { on: true }], ["volume", { mute: true }], ["volume", { step: "up" }]]],
  // It doesn't say whether it's muted either, so Mute is the TV's own key, which goes both ways
  ["a TV without a level", tv({ on: true, can_level: false, volume: null, muted: false }), ["den", "On", "Turn off", "Mute"],
    [["power", { on: false }], ["key", { key: "mute" }], ["volume", { step: "up" }]]],
  ["its sound is a soundbar's", { ...tv({ on: true, can_level: false, volume: null, muted: false }), speaker: { id: "arc", host: "192.0.2.20", reachable: false } },
    ["den", "On", "Turn off", "Mute"], [["power", { on: false }], ["volume", { mute: true }], ["volume", { step: "up" }]]],
  ["a speaker", speaker, ["arc", "On", "", "Unmute"], [["volume", { mute: false, source: "s1" }], ["volume", { step: "up", source: "s1" }]]],
]) {
  render(answer);
  assert.deepEqual([says(), does()], [words, presses], name);
  render(gone);
  assert.deepEqual([says(), does()], [words.with(1, gone.error), presses], name + ", and then an answer without it");
  // The usual page keeps what it knew too. Who changes to the large keys then has the same there
  $("s-full").click();
  render(gone);
  $("to-simple").click();
  assert.deepEqual([says(), does()], [words.with(1, gone.error), presses], name + ", and an answer without it on the usual page");
}
`
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	home := t.TempDir()
	cmd := exec.CommandContext(ctx, node, "-e", setup+code+exercise)
	cmd.Dir, cmd.Env = home, []string{"HOME=" + home, "TMPDIR=" + home, "PATH=" + filepath.Dir(node) + ":/usr/bin:/bin"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// A link to the large keys that doesn't open them says why in large words and in both languages, and the usual one as before.
func TestALinkToTheSimpleLayoutThatDoesNotOpen(t *testing.T) {
	s := fixedServer(t)
	_, key := pass(t, s, time.Hour, 40)
	said := map[string]bool{}
	for _, c := range []struct {
		page, query string
		code        int
	}{{"/", "", 403}, {"/", "?t=wrong", 403}, {"/guest", "", 403}, {"/guest", "?t=" + key, 503}} {
		if c.code == 503 {
			must(t, config.WritePrivate(config.ConfigFile(), nil)) // as some editors leave it for a moment
		}
		open := func(path string) (string, string) {
			w := httptest.NewRecorder()
			s.handle(w, httptest.NewRequest("GET", path+c.query, nil))
			if w.Code != c.code || w.Header().Get("Set-Cookie") != "" {
				t.Errorf("%s answers %d", path, w.Code)
			}
			return w.Body.String(), w.Header().Get("Content-Type")
		}
		why, kind := open(c.page)
		if !strings.HasPrefix(kind, "text/plain") || said[why] {
			t.Errorf("%s: %q, %s", c.page, why, kind)
		}
		said[why] = true
		arabic := whyInArabic[why]
		page, kind := open(strings.TrimSuffix(c.page, "/") + "/simple")
		if arabic == "" || !strings.Contains(page, "<p>"+why+"</p>\n"+`<p lang="ar" dir="rtl">`+arabic+"</p>") || !strings.HasPrefix(kind, "text/html") {
			t.Errorf("%s: %s, %s", c.page, page, kind)
		}
	}
	if len(said) != len(whyInArabic) {
		t.Errorf("%d reasons, and %d in Arabic", len(said), len(whyInArabic))
	}
	if !strings.Contains(largeWords, "font:800 max(24px,1.5rem)") {
		t.Error("the words have no least size")
	}
}
