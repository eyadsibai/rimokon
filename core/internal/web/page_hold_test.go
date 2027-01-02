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

// A finger that stays on a key of the page, with the page's own code under node: fingers, answers and time are
// the test's. Each step says what the page asked the server for since the last one.
func TestPage_AFingerThatStays(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page's keys")
	}
	text := pageText(t)
	code := pageSection(t, text, "async function api(", "// An error in this page goes") + pageSection(t, text, "// ---- presses", "// ---- end of presses") +
		pageSection(t, text, "// ---- holds", "// ---- end of holds") + pageSection(t, text, "const changesScreen", `document.addEventListener("click"`)
	const before = `
let clock = 1e6, timers = [], asked = [], answers = [], refreshed = 0, swallowed = false, demo = false, demoEnded = false;
Date.now = () => clock;
Math.random = () => 0.5;
globalThis.setTimeout = (f, ms) => { const t = { f, at: clock + Math.max(0, ms) }; timers.push(t); return t; };
globalThis.clearTimeout = (t) => { timers = timers.filter((u) => u !== t); };
const settle = async () => { for (let i = 0; i < 60; i++) await null; };
// Time goes on a hundredth of a second at a time
const pass = async (ms) => {
  for (const end = clock + ms; clock < end;) {
    clock += 10;
    for (const t of timers.filter((t) => t.at <= clock)) { clearTimeout(t); t.f(); await settle(); }
  }
};
const on = { document: {}, window: {}, ring: {} };
const listens = (to) => (name, f) => (on[to][name] ??= []).push(f);
const document = { hidden: false, addEventListener: listens("document"), elementFromPoint: (x) => x ? elsewhere : keys.down };
const window = { addEventListener: listens("window") };
const $ = () => ({ addEventListener: listens("ring") });
const elsewhere = { closest: () => null, contains: (e) => e === elsewhere };
const keys = {};
for (const key of ["down", "ok", "menu"]) keys[key] = { dataset: { key }, closest: () => keys[key], contains: (e) => e === keys[key] };
const fire = async (name, e = {}, to = "document") => {
  swallowed = false;
  for (const f of on[to][name] ?? []) f({ button: 0, pointerId: 1, detail: 1, stopPropagation() { swallowed = true; }, preventDefault() { swallowed = true; }, cancelable: true, ...e });
  await settle();
};
const down = (key, more) => fire("pointerdown", { target: keys[key] ?? elsewhere, ...more }), up = (more) => fire("pointerup", more);
const toast = () => {}, buzz = () => {}, refreshControls = () => { refreshed++; };
let held = true, slow = false;
globalThis.fetch = (url, { body, keepalive }) => new Promise((done, fail) => {
  const { at, id, ...rest } = JSON.parse(body), action = url.slice("/api/".length);
  asked.push([action, ...Object.values(rest)].join(" ") + (keepalive ? ", come what may" : ""));
  const data = action.startsWith("hold") ? { held } : null;
  const answer = () => held === null ? fail(new Error("no server")) : done({ status: 200, headers: { get: () => null }, json: async () => ({ ok: true, data }) });
  if (slow) answers.push(answer); else answer();
});
const said = []; // what was asked for, step by step
const step = (name) => { said.push([name, ...asked.splice(0)]); };
const fresh = () => { held = true; slow = demo = document.hidden = false; refreshed = 0; asked.length = answers.length = 0; };
`
	const exercise = `
(async () => {
  // A tap is the click's, as it was
  await down("down"); await pass(390); await up(); step("tap");
  await fire("click"); step("its click: " + swallowed);

  await down("down"); await pass(400); step("stays");
  await pass(2000); step("two seconds"); // it says twice that it's there
  await up(); step("leaves");
  await fire("click"); step("its click: " + swallowed);
  await fire("click"); step("another: " + swallowed);
  await pass(5000); step("afterwards");

  // A hold always ends
  for (const [name, leaves] of Object.entries({
    "cancelled": () => fire("pointercancel"),
    "off the key": () => fire("pointermove", { clientX: 1 }),
    "another window": () => fire("blur", {}, "window"),
    "the page is closed": () => fire("pagehide", {}, "window"),
    "the phone is locked": () => { document.hidden = true; return fire("visibilitychange"); },
    "another finger": () => down("", { pointerId: 2 }),
  })) {
    fresh();
    await down("down"); await pass(500); asked.length = 0;
    await leaves(); await pass(3000); await up(); step(name);
  }
  // And what doesn't end it
  fresh();
  await down("down"); await pass(500); asked.length = 0;
  await fire("pointermove", { clientX: 0 }); await up({ pointerId: 2 });
  document.hidden = false; await fire("visibilitychange"); step("still there");
  await fire("touchmove", {}, "ring"); step("no scrolling: " + swallowed);
  await fire("contextmenu", {}, "ring"); step("no menu: " + swallowed);
  await pass(40000); said.push(["half a minute at most", asked.filter((a) => a === "holding").length, asked.at(-1)]); asked.length = 0;
  await up();
  await down("", { button: 2, target: keys.down }); await fire("contextmenu", {}, "ring"); await pass(1000); step("the mouse's other button: " + swallowed);

  // It leaves before the answer: the release goes at once
  fresh(); slow = true;
  await down("ok"); await pass(450); await up(); step("leaves early");
  while (answers.length) { answers.shift()(); await settle(); }
  await pass(3000); step("and then, refreshed " + refreshed);
  // The server says that it's over
  fresh();
  await down("down"); await pass(450); held = false; await pass(5000); step("over");
  await up(); await pass(1000); step("leaves");

  // A TV that can't be told, and has had one press: an arrow goes again and again, one at a time, and no other key
  fresh(); held = false;
  await down("down"); await pass(1000); step("taps");
  slow = true; await pass(1000); step("no answer");
  await up(); slow = false; answers.shift()(); await pass(1000); step("leaves");
  await down("menu"); await pass(3000); await up(); step("menu, refreshed " + refreshed);
  // The finger leaves before the answer, and taps another key: nothing goes after that one
  fresh(); held = false; slow = true;
  await down("down"); await pass(450); await up(); press("ok"); step("in order");
  slow = false; while (answers.length) { answers.shift()(); await settle(); }
  await pass(1000); step("and then");
  // The TV, or the computer, doesn't answer: nothing more is pressed
  fresh(); held = null;
  await down("down"); await pass(3000); await up(); step("no TV");
  // The demo's TV takes single presses
  fresh(); demo = true;
  await down("down"); await pass(600); await up(); await pass(1000); step("demo");
  console.log(JSON.stringify(said));
})();
`
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	home := t.TempDir()
	cmd := exec.CommandContext(ctx, node, "-e", before+code+exercise)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "TMPDIR=" + home, "PATH=" + filepath.Dir(node) + ":/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var got [][]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	want := [][]any{
		{"tap"}, {"its click: false"},
		{"stays", "hold down"}, {"two seconds", "holding", "holding"}, {"leaves", "release, come what may"},
		{"its click: true"}, {"another: false"}, {"afterwards"},
		{"cancelled", "release, come what may"}, {"off the key", "release, come what may"}, {"another window", "release, come what may"},
		{"the page is closed", "release, come what may"}, {"the phone is locked", "release, come what may"}, {"another finger", "release, come what may"},
		{"still there"}, {"no scrolling: true"}, {"no menu: true"}, {"half a minute at most", 29.0, "release, come what may"}, {"the mouse's other button: false"},
		{"leaves early", "hold ok", "release, come what may"}, {"and then, refreshed 1"},
		{"over", "hold down", "holding"}, {"leaves", "release, come what may"},
		{"taps", "hold down", "key down", "key down", "key down", "key down"}, {"no answer", "key down"}, {"leaves"},
		{"menu, refreshed 1", "hold menu"},
		{"in order", "hold down", "release, come what may"}, {"and then", "key ok"},
		{"no TV", "hold down", "release, come what may"},
		{"demo", "key down", "key down"},
	}
	for i := range max(len(got), len(want)) {
		if i >= len(got) || i >= len(want) || !reflect.DeepEqual(got[i], want[i]) {
			t.Fatalf("step %d: the page did\n%s\nwant %q", i, out, want[min(i, len(want)-1)])
		}
	}
}
