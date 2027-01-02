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

// The list for the browser extension says which TVs can't be cast to from here, as status does: also one that's
// reached over a remote route (#191).
func TestTheListOfTVsKnowsTheAway(t *testing.T) {
	f, b := newFake(t)
	b.About = func(kind string) Kind { return Kind{Cast: kind != "roku"} }
	b.run1 = func(argv []string, wait time.Duration, stdin string) (bool, string) {
		if argv[len(argv)-2] != "tvs" {
			return f.run(argv, wait, stdin)
		}
		return true, `[{"name": "home", "kind": "lg", "host": "127.0.0.9", "current": true},
			{"name": "away", "kind": "lg", "host": "127.0.0.10", "remote": "1", "current": false},
			{"name": "routed", "kind": "lg", "host": "127.0.0.11", "remote": "0", "current": false},
			{"name": "stick", "kind": "roku", "host": "127.0.0.12", "current": false}]`
	}
	a := b.tvList()
	got := map[any]any{}
	data, _ := a.data.(object)
	tvs, _ := data["tvs"].([]object)
	for _, tv := range tvs {
		got[tv["name"]] = tv["can_cast"]
	}
	if want := map[any]any{"home": true, "away": false, "routed": true, "stick": false}; !a.ok || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %v", a, want)
	}
}

// What the page says of a TV that's reached over a remote route, and that it takes links for it: a YouTube one
// opens in the TV's own app, and the TV fetches another by itself.
func TestPage_ATVAway(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page")
	}
	code := inWords(t) + pageSection(t, pageText(t), "// ---- pasted links:", "// ---- end of what the TV can do")
	const setup = `
class E { constructor() { this.value = ""; this.textContent = ""; this.hidden = false; } addEventListener() {} }
const all = {}, $ = (id) => all[id] ??= new E();
let state = null;
const demo = false;
`
	const exercise = `
const out = {};
const show = (name, tv) => {
  const s = state = { tv, tvs: [{ can_cast: true }, { can_cast: false }] };
  showAbilities(s, false, []);
  const box = !$("type-card").hidden, says = $("foot").textContent;
  $("text").value = "https://example.com/film.mp4"; showAbilities(s, false, []);
  out[name] = [box, !$("do-link").hidden, !$("do-link-all").hidden, says];
  $("text").value = "";
};
const far = { via: "tailscale", can_cast: false, can_link: true };
show("an LG", { kind_name: "LG", can_keys: true, can_type: true, can_youtube: true, ...far });
show("a Samsung", { kind_name: "Samsung", can_keys: true, can_type: false, can_youtube: true, ...far });
show("a Chromecast", { kind_name: "Chromecast", can_keys: false, can_type: false, can_youtube: true, ...far });
show("a Roku", { kind_name: "Roku", can_keys: true, can_type: true, can_youtube: true, via: "routed", can_cast: false, can_link: false });
Object.defineProperty(globalThis, "navigator", { value: { language: "ar-SA" }, configurable: true });
show("in Arabic", { kind_name: "LG", can_keys: true, can_type: true, can_youtube: true, ...far });
process.stdout.write(JSON.stringify(out));
`
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	home := t.TempDir()
	cmd := exec.CommandContext(ctx, node, "-e", setup+code+exercise)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "TMPDIR=" + home, "PATH=" + filepath.Dir(node) + string(os.PathListSeparator) + "/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var got map[string][]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	const why = "This TV is on another network, so this computer can't cast files to it. A link straight to a video plays, and so do the TV's own apps."
	for name, want := range map[string][]any{ // whether there's a box for links, one to play it here, and one for all TVs; the line below
		"an LG":        {true, true, false, why},
		"a Samsung":    {true, true, false, why},
		"a Chromecast": {true, true, false, why},
		"a Roku":       {true, true, false, "Videos can't be cast to a Roku TV; a YouTube link opens in its own app."},
	} {
		if !reflect.DeepEqual(got[name], want) {
			t.Errorf("%s: %v, want %v", name, got[name], want)
		}
	}
	if arabic, _ := got["in Arabic"][3].(string); !strings.Contains(arabic, "التلفاز") {
		t.Errorf("in Arabic: %q", arabic)
	}
}
