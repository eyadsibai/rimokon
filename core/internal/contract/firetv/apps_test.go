//go:build linux || darwin

package firetv

import (
	"bytes"
	"encoding/json"
	"image/png"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/remotecontrol"
	sim "github.com/eyadsibai/rimokon/core/internal/sim/firetv"
)

func TestApps(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newTV(t, map[string]any{"fire_os": version})
		r := h.Run("rimokon", "tv", "apps", "--json")
		var list []struct{ ID, Name string }
		if err := json.Unmarshal([]byte(r.Out), &list); err != nil {
			t.Fatalf("%v: %s%s", err, r.Out, r.Err)
		}
		got := map[string]string{}
		for _, a := range list {
			got[a.ID] = a.Name
		}
		want := map[string]string{"com.amazon.firebat": "Prime Video", sim.YouTube: "YouTube", "com.netflix.ninja": "Netflix",
			"com.disney.disneyplus": "Disney+", "org.example.sideloaded": "Sideloaded"}
		if version == 5 { // it lists what was installed, and can't tell what the launcher shows
			delete(want, "com.amazon.firebat")
			want["org.example.service"] = "Service"
		}
		for id, name := range want {
			if got[id] != name {
				t.Errorf("%s is %q, want %q", id, got[id], name)
			}
		}
		if len(got) != len(want) {
			t.Errorf("the apps are %v", got)
		}
	})
}

// A TV that can't say which apps it has, as while it starts, isn't one without apps.
func TestNoListOfApps(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newTV(t, map[string]any{"fire_os": version, "missing": []string{"cmd package", "pm list", "pm path"}})
		for _, args := range [][]string{{"apps", "--all"}, {"apps", "--all", "--json"}, {"app", "netflix"}} {
			h.Run("rimokon", args...).Want(1, "", "rimokon: the TV didn't list its apps\n")
		}
		h.set(map[string]any{"missing": []string{}, "apps": []any{}})
		if version == 5 { // nobody has installed any
			h.Run("rimokon", "apps", "--all", "--json").Want(0, "[]\n", "")
		}
	})
}

// An app is opened by any of its names, from whichever part of the launcher it's in, and on a TV that sleeps too.
func TestApp(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newTV(t, map[string]any{"fire_os": version})
		for name, pkg := range map[string]string{"netflix": "com.netflix.ninja", "disney+": "com.disney.disneyplus", "Prime Video": "com.amazon.firebat",
			"com.netflix.ninja": "com.netflix.ninja", "sideloaded": "org.example.sideloaded", "com.amazon.firebat": "com.amazon.firebat"} {
			h.set(map[string]any{"power": "Asleep", "app": "com.amazon.tv.launcher"})
			h.Run("rimokon", "app", name).WantMatch(0, `launched .+\n`, "")
			if st := h.tv.State(); st.App != pkg || st.Power != "Awake" {
				t.Errorf("app %s: the TV is %s and shows %s", name, st.Power, st.App)
			}
		}
		h.set(map[string]any{"clear": true})
		h.Run("rimokon", "app", "nosuchapp").WantMatch(1, "", `rimokon: .*nosuchapp.*\n`)
		h.Run("rimokon", "app", "org.example.service").WantMatch(1, "", `rimokon: .*org\.example\.service can't be opened: it isn't in the TV's launcher\n`)
		h.Run("rimokon", "app", "org.example.missing").WantMatch(1, "", `rimokon: .*org\.example\.missing.*\n`)
		if st := h.tv.State(); len(st.Launches) != 0 {
			t.Errorf("launched %v", st.Launches)
		}
	})
}

// What opens and closes apps fails on the TV, for another reason than that the app isn't there.
func TestAppRefused(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newTV(t, map[string]any{"fire_os": version, "missing": []string{"monkey", "am force-stop"}})
		h.Run("rimokon", "app", "netflix").Want(1, "", "rimokon: the Fire TV didn't open com.netflix.ninja: Can't find service: 1\n")
		h.Run("rimokon", "close", "netflix").Want(1, "", "rimokon: the Fire TV didn't close com.netflix.ninja: Can't find service: com.netflix.ninja\n")
	})
}

func TestForegroundAndClose(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newTV(t, map[string]any{"fire_os": version, "app": "com.netflix.ninja"})
		h.Run("rimokon", "tv", "foreground").WantMatch(0, `(?s).*com\.netflix\.ninja.*`, "")
		h.Run("rimokon", "close", "netflix").WantMatch(0, `(?s).*`, "")
		if got := h.tv.State().App; got != "com.amazon.tv.launcher" {
			t.Errorf("after close: %s", got)
		}
	})
}

func TestYouTube(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newTV(t, map[string]any{"fire_os": version, "power": "Asleep"})
		h.Run("rimokon", "youtube", "https://youtu.be/dQw4w9WgXcQ?t=42").WantMatch(0, `(?s).*`, "")
		st := h.tv.State()
		if st.App != sim.YouTube || st.VideoURL != "https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=42s" || st.Power != "Awake" {
			t.Errorf("the TV is %s and shows %s with %q", st.Power, st.App, st.VideoURL)
		}
		h.set(map[string]any{"missing": []string{"am start"}})
		h.Run("rimokon", "youtube", "dQw4w9WgXcQ").Want(1, "", "rimokon: the Fire TV couldn't open the link in YouTube\n")
		h.set(map[string]any{"missing": []string{}, "apps": []any{}, "clear": true})
		h.Run("rimokon", "youtube", "dQw4w9WgXcQ").WantMatch(1, "", `rimokon: .*the YouTube app isn't installed on the Fire TV\n`)
		h.Run("rimokon", "youtube", "https://example.com/film").WantMatch(2, "", `rimokon: .*\n`)
		if st := h.tv.State(); len(st.Launches) != 0 {
			t.Errorf("launched %v", st.Launches)
		}
	})
}

