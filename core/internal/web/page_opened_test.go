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

// An app or a scene that did its work, but not all of it, says so: an app's startup volume couldn't be set (#789).
// Otherwise the page stays quiet.
func TestPage_SaysWhatAnOpenedAppWarnedOf(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page's code")
	}
	text := pageText(t)
	code := `const said = [], asked = [], made = {};
const el = () => ({ addEventListener(k, f) { this[k] = f; } }), toast = (...a) => said.push(a);
const rebuild = (id, items, key, make) => { made[id] = items.map(make); };
const scenes = [{ name: "movie" }], apps = [{ id: "12", label: "Netflix" }];
let reply;
const act = async (...a) => { asked.push(a); return reply; };
` + pageSection(t, text, `rebuild("scenes"`, "// Your favourites") + pageSection(t, text, `rebuild("apps"`, "// Keep the TV's") + `
(async () => {
  for (const id of ["scenes", "apps"]) {
    for (const r of [{ ok: true, data: "opened Netflix, but" }, { ok: true, data: null }, null]) {
      reply = r;
      await made[id][0].click();
    }
  }
  console.log(JSON.stringify([said, asked, made.apps[0].disabled]));
})();`
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	home := t.TempDir()
	cmd := exec.CommandContext(ctx, node, "-e", code)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "TMPDIR=" + home, "PATH=" + filepath.Dir(node) + ":/usr/bin:/bin"}
	raw, err := cmd.CombinedOutput()
	var got []any
	if err != nil || json.Unmarshal(raw, &got) != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	line, scene, app := []any{"opened Netflix, but", 10000.0}, []any{"scene", map[string]any{"name": "movie"}}, []any{"app", map[string]any{"app": "12"}}
	if want := []any{[]any{line, line}, []any{scene, scene, scene, app, app, app}, false}; !reflect.DeepEqual(got, want) {
		t.Errorf("\n got %v\nwant %v", got, want)
	}
}
