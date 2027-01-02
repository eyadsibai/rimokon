//go:build linux || darwin

package firetv

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// The app that plays says itself which commands it takes. The status and a remote's open connection say them only
// while that's the app on the screen (#264). rimokon tv playing leaves them out on every TV.
func TestWhatTheAppInFrontTakes(t *testing.T) {
	const film = `"package": "com.netflix.ninja", "id": "", "title": "A Film", "channel": "", "state": "paused", "position": 100, "duration": 0`
	const takes = `, "actions": ["play", "pause", "stop", "prev", "next"]`
	h := newTV(t, nil)
	p := h.pipe()
	says := func(want bool, args ...string) {
		t.Helper()
		r := h.Run("rimokon", args...)
		var said bytes.Buffer
		if err := json.Compact(&said, []byte(r.Out)); err != nil || r.Code != 0 {
			t.Fatalf("%q: exit %d, %v, it said %q and %q", args, r.Code, err, r.Out, r.Err)
		}
		if line := said.String(); !strings.Contains(line, `"title":"A Film"`) || strings.Contains(line, strings.ReplaceAll(takes, " ", "")) != want {
			t.Errorf("%q should say what the app takes: %t. It says %s", args, want, line)
		}
	}
	h.set(map[string]any{"app": "com.netflix.ninja", "playing": map[string]any{"package": "com.netflix.ninja", "title": "A Film", "state": 2, "position": 100}})
	p.says(`{"app": "com.netflix.ninja", "grid": ""}` + "\n" + `{"playing": {"app": "Netflix", ` + film + takes + "}}\n")
	says(true, "status", "--json")
	says(false, "tv", "playing", "--json")
	h.set(map[string]any{"app": "com.amazon.tv.launcher"})
	p.says(atHome + `{"playing": {"app": "Netflix", ` + film + "}}\n")
	says(false, "status", "--json")
	p.ends("")
}
