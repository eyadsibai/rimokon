//go:build linux || darwin

package plugin

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// A TV that can't be controlled: what the bar says of it, by the reason that status --json gives (#185).
var barSaysWhy = []struct{ tv, en, ar string }{
	{`{"reachable":false,"reason":"off"}`, "TV off", "التلفاز مطفأ"},
	{`{"reachable":false,"reason":"unreachable"}`, "TV off or out of reach", "التلفاز مطفأ أو يتعذّر الوصول إليه"},
	{`{"reachable":false,"reason":"searching"}`, "Looking for the TV…", "جارٍ البحث عن التلفاز…"},
	{`{"reachable":false,"reason":"another_device"}`, "Another device has its address", "جهاز آخر يستخدم عنوانه"},
	{`{"reachable":false,"paired":false,"reason":"not_paired"}`, "Not paired: run rimokon pair", "غير مقترن: شغّل rimokon pair"},
	{`{"reachable":true,"on":true,"paired":false,"reason":"pairing_refused"}`, "No longer paired: run rimokon pair", "لم يعد مقترنًا: شغّل rimokon pair"},
	{`{"reachable":false,"reason":"other"}`, "Can't check the TV: run rimokon status", "تعذّر التحقق من التلفاز: شغّل rimokon status"},
	{`{"reachable":false,"reason":"one of a later version"}`, "Can't check the TV: run rimokon status", "تعذّر التحقق من التلفاز: شغّل rimokon status"},
	{`{"reachable":true,"on":true}`, "TV on", "التلفاز يعمل"},
	// Just picked, and not asked yet
	{`{"id":"bedroom"}`, "Checking…", "جارٍ التحقق…"},
}

func TestTheBarSaysWhyTheTVCantBeControlled(t *testing.T) {
	node, err := exec.LookPath("node")
	contract.Need(t, err == nil, "needs node")
	service := qml(t, "Service")
	expr := func(name, end string) string {
		start := "readonly property string " + name + ": "
		return section(t, service, start, end)[len(start):]
	}
	for lang, want := range map[string]func(i int) string{
		"en": func(i int) string { return barSaysWhy[i].en }, "ar": func(i int) string { return barSaysWhy[i].ar },
	} {
		t.Run(lang, func(t *testing.T) {
			tvs := make([]json.RawMessage, len(barSaysWhy))
			for i, c := range barSaysWhy {
				tvs[i] = json.RawMessage(c.tv)
			}
			list, err := json.Marshal(tvs)
			if err != nil {
				t.Fatal(err)
			}
			script := `const words = ` + read(t, filepath.Join(pluginPath(), "i18n", lang+".json")) + `, loaded = true, tvScreenOff = false, nowTitle = "", appName = "";
const strings = { t(key, otherwise) { return words[key] || otherwise } };
console.log(JSON.stringify(` + string(list) + `.map(tv => {
  const tvReachable = tv.reachable === true, tvOn = tv.on === true, tvWhy = ` + expr("tvWhy", "\n") + `;
  return ` + expr("tvSummary", "\n\n") + `;
})))`
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			home := t.TempDir()
			cmd := exec.CommandContext(ctx, node, "-e", script)
			cmd.Dir, cmd.Env = home, privateEnv(home, filepath.Dir(node))
			out, err := cmd.CombinedOutput()
			var said []string
			if err != nil || json.Unmarshal(out, &said) != nil || len(said) != len(barSaysWhy) {
				t.Fatalf("%v: %s", err, out)
			}
			for i, got := range said {
				if got != want(i) {
					t.Errorf("%s: it says %q, want %q", barSaysWhy[i].tv, got, want(i))
				}
			}
		})
	}
}

// The panel's own line, in the real panel: another device at the TV's address isn't a TV that's off.
func TestPanelSaysWhyTheTVCantBeControlled(t *testing.T) {
	const before, after = `{"tv":{"id":"den","backend":"lg","on":false,`, `},"tvs":[{"id":"den","kind":"lg","host":"d","default":true}],"speaker":{},"speakers":[],"setup":{"configured":true}}`
	for reason, want := range map[string]string{
		`"reachable":false,"reason":"unreachable"`:                    "TV OFF OR OUT OF REACH",
		`"reachable":false,"reason":"another_device"`:                 "ANOTHER DEVICE HAS ITS ADDRESS",
		`"reachable":false,"paired":false,"reason":"pairing_refused"`: "NO LONGER PAIRED: RUN RIMOKON PAIR",
	} {
		t.Run(want, func(t *testing.T) {
			usePanel(t, map[string]string{"": before + reason + after}, nil, want)
		})
	}
}
