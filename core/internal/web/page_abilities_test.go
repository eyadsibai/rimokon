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

	"github.com/eyadsibai/rimokon/core/internal/device"
	_ "github.com/eyadsibai/rimokon/core/internal/drivers/roku" // (guest_test.go has the others)
)

// What the page shows for each kind of TV, by what the TV can do (#863). What it goes by is what
// `status --json` says of the kind, kept by a test in internal/cli.
func TestPage_ShowsWhatEachKindOfTVCanDo(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page")
	}
	kinds, err := os.ReadFile(filepath.Join("..", "cli", "testdata", "kinds", "abilities.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	text := pageText(t)
	code := inWords(t) + pageSection(t, text, "// ---- pasted links:", "// ---- end of what the TV can do")
	const setup = `
class E { constructor() { this.value = ""; this.textContent = ""; this.hidden = false; } addEventListener() {} }
const all = {}, $ = (id) => all[id] ??= new E();
let state = null, speakerOnly = false;
const demo = false;
`
	const exercise = `
const buttons = ["do-search", "do-type", "do-tvsearch", "do-link", "do-link-all", "apps-card", "type-card"];
const shown = () => buttons.filter((id) => !$(id).hidden).join(" ");
const out = { "without an Info key": [] };
const show = (name, s, speaker, apps) => {
  state = s;
  $("text").value = ""; showAbilities(s, speaker, apps);
  const words = shown(), foot = $("foot").textContent;
  $("text").value = "https://youtu.be/dQw4w9WgXcQ"; showAbilities(s, speaker, apps);
  out[name] = [words, shown(), foot, opensApp($("text").value) ? "the TV's app" : "a cast"];
  if ($("info").hidden) out["without an Info key"].push(name);
};
for (const { tv, row } of kinds) {
  const apps = ["lg", "samsung", "androidtv", "firetv", "roku"].includes(tv.backend) ? [{ id: "netflix" }] : [];    // as the server gives them
  show(tv.backend, { tv, tvs: [row, row] }, false, apps);
}
const { tv, row } = kinds[0];
show("a pinned page", { tv, tvs: [row, row], pinned: true }, false, []);
show("one TV", { tv, tvs: [row] }, false, []);
show("a TV on a cable and another", { tv, tvs: [row, kinds.find((k) => k.tv.backend === "cec").row] }, false, []);
show("only a speaker", { tv: {}, tvs: [] }, true, []);
show("no answer yet", { error: "no answer" }, false, []);
console.log(JSON.stringify(out));
`
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	home := t.TempDir()
	cmd := exec.CommandContext(ctx, node, "-e", setup+code+"\nconst kinds = ["+strings.Join(strings.Split(strings.TrimSpace(string(kinds)), "\n"), ",")+"];\n"+exercise)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "TMPDIR=" + home, "PATH=" + filepath.Dir(node) + ":/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var got map[string][]string
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	const app, cast = "the TV's app", "a cast"
	for name, want := range map[string][]string{ // with nothing typed, with a link to a video, the line below, where the video plays
		"lg":         {"do-search do-type do-tvsearch apps-card type-card", "do-link do-link-all apps-card type-card", "", app},
		"samsung":    {"apps-card type-card", "do-link do-link-all apps-card type-card", "Typing and search aren't available on Samsung TVs.", app},
		"androidtv":  {"do-search do-type apps-card type-card", "do-link do-link-all apps-card type-card", "", app},
		"firetv":     {"do-search do-type apps-card type-card", "do-link do-link-all apps-card type-card", "Videos can't be cast to a Fire TV; a YouTube link opens in its own app.", app},
		"roku":       {"do-search do-type apps-card type-card", "do-link do-link-all apps-card type-card", "Videos can't be cast to a Roku TV; a YouTube link opens in its own app.", app},
		"chromecast": {"type-card", "do-link do-link-all type-card", "This TV takes casting only.", app},
		"dlna":       {"type-card", "do-link do-link-all type-card", "This TV takes casting only.", cast},
		"cec":        {"", "", "This TV is controlled over HDMI-CEC: power, volume and the keys it accepts.", cast},
		// one that no page knows of: by what its driver says
		"invented": {"type-card", "do-link do-link-all type-card", "This TV takes casting only.", cast},

		"a pinned page":               {"do-search do-type do-tvsearch type-card", "do-link type-card", "", app},
		"one TV":                      {"do-search do-type do-tvsearch type-card", "do-link type-card", "", app},
		"a TV on a cable and another": {"do-search do-type do-tvsearch type-card", "do-link type-card", "", app},
		"only a speaker":              {"", "do-link", "", app},
		"no answer yet":               {"type-card", "do-link type-card", "", app},
		"without an Info key":         {"cec"}, // no TV is documented to act on it there
	} {
		if !reflect.DeepEqual(got[name], want) {
			t.Errorf("%s shows\n%q, want\n%q", name, got[name], want)
		}
	}
}

// The demo is offline, whatever its TV can do: no search, and one on the TV only while YouTube is on it.
func TestPage_DemoSearchesOnlyInYouTube(t *testing.T) {
	text := pageText(t)
	code := inWords(t) + pageSection(t, text, "// ---- pasted links:", "// ---- end of what the TV can do") +
		pageSection(t, text, "function showDemo(s)", "async function poll()")
	const setup = `
class E { constructor() { this.value = ""; this.textContent = ""; this.hidden = false; } addEventListener() {} }
const all = {}, $ = (id) => all[id] ??= new E();
let state = null, speakerOnly = false;
const demo = true, clock = String;
`
	const exercise = `
const out = {}, tv = { can_type: true, can_youtube_search: true };
for (const mode of ["apps", "youtube"]) {
  const s = { tv, contextual: { mode }, demo_state: { tv_volume: 12, app: mode } };
  showAbilities(s, false, [{ id: "netflix" }]); showDemo(s);
  if (!$("demo-state").textContent.startsWith("Volume: TV 12 · ")) throw new Error("the demo's card says " + $("demo-state").textContent);
  out[mode] = ["do-search", "do-tvsearch", "do-type"].filter((id) => !$(id).hidden).join(" ");
}
process.stdout.write(JSON.stringify(out));
`
	out, err := exec.Command("node", "-e", setup+code+exercise).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got, want := string(out), `{"apps":"do-type","youtube":"do-tvsearch do-type"}`; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

// A receiver says its level in dB, and the page shows that. One that nobody said isn't 0, and nothing stands in its place (#192).
func TestPage_ShowsTheLevelAsItsSaid(t *testing.T) {
	text := pageText(t)
	out, err := exec.Command("node", "-e", pageSection(t, text, "function levelText(", "function render(")+`
const said = [{ volume: 25 }, { volume: 0 }, { volume: null }, {}, { volume: null, volume_db: -34.5, volume_minimum: false },
  { volume: null, volume_db: 0, volume_minimum: false }, { volume: null, volume_db: null, volume_minimum: true }, { volume: null, volume_db: null, volume_minimum: false }];
process.stdout.write(said.map(levelText).join(", "));
`).CombinedOutput()
	if want := "25, 0, , , -34.5 dB, 0.0 dB, Min, "; err != nil || string(out) != want {
		t.Errorf("%v: %s, want %s", err, out, want)
	}
	if !strings.Contains(text, `$("vol").textContent = inWords(level);`) {
		t.Error("the page's level isn't that one")
	}
}

// The usual page has the keys that the kind takes, and no others: nothing turns a TV for casting only off, it has no arrows, and it
// plays and pauses at most. An answer without the TV leaves them as they are.
func TestPage_HasTheKeysThatEachKindTakes(t *testing.T) {
	kinds, err := os.ReadFile(filepath.Join("..", "cli", "testdata", "kinds", "abilities.jsonl"))
	must(t, err)
	var all []object
	for line := range strings.Lines(string(kinds)) {
		var said struct{ TV object }
		must(t, json.Unmarshal([]byte(line), &said))
		about, want := device.About(word(said.TV, "backend")), []string{}
		for _, key := range []struct {
			name string
			is   bool
		}{{"power", about.Remote}, {"ring", about.Remote}, {"rew", about.Winds}, {"play", about.MediaKeys}, {"pause", about.MediaKeys}, {"ff", about.Winds}} {
			if key.is {
				want = append(want, key.name)
			}
		}
		said.TV["id"], said.TV["on"], said.TV["reachable"] = "den", true, true
		all = append(all, object{"tv": said.TV, "want": want})
	}
	if len(all) < 8 {
		t.Fatalf("only %d kinds of TV", len(all))
	}
	code, err := json.Marshal(all)
	must(t, err)
	runPage(t, "const kinds = "+string(code)+`;
const tvs = [{ id: "den", current: true }];
for (const { tv, want } of kinds) {
  const p = await open("/", "en", { tv, tvs });
  const keys = () => [...["power", "ring"].filter((id) => !p.made[id].hidden), ...p.made.playback.hidden ? [] : p.made.playback.children.map((b) => b.dataset.media)];
  assert.deepEqual(keys(), want, tv.backend);
  await p.answer({ error: "rimokon status took too long" });
  assert.deepEqual(keys(), want, tv.backend + ", and an answer without the TV");
  await p.answer({ tv: kinds[0].tv, tvs });
  assert.deepEqual(keys(), kinds[0].want, "the next TV");
}
`)
}

// The box says what it's for, in the phone's language: words and links where the TV takes both, a link alone for a TV that types
// nothing, and a link's sound where only speakers take one. With a link in it there are no buttons for words: "Search YouTube" would
// only play the link, as "Play link" does.
func TestPage_TheBoxSaysWhatItTakes(t *testing.T) {
	kinds, err := os.ReadFile(filepath.Join("..", "cli", "testdata", "kinds", "abilities.jsonl"))
	must(t, err)
	runPage(t, "const kinds = ["+strings.Join(strings.Split(strings.TrimSpace(string(kinds)), "\n"), ",")+`];
const says = {
  en: { all: "Type, search, or paste a link", link: "Paste a link to play it", sound: "Paste a link to hear its sound" },
  ar: { all: "اكتب، أو ابحث، أو الصق رابطًا", link: "الصق رابطًا لتشغيله", sound: "الصق رابطًا لسماع صوته" },
};
const speakers = [{ id: "kitchen", can_cast: true }], words = ["do-type", "do-search", "do-tvsearch"];
for (const language of ["en", "ar"]) {
  const p = await open("/", language, { tv: {} }), { made } = p;
  const box = (text = "") => { made.text.value = text; made.text.hears.input(); return [made["type-card"].hidden, made.text.placeholder]; };
  const buttons = () => [...words, "do-link", "do-link-speakers"].filter((id) => !made[id].hidden).join(" ");
  for (const { tv, row } of kinds) {
    const home = { tv: { ...tv, id: "den", on: true, reachable: true }, tvs: [{ id: "den", ...row }] }, nothing = tv.can_cast === false && !tv.can_type;
    await p.answer(home);
    assert.deepEqual(box(), [nothing, says[language][tv.can_type ? "all" : nothing ? "sound" : "link"]], tv.backend);
    box("https://youtu.be/dQw4w9WgXcQ");
    assert.equal(buttons(), nothing ? "" : "do-link", tv.backend + " with a link");
    await p.answer({ ...home, speakers });
    assert.deepEqual([made["type-card"].hidden, buttons()], [false, nothing ? "do-link-speakers" : "do-link do-link-speakers"], tv.backend + " and a speaker, with a link");
  }
  // Return does what the one button does: here the speaker is all that takes the link
  p.asked.length = 0;
  await p.answer({ tv: { ...kinds.find((k) => k.tv.backend === "cec").tv, id: "den", on: true, reachable: true }, tvs: [{ id: "den", can_cast: false }], speakers });
  box("https://example.com/a.mp3");
  made["type-form"].hears.submit({ preventDefault() {} });
  await p.pass(0);
  assert.deepEqual(p.asked.filter(([what]) => what !== "status"), [["speakers", { url: "https://example.com/a.mp3", speakers: ["kitchen"] }]]);
}
`)
}

// Between the keys for quieter and louder stands the level, and under it whose it is. A dash for a level that nobody said looked like
// a third key, "− – +": there's only the name then, as with a Fire TV, a Roku and HDMI-CEC, which never say one. On a speaker's own
// page its name is at the top already.
func TestPage_TheVolumesMiddleSaysWhatItKnows(t *testing.T) {
	runPage(t, `
const tv = { id: "den", backend: "lg", on: true, reachable: true, can_level: true, volume: 12 }, tvs = [{ id: "den", current: true }];
const arc = { id: "sonos_arc", host: "192.0.2.9", reachable: true, volume: 31 }, contextual = { mode: "speaker", route: "speaker", source: "s",
  controls: ["volume_up", "volume_down", "mute"].map((action) => ({ action, enabled: true })) };
const p = await open("/", "en", { tv, tvs }), { made } = p;
const middle = () => [made.vol.hidden ? "" : made.vol.textContent, made["vol-label"].textContent];
for (const [what, want, s] of [
  ["a TV that says its level", ["12", "TV volume"], { tv, tvs }],
  ["a level of 0", ["0", "TV volume"], { tv: { ...tv, volume: 0 }, tvs }],
  ["a TV that never says one", ["", "TV volume"], { tv: { ...tv, can_level: false, volume: null }, tvs }],
  ["a TV that's off", ["", "TV volume"], { tv: { ...tv, on: false, reachable: false, volume: null }, tvs }],
  ["a TV with a speaker", ["31", "sonos arc"], { tv, tvs, speaker: arc }],
  ["a speaker on its own", ["31", "Volume"], { tv: {}, tvs: [], speaker: arc, contextual }],
  ["a receiver on its own", ["-35.5 dB", "Volume"], { tv: {}, tvs: [], speaker: { ...arc, volume: null, volume_db: -35.5 }, contextual }],
]) {
  await p.answer(s);
  assert.deepEqual(middle(), want, what);
}
assert.equal(made["tv-name"].textContent, "sonos arc");
`)
	if first := pageSection(t, pageText(t), `<section class="vol"`, "</section>"); !strings.Contains(first, `<b id="vol" hidden></b>`) {
		t.Errorf("before the first answer there's something in the level's place: %s", first)
	}
}
