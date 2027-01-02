package ci

import (
	"os"
	"strings"
	"testing"
)

func remoteSource(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile("../../../" + path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func remoteExpects(t *testing.T, source string, snippets ...string) {
	t.Helper()
	for _, snippet := range snippets {
		if !strings.Contains(source, snippet) {
			t.Errorf("missing remote shortcut wiring %q", snippet)
		}
	}
}

// The Mac remote's keys, and what it says of them. (The Linux remote's are pressed in its window: the linuxapp contracts.)
func TestMacShortcutHelpUsesInfoButton(t *testing.T) {
	mac := remoteSource(t, "macos/Sources/Beam/RemoteView.swift")
	remoteExpects(t, mac,
		`RoundKey(symbol: "info.circle", help: "Keyboard shortcuts (?)") { toggleHelp() }`,
		`if chars == "?" { toggleHelp(); return true }`,
		`case "i" where session.connected && session.tvInfo: session.key("INFO")`,
		`tvInfo ? [("i", "TV info")] : []`,
		`tvInfo: session.connected && session.tvInfo`,
	)
	if strings.Contains(mac, `RoundKey(symbol: "info.circle", help: session.tvInfo`) {
		t.Error("the Mac Info button must open help on every TV")
	}
}

// The microphone key, and v, are only there for a TV that listens (#188). How they work is in the app's own tests.
func TestMacHelpSaysHowToTalk(t *testing.T) {
	remoteExpects(t, remoteSource(t, "macos/Sources/Beam/RemoteView.swift"),
		`case "v" where session.listens: press("VOICE")`,
		`if session.listens {`,
		`RemoteSession.Talk.help + " (v)"`,
		`listens: session.listens)`,
		`[("v", RemoteSession.Talk.help)]`,
		`if let talk = session.talk { TalkNote(talk: talk) }`,
	)
}

func TestMacHoverShowsActualShortcuts(t *testing.T) {
	mac := remoteSource(t, "macos/Sources/Beam/RemoteView.swift")
	remoteExpects(t, mac,
		`help: "Up (↑)"`, `help: "Down (↓)"`, `help: "Left (←)"`, `help: "Right (→)"`,
		`help: "OK (Return)"`, `help: "Home (h)"`, `help: "Back (Delete)"`,
		`.help(store.tvOn ? "Turn the TV off (p)" : "Turn the TV on (p)")`,
		`.help(store.muted ? "Unmute (m)" : "Mute (m)")`,
		`.help("Volume (+ / −)")`,
		`help: session.paused ? "Play (Space)" : "Pause (Space)"`,
		`help: "TV volume down"`, `help: "Mute the TV"`, `help: "TV volume up"`,
	)
}
