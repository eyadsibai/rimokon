//go:build linux

package linuxapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// This computer's sound over Bluetooth: both windows say where it plays, and have one button for it, which
// stops it. Pausing is for the player here.
func TestSoundOverBluetoothIsOnlyStopped(t *testing.T) {
	s := newSmoke(t)
	s.copyApp()
	s.write("bin/cast", strings.Replace(fakeCast, `  watch) echo '{"state":"idle","queue":[],"index":-1,"position":0,"duration":0}';`, `  watch) cat "$HOME/plays.json";`, 1), 0755)
	s.write("plays.json", `{"state":"playing","title":"This computer's sound","src":"desktop","kind":"desktop","mode":"bluetooth","live":true,`+
		`"index":0,"position":0,"duration":0,"queue":[{"title":"This computer's sound","src":"desktop","kind":"desktop"}],`+
		`"bluetooth":{"name":"JBL Go_3","step":"playing","volume":40}}`+"\n", 0600)
	const needle = "    function state(): string {"
	shell := filepath.Join(s.app, "shell.qml")
	b, err := os.ReadFile(shell)
	if err != nil || strings.Count(string(b), needle) != 1 {
		t.Fatalf("shell.qml: %v, or not one %q", err, needle)
	}
	// What a window shows, by its texts, and by the glyphs of the buttons that work
	if err := os.WriteFile(shell, []byte(strings.Replace(string(b), needle, `    function testShows(surface: string): string {
      let win = surface === "cast" ? casterLoader.item : remoteLoader.item
      if (!win) return "{}"
      if (surface === "remote") win.tab = "cast"
      let found = { texts: [], buttons: [] }
      let look = function(item) {
        if (!item.visible) return
        if (item.iconText) { if (item.enabled) found.buttons.push(item.iconText) }
        else if (typeof item.text === "string") found.texts.push(item.text)
        for (let i = 0; i < item.children.length; i++) look(item.children[i])
      }
      look(win.contentItem)
      return JSON.stringify(found)
    }
`+needle, 1)), 0600); err != nil {
		t.Fatal(err)
	}
	s.start("remote")
	s.waitFor("connection", func(state appState) bool { return state.Connected })
	s.call("open", "cast")
	s.waitFor("caster", func(state appState) bool { return slices.Contains(state.Windows, "cast") })
	const pause, play, next, stop = "󰏤", "󰐊", "󰒭", "󰓛"
	for _, surface := range []string{"remote", "cast"} {
		var last string
		var shows struct{ Texts, Buttons []string }
		says := func(text string) bool {
			return strings.HasPrefix(text, "Playing on JBL Go_3 over Bluetooth")
		}
		for end := time.Now().Add(20 * time.Second); !slices.ContainsFunc(shows.Texts, says) && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if last, err = s.ipc("testShows", surface); err != nil || json.Unmarshal([]byte(last), &shows) != nil {
				continue
			}
		}
		if !slices.ContainsFunc(shows.Texts, says) || !slices.Contains(shows.Texts, "This computer's sound") {
			t.Errorf("the %s window doesn't say where it plays: %s", surface, last)
		}
		for glyph, want := range map[string]bool{stop: true, pause: false, play: false, next: false} {
			if slices.Contains(shows.Buttons, glyph) != want {
				t.Errorf("the %s window: %s is there: %v; %s", surface, glyph, !want, last)
			}
		}
	}
	s.quit()
}

// What YouTube plays on the TV keeps its bar while this computer's sound goes to a speaker: that's on no TV.
func TestSoundOnASpeakerLeavesTheTVsOwnBar(t *testing.T) {
	s := strip(t)
	s.says("tv", `{"playing":{"app":"YouTube","title":"A ferry crosses the sea","state":"playing","position":61,"duration":300}}`)
	s.remote("YouTube's video", func(l looked) bool { return slices.Contains(l.Bars, 300) })
	plays := func(on string) {
		s.says("cast", `{"state":"playing",`+on+`"title":"This computer's sound","live":true,"queue":[{"title":"This computer's sound"}],"index":0,`+
			`"position":0,"duration":0,"bluetooth":{"name":"JBL Go 3","step":"playing","volume":40}}`)
	}
	plays("")
	s.remote("both", func(l looked) bool {
		return l.text("Playing on JBL Go 3 over Bluetooth · live") && slices.Contains(l.Bars, 300)
	})
	plays(`"tv":"living_room",`)
	s.remote("the sound alone, on the TV", func(l looked) bool {
		return l.text("Playing on living room over Bluetooth · live") && !slices.Contains(l.Bars, 300)
	})
	s.quit()
}
