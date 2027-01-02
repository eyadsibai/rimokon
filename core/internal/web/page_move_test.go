package web

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// "Move to…" lists the other TVs, says that the first one goes on, and shows what the move said. It
// names the TV that the page showed when it was picked.
func TestPage_MovesToAnotherTV(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page's code")
	}
	text := pageText(t)
	code := `const demo = false, all = {}, asked = [], told = [];
const $ = (id) => all[id] ??= { hidden: false, value: "", textContent: "", kids: [], replaceChildren(...k) { this.kids = k; } };
const el = (tag, props, text) => ({ ...props, text }), toast = (msg) => told.push(msg);
let answer, state = null;
const act = (...a) => { asked.push(a); return new Promise((done) => { answer = done; }); };
` + inWords(t) + pageSection(t, text, "const built = {}", "// ---- the cast") + pageSection(t, text, "// ---- moving to", "// ---- end of moving") + `
const tvs = [{ id: "living" }, { id: "bed_room" }, { id: "den" }], out = [];
const show = (s) => { state = { tvs, tv: { id: "living", on: true }, ...s }; showMove(state); };
const shown = () => $("move-card").hidden ? null : $("move").kids.map((k) => k.text);
const at = (s) => { show(s); out.push(shown()); };
at({}); at({ tv: { id: "den", on: true } });
at({ tv: { id: "living", on: false } }); at({ tv: { id: "living", on: false }, cast: { state: "playing" } });
at({ pinned: true }); at({ tvs: [{ id: "living" }] }); at({ tv: {} });
(async () => {
  show({});
  $("move").value = "";
  await moveTo();                       // back on "Move to…"
  $("move").value = "bed_room";
  const first = moveTo();
  out.push([shown()[0], String($("move").disabled), $("move").value]);
  $("move").value = "den"; await moveTo(); // one at a time
  at({ tv: { id: "living", on: false } });
  answer({ data: { said: "It moved." } }); await first;
  $("move").value = "den";
  const second = moveTo(); answer(null); await second;
  show({});
  out.push([shown()[0], String($("move").disabled)], told, asked.map((a) => JSON.stringify(a)));
  console.log(JSON.stringify(out));
})();`
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	home := t.TempDir()
	cmd := exec.CommandContext(ctx, node, "-e", code)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "TMPDIR=" + home, "PATH=" + filepath.Dir(node) + ":/usr/bin:/bin"}
	raw, err := cmd.CombinedOutput()
	var got [][]string
	if err != nil || json.Unmarshal(raw, &got) != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	others := []string{"Move to…", "bed room", "den"}
	want := [][]string{others, {"Move to…", "living", "bed room"}, nil, others, nil, nil, nil,
		{"Moving to bed room…", "true", ""}, {"Moving to bed room…", "bed room", "den"}, {"Move to…", "false"},
		{"living goes on until it plays on bed room", "It moved.", "living goes on until it plays on den"},
		{`["move",{"from":"living","to":"bed_room"}]`, `["move",{"from":"living","to":"den"}]`}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
}

// "Move to…" is there while something could move: an app on the TV, or a video or a song that's cast to it. rimokon move refuses the rest
// (docs/using-beam.md, "Move playback to another TV"). A paused cast can move once it plays, so the list waits in its place. What a TV
// doesn't say of its screen isn't known here, and then the move itself says why it can't.
func TestPage_OffersToMoveOnlyWhatCanMove(t *testing.T) {
	runPage(t, `
const tvs = [{ id: "living", current: true }, { id: "den" }], lg = { id: "living", backend: "lg", kind_name: "LG webOS", on: true, reachable: true, can_keys: true, can_youtube: true, app_name: "Netflix", app: "netflix", app_builtin: "" };
const receiver = { ...lg, can_keys: false }, film = { state: "playing", title: "film.mkv", tv: "living", duration: 60, position: 5, index: 0, queue: [{ title: "film.mkv", src: "f" }] };
const live = { app: "com.webos.app.livetv", app_name: "Live TV", app_builtin: "liveTv" }, group = [{ name: "living", state: "playing" }, { name: "den", state: "playing" }];
const p = await open("/", "en", { tv: lg, tvs }), { made } = p;
for (const [what, want, s] of [
  ["an app", "yes", { tv: lg }],
  ["a TV that doesn't say what it shows", "yes", { tv: { ...lg, app: "", app_name: "" } }],
  ["YouTube on a cast device", "yes", { tv: { ...receiver, app: "233637DE", app_name: "YouTube" } }],
  ["live TV", "no", { tv: { ...lg, ...live } }],
  ["the TV's home screen", "no", { tv: { ...lg, app: "home", app_name: "Home" } }],
  ["an input", "no", { tv: { ...lg, app: "com.webos.app.hdmi1", app_name: "HDMI 1" }, contextual: { mode: "hdmi", route: "tv", controls: [] } }],
  ["a cast device with nothing on", "no", { tv: { ...receiver, app: "idle", app_name: "Idle" } }],
  ["a player that only takes casts", "no", { tv: { ...receiver, can_youtube: false, app: "stopped", app_name: "Stopped" } }],
  ["a TV that's off", "no", { tv: { ...lg, on: false, reachable: false } }],
  ["a cast", "yes", { tv: { ...lg, ...live }, cast: film }],
  ["a cast to a TV that says it's off", "yes", { tv: { ...lg, on: false }, cast: film }],
  ["a paused cast", "later", { tv: lg, cast: { ...film, state: "paused" } }],
  ["a paused video that only waits to start", "no", { tv: lg, cast: { ...film, state: "paused", waiting: true } }],
  ["a radio station", "no", { tv: lg, cast: { ...film, live: true } }],
  ["this computer's sound over Bluetooth", "no", { tv: lg, cast: { ...film, live: true, stop_only: true, bluetooth: { name: "living" } } }],
  ["a cast on both TVs", "no", { tv: lg, cast: { ...film, tv: undefined, group } }],
  ["an app, while a cast on both TVs is over on this one", "no", { tv: lg, cast: { ...film, tv: undefined, group: [{ ...group[0], state: "stopped" }, group[1]] } }],
  ["an app, while a cast plays on two other TVs", "yes", { tv: lg, cast: { ...film, tv: undefined, group: [group[1], { name: "bedroom", state: "playing" }] } }],
  ["a presentation", "no", { tv: lg, present: { page: 1, pages: 3, tvs: ["living"] } }],
  ["an app, while a cast plays on the other TV", "yes", { tv: lg, cast: { ...film, tv: "den" } }],
  ["live TV, while a cast plays on the other TV", "no", { tv: { ...lg, ...live }, cast: { ...film, tv: "den" } }],
  ["an app, while a song plays on speakers", "yes", { tv: lg, cast: { ...film, tv: "", speakers: ["kitchen"], live: true } }],
]) {
  await p.answer({ tvs, ...s });
  assert.equal(made["move-card"].hidden ? "no" : made.move.disabled ? "later" : "yes", want, what);
}
await p.answer({ tvs: tvs.slice(0, 1), tv: lg });
assert(made["move-card"].hidden, "there's one TV only");
`)
}
