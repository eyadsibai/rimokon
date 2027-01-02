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

// Previous, the page's one jump, on a TV that refuses it: the page says so for as long as any error, and the
// time that it shows goes on from where the TV is (#782). That the page is told so is in
// contract/caster/refused_jump_test.go.
func TestPage_SaysTheTVRefusedPrevious(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page's buttons")
	}
	text := pageText(t)
	code := pageSection(t, text, "function toast(", "function buzz()") + pageSection(t, text, "async function api(", "// An error in this page") +
		pageSection(t, text, "async function act(", "function el(tag") + pageSection(t, text, "function el(tag", "let switching") +
		pageSection(t, text, "// ---- the cast", "// ---- end of the cast") + pageSection(t, text, "document.addEventListener(\"click\", (e) => {\n", `$("demo-sample")`)
	const before = pageCard + `
let demoEnded = false, toastTimer = 0, view = 0, state = {}, pressed, refuses = true, at = 100;
const demo = false, asked = [], timers = [];
const buzz = () => {}, heardAt = () => {}, refreshControls = () => {};
globalThis.setTimeout = (f, ms) => timers.push([f, ms]);
globalThis.clearTimeout = () => {};
document.addEventListener = (_, on) => { pressed = on; };
const plays = () => ({ state: "playing", title: "a.mp4", message: "", position: at, duration: 600 });
globalThis.fetch = async (url, { body }) => {
  asked.push(url + " " + body);
  const j = url === "/api/status" ? { ok: true, data: { cast: plays() } } : refuses ? { ok: false, error: "the TV didn't take the jump" } : { ok: true };
  return { status: 200, headers: { get: () => "0" }, json: async () => j };
};
const poll = async () => { const j = await api("status"); showCast(j.data.cast); };
`
	const exercise = `
const press = async (how) => { await pressed({ target: { closest: () => buttons.find((b) => b.dataset.cast === how) } }); for (let i = 0; i < 20; i++) await null; };
(async () => {
  const out = [];
  const shows = () => out.push([card().time, $("toast").hidden === false ? $("toast").textContent : ""]);
  $("toast").hidden = true;
  await poll(); shows();
  await press("prev"); shows();
  const stays = timers.at(-1)[1];
  at = 103; await poll(); shows();
  timers.at(-1)[0](); shows();
  refuses = false; await press("prev"); at = 0; await timers.at(-1)[0](); shows();
  console.log(JSON.stringify([out, stays, asked.filter((a) => a.startsWith("/api/cast"))]));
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
	const why, place = "the TV didn't take the jump", "1:40 / 10:00"
	want := []any{
		[]any{[]any{place, ""}, []any{place, why}, []any{"1:43 / 10:00", why}, []any{"1:43 / 10:00", ""}, []any{"0:00 / 10:00", ""}},
		10000.0, []any{`/api/cast {"cmd":"prev"}`, `/api/cast {"cmd":"prev"}`},
	}
	var got []any
	if err := json.Unmarshal(out, &got); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("the page did\n%s, not\n%v (%v)", out, want, err)
	}
}
