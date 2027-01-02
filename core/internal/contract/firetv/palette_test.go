//go:build linux || darwin

package firetv

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	sim "github.com/eyadsibai/rimokon/core/internal/sim/firetv"
)

// The palette offers what the Fire TV said that it has, and never asks it. What's chosen turns on a TV that sleeps.
func TestPalette(t *testing.T) {
	h := newTV(t, nil)
	h.settings("[show.songs]\nservice='YouTube'\nid='dQw4w9WgXcQ'\n[show.arabic]\nservice='Shahid'\nid='series-49924394247189'\n")
	config := h.Path("config/rimokon/config.toml")
	settings, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, append([]byte("apps=['Plex','Netflix','Disney+']\n"), settings...), 0o600); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	want := func(when string, want ...string) {
		t.Helper()
		r := h.Run("rimokon", "palette", "--json")
		var list []struct{ ID, Kind, Name, State string }
		if r.Code != 0 || json.Unmarshal([]byte(r.Out), &list) != nil {
			t.Fatalf("exit %d, %q %q", r.Code, r.Out, r.Err)
		}
		var names []string
		for _, row := range list {
			names, ids[row.Name] = append(names, strings.TrimSpace(row.Kind+" "+row.Name+" "+row.State)), row.ID
		}
		if got := strings.Join(names, ", "); got != strings.Join(want, ", ") {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
	}
	want("never asked", "room den")
	if st := h.tv.State(); len(st.Lines) != 0 {
		t.Errorf("the TV was asked %q", st.Lines)
	}

	h.Run("rimokon", "apps", "--json").WantMatch(0, `(?s).+`, "")
	h.set(map[string]any{"clear": true})
	want("asked a moment ago", "room den", "app Netflix cached", "app Disney+ cached", "show songs cached")
	if st := h.tv.State(); len(st.Lines) != 0 {
		t.Errorf("the TV was asked %q", st.Lines)
	}
	for name, app := range map[string]string{"Netflix": "com.netflix.ninja", "Disney+": "com.disney.disneyplus", "songs": sim.YouTube} {
		h.set(map[string]any{"power": "Asleep", "app": "com.amazon.tv.launcher"})
		h.did("palette", "--run", ids[name])
		if st := h.tv.State(); st.App != app || st.Power != "Awake" {
			t.Errorf("%s: the TV is %s and shows %s", name, st.Power, st.App)
		}
	}

	saved := h.Path("state/rimokon/apps/den.json")
	data, err := os.ReadFile(saved)
	if err != nil {
		t.Fatal(err)
	}
	old := regexp.MustCompile(`"at": *[0-9.]+`).ReplaceAll(data, []byte(`"at": 1000000000`))
	if err := os.WriteFile(saved, old, 0o600); err != nil {
		t.Fatal(err)
	}
	want("asked long ago", "room den", "app Netflix stale", "app Disney+ stale", "show songs stale")
}
