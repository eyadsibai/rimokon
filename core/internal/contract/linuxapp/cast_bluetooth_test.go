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

// onASpeaker is what the caster says of this computer's sound on a Bluetooth speaker.
const onASpeaker = `{"state":"playing","title":"This computer's sound","src":"desktop","kind":"desktop","mode":"bluetooth","live":true,"stop_only":true,` +
	`"index":0,"position":0,"duration":0,"queue":[{"title":"This computer's sound","src":"desktop","kind":"desktop"}],` +
	`"bluetooth":{"name":"JBL Go_3","step":"playing","volume":40}}`

// This computer's sound over Bluetooth: both windows say where it plays, and have one button for it, which
// stops it. Pausing is for the player here. So it is for whatever the caster says goes only with stop.
func TestSoundOverBluetoothIsOnlyStopped(t *testing.T) {
	for name, c := range map[string]struct{ plays, says string }{
		"over Bluetooth": {onASpeaker, "Playing on JBL Go_3 over Bluetooth"},
		"something else": {strings.Replace(onASpeaker, `"bluetooth":{"name":"JBL Go_3","step":"playing","volume":40}`, `"bluetooth":null`, 1), "Playing on the TV"},
	} {
		t.Run(name, func(t *testing.T) { onlyStops(t, c.plays, c.says) })
	}
}

func onlyStops(t *testing.T, plays, where string) {
	t.Helper()
	s := newSmoke(t)
	s.copyApp()
	s.write("cast", replaceOne(t, fakeCast, `  watch) echo '{"state":"idle","queue":[],"index":-1,"position":0,"duration":0}';`, `  watch) cat "$HOME/plays.json";`), 0755)
	s.write("plays.json", plays+"\n", 0600)
	const needle = "    function state(): string {"
	shell := filepath.Join(s.app, "shell.qml")
	b, err := os.ReadFile(shell)
	if err != nil || strings.Count(string(b), needle) != 1 {
		t.Fatalf("shell.qml: %v, or not one %q", err, needle)
	}
	// What a window shows, by its texts, and by the glyphs of the buttons that work. Not those with words beside the glyph:
	// a scene's button can have the sign for play too.
	if err := os.WriteFile(shell, []byte(strings.Replace(string(b), needle, `    function testShows(surface: string): string {
      let win = surface === "cast" ? casterLoader.item : remoteLoader.item
      if (!win) return "{}"
      if (surface === "remote") win.tab = "cast"
      let found = { texts: [], buttons: [] }
      let look = function(item) {
        if (!item.visible) return
        if (item.iconText) { if (item.enabled && !item.text) found.buttons.push(item.iconText) }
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
			return strings.HasPrefix(text, where)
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

// The caster's keys do no more than its buttons: the space bar doesn't ask for a pause that would be refused.
func TestNoKeyPausesSoundOverBluetooth(t *testing.T) {
	t.Parallel()
	s := newPerson(t, fakeStatus)
	s.at = "cast"
	s.opens()
	s.says("cast", onASpeaker)
	s.sees("cast", "where it plays", func(l looked) bool { return l.text("Playing on JBL Go_3 over Bluetooth · live") })
	s.types("↓ Space ← →") // the first one only leaves the box
	s.does("↓ Space ← →", deed{})
	s.types("s")
	s.does("s", deed{runs: "cast stop"})
}

// This computer's sound has no title of its own, so each window says what it is in the app's language (#279).
func TestTheWindowsNameThisComputersSound(t *testing.T) {
	t.Parallel()
	s := newControls(t, "LANGUAGE=ar")
	s.one("testPress", "remote", appWords(t, "ar")["remote.tab.cast"].(string))
	s.says("cast", `{"state":"playing","title":"This computer's sound","src":"desktop","kind":"desktop","mode":"stream","live":true,"index":0,"position":0,"duration":0,`+
		`"queue":[{"title":"This computer's sound","src":"desktop","kind":"desktop"},{"title":"Harbour.mp4","src":"/v/a.mp4","kind":"file"}]}`)
	for _, surface := range []string{"cast", "remote"} {
		l := s.sees(surface, "this computer's sound, in Arabic", func(l looked) bool { return l.text("صوت هذا الحاسوب") })
		if l.text("This computer's sound") {
			t.Errorf("the %s window has it in English too: %q", surface, l.Texts)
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
		s.says("cast", `{"state":"playing",`+on+`"title":"This computer's sound","live":true,"stop_only":true,"queue":[{"title":"This computer's sound"}],"index":0,`+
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
