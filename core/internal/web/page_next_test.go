package web

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// What a schedule does next, as the page says it.
func TestPage_SaysWhatsNext(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page's code")
	}
	code := inWords(t) + pageSection(t, pageText(t), "function nextText(", "// ---- end of what's next") + `
const today = new Date(2026, 11, 25, 22, 30);
const at = (day, hour, minute = 0) => new Date(2026, 11, day, hour, minute).toISOString();
console.log(JSON.stringify([
  nextText({ at: at(25, 23), command: "off" }, today),
  nextText({ at: at(26, 8, 5), command: "vol", level: 0 }, today),
  nextText({ at: at(28, 23), scene: "movie" }, today),
  nextText({ at: at(27, 0), command: "app", app: "Netflix" }, today),
  nextText({ at: at(25, 23), command: "mute" }, today),
  nextText({ at: at(25, 23), command: "message" }, today),
  nextText(undefined, today),
  nextText({ at: "soon", command: "off" }, today),
  ...(language = "ar", [[25, 23, { command: "off" }], [26, 8, { command: "vol", level: 0 }], [28, 23, { scene: "good_night" }]]
    .map(([day, hour, what]) => nextText({ at: at(day, hour), ...what }, today))),
]));`
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	home := t.TempDir()
	cmd := exec.CommandContext(ctx, node, "-e", code)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "TMPDIR=" + home, "TZ=Europe/London", "PATH=" + filepath.Dir(node) + ":/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	var got []string
	if err != nil || json.Unmarshal(out, &got) != nil {
		t.Fatalf("%v: %s", err, out)
	}
	want := []string{"Next: turn off · 23:00", "Next: volume 0 · tomorrow 08:05", "Next: scene movie · Monday 23:00", "Next: open Netflix · Sunday 00:00",
		"Next: mute · 23:00", "Next: show a message · 23:00", "", "",
		"التالي: \u2068إطفاء\u2069 · \u206823:00\u2069", "التالي: \u2068الصوت \u20680\u2069\u2069 · \u2068غدًا \u206808:00\u2069\u2069",
		"التالي: \u2068مشهد \u2068good night\u2069\u2069 · \u2068الاثنين 23:00\u2069"}
	if !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}