// The remotes offer YouTube's search while its app is on the screen.
func TestContextualStatus(t *testing.T) {
	h := newTV(t, nil)
	for _, c := range []struct {
		app, power string
		mode       remotecontrol.Mode
	}{
		{"com.amazon.firetv.youtube", "Awake", remotecontrol.YouTube},
		{"com.amazon.firetv.youtube.kids", "Awake", remotecontrol.Basic},
		{"com.amazon.tv.launcher", "Awake", remotecontrol.Basic},
		{"com.amazon.firetv.youtube", "Asleep", remotecontrol.Basic},
	} {
		h.set(map[string]any{"app": c.app, "power": c.power})
		r := h.Run("rimokon", "status", "--json", "--remote-controls")
		var got struct{ Contextual remotecontrol.Strip }
		if err := json.Unmarshal([]byte(r.Out), &got); err != nil || r.Code != 0 {
			t.Fatalf("exit %d, %v, stdout %q, stderr %q", r.Code, err, r.Out, r.Err)
		}
		s := got.Contextual
		if searches := len(s.Controls) == 1 && s.Controls[0].Action == remotecontrol.Search; s.Mode != c.mode || searches != (c.mode == remotecontrol.YouTube) {
			t.Errorf("%s, %s: %+v", c.app, c.power, s)
		}
	}
}

// What's typed reaches the TV as it is, also what a shell would read as something else.
func TestType(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newTV(t, map[string]any{"fire_os": version})
		const odd = `it's 100%s "q" $HOME ; * & | < > \ ( ) ~ # ! 50% %s`
		h.did("type", odd)
		if got := h.tv.State().Text; got != odd {
			t.Errorf("typed %q", got)
		}
		long := strings.Repeat("the quick brown fox ", 30)
		h.set(map[string]any{"text": "", "clear": true})
		h.Input(long+"\n").Run("rimokon", "type", "--stdin", "--enter").Want(0, "", "")
		if got := h.tv.State().Text; got != long {
			t.Errorf("typed %q", got)
		}
		h.keys(66)
		h.set(map[string]any{"text": ""})
		h.Run("rimokon", "type", "--enter", "café").WantMatch(1, "", `rimokon: .*\n`)
		if st := h.tv.State(); st.Text != "" || len(st.Lines) != 0 {
			t.Errorf("typed %q with %v", st.Text, st.Lines)
		}
	})
}

// A text that the TV didn't take isn't typed, and what it was isn't said.
func TestTypeRefused(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newTV(t, map[string]any{"fire_os": version, "missing": []string{"input text"}})
		h.Run("rimokon", "type", "--enter", "private words").Want(1, "", "rimokon: the Fire TV didn't take the text\n")
		h.keys()
		p := h.pipe()
		p.Write("text private\nkey UP\n")
		h.pressed(1)
		p.ends("rimokon: pipe: text: the Fire TV didn't take the text\n")
	})
}

func TestShot(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newTV(t, map[string]any{"fire_os": version})
		h.Run("rimokon", "shot", h.Path("tv.png")).WantMatch(0, `(?s).*`, "")
		b, err := os.ReadFile(h.Path("tv.png"))
		if err != nil {
			t.Fatal(err)
		}
		if p, err := png.Decode(bytes.NewReader(b)); err != nil || p.Bounds().Dx() != 64 {
			t.Errorf("the picture: %v", err)
		}
		h.set(map[string]any{"no_picture": true})
		h.Run("rimokon", "shot", h.Path("none.png")).WantMatch(1, "", `rimokon: .*\n`)
		if _, err := os.Stat(h.Path("none.png")); err == nil {
			t.Error("there's a file for no picture")
		}
	})
}

// The TV's screen in a window of this computer.
func TestPeek(t *testing.T) {
	h := newTV(t, nil)
	h.Run("rimokon", "peek").WantMatch(1, "", `rimokon: peek needs mpv .*\n`)
	h.Install("mpv")
	h.Run("rimokon", "peek", "0.3").Want(0, "", "rimokon: watching the TV; close the window or press Ctrl+C to stop\n")
	seen, err := os.ReadFile(h.Path("seen"))
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Fields(strings.TrimPrefix(string(seen), "Fire TV\n")); len(lines) != 2 || lines[0] != lines[1] || lines[0] == "0" {
		t.Errorf("the window showed %q", seen)
	}
}

// What a Fire TV can't do is said before it's asked anything.
func TestWhatAFireTVCannot(t *testing.T) {
	h := newTV(t, nil)
	for _, args := range [][]string{{"tv", "input", "2"}, {"tv", "open", "https://example.com"}, {"tv", "notify", "hello"}, {"tv", "screen", "off"},
		{"tv", "gridtype", "x"}, {"cast", "https://example.com/a.mp4"}} {
		r := h.Run("rimokon", args...)
		r.WantMatch(2, "", `(?s)rimokon.*: .*\n`)
	}
	if st := h.tv.State(); len(st.Lines) != 0 || st.Authenticated != 1 {
		t.Errorf("it was asked %v over %d connections", st.Lines, st.Authenticated)
	}
}

// Nothing that the TV was asked was something that it doesn't know.
func (h *home) check() {
	h.t.Helper()
	if st := h.tv.State(); len(st.Unknown) > 0 {
		h.t.Errorf("the TV was asked what it doesn't know: %q", slices.Compact(st.Unknown))
	}
}
