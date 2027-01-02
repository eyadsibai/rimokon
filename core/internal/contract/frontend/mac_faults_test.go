//go:build linux || darwin

package frontend

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// macFault is one change planted in a copy of the app (#792). caught is the case of macos/Tests/AppTests that has to fail with
// it; "" is a change of nothing that the app does, and no case may fail.
type macFault struct{ what, file, old, now, caught string }

const (
	listed   = "the list of keys"
	named    = "the keys that the buttons name"
	switched = "the keys of the switch and the slider"
	stepped  = "a TV that takes its volume in steps"
	windowed = "why, in the remote's window"
	whyNot   = "why a TV can't be controlled"
	ended    = "an error until the next action"
	again    = "the apps asked for again"
	jumped   = "a jump where there can be one"
	folders  = "a media server's folders"
	chosen   = "the file chooser"
	given    = "what goes on stdin"
	talked   = "talking to a TV"
	linked   = "a YouTube link for a Roku"
)

// The places that more than one fault is planted in
const (
	infoKey     = `case "i" where session.connected && session.tvInfo: session.key("INFO")`
	roundKey    = `help: "Keyboard shortcuts (?)") { toggleHelp() }`
	stale       = `(!appsChecked && reachable && !appsMadeReachable)`
	seekable    = `active && !status.waiting && !status.live`
	whyShown    = "            if !caster.error.isEmpty {\n                Text(caster.error).font(.caption)"
	disabledToo = "\n                        .disabled(!caster.canSeek)"
)

// remoteFaults are for the keys and the volume in RemoteTests.swift.
var remoteFaults = []macFault{
	{"? opens nothing", "RemoteView.swift", `if chars == "?" { toggleHelp(); return true }`, `if chars == "?" { return true }`, listed},
	{"the round i is the TV's Info", "RemoteView.swift", roundKey, strings.Replace(roundKey, "toggleHelp()", `session.key("INFO")`, 1), listed},
	{"the key i opens the list", "RemoteView.swift", infoKey, `case "i": toggleHelp()`, listed},
	{"the key i goes to a TV without Info", "RemoteView.swift", infoKey, strings.Replace(infoKey, " && session.tvInfo", "", 1), listed},
	{"the list has Info for every TV", "RemoteView.swift", `(tvInfo ? [("i", "TV info")] : [])`, `[("i", "TV info")]`, listed},
	{"the list never has Info", "RemoteView.swift", `tvInfo: session.connected && session.tvInfo`, `tvInfo: false`, listed},
	{"Esc leaves the list open", "RemoteView.swift", `if showHelp { showHelp = false; if event.keyCode == 53 { return true } }`, `if showHelp && event.keyCode == 53 { return true }`, listed},

	{"Up doesn't name its key", "RemoteView.swift", `help: "Up (↑)"`, `help: "Up"`, named},
	{"OK doesn't name its key", "RemoteView.swift", `help: "OK (Return)"`, `help: "OK"`, named},
	{"Home names another key", "RemoteView.swift", `help: "Home (h)"`, `help: "Home (Home)"`, named},
	{"Back names no key", "RemoteView.swift", `help: "Back (Delete)"`, `help: "Back"`, named},
	{"the left arrow is right", "RemoteView.swift", `case 123: press("LEFT")`, `case 123: press("RIGHT")`, named},
	{"Delete is Home", "RemoteView.swift", `case 51: press("BACK")`, `case 51: press("HOME")`, named},
	{"the TV's volume up has no tip", "RemoteView.swift", `help: "TV volume up", flat`, `flat`, named},
	{"play and pause the wrong way round", "RemoteView.swift", `session.paused ? "Play (Space)" : "Pause (Space)"`, `session.paused ? "Pause (Space)" : "Play (Space)"`, named},
	{"Space does nothing", "RemoteView.swift", `case 49: session.playPause()`, `case 49: break`, named},
	{"mute doesn't say what it does", "RemoteView.swift", `.help(store.muted ? "Unmute (m)" : "Mute (m)")`, `.help("Mute (m)")`, named},
	{"m does nothing", "RemoteView.swift", `case "m": store.toggleMute()`, `case "m": break`, named},

	{"the switch doesn't name its key", "RemoteView.swift", `.help(store.tvOn ? "Turn the TV off (p)" : "Turn the TV on (p)")`, `.help(store.tvOn ? "Turn the TV off" : "Turn the TV on")`, switched},
	{"the slider doesn't name its keys", "RemoteView.swift", `.help("Volume (+ / −)")`, `.help("Volume")`, switched},
	{"p only turns it off", "RemoteView.swift", `case "p": store.setPower(!store.tvOn)`, `case "p": store.setPower(false)`, switched},
	{"+ and - the wrong way round", "RemoteView.swift", `case "+", "=": store.nudgeVolume(5)`, `case "+", "=": store.nudgeVolume(-5)`, switched},

	{"a slider for every TV", "Store.swift", `volumeSteps = !tv.can("level") && tv.str("backend") != "cec"`, `volumeSteps = false`, stepped},
	{"steps the wrong way round", "Store.swift", `["vol", delta > 0 ? "up" : "down"]`, `["vol", delta > 0 ? "down" : "up"]`, stepped},
	{"a slider for a Roku in the panel", "PanelView.swift", `if store.stepVolumeOnly {`, `if store.stepVolumeOnly && false {`, stepped},
	{"a slider for a Roku in the remote", "RemoteView.swift", `if store.stepVolumeOnly {`, `if store.stepVolumeOnly && false {`, stepped},
	{"a look at a Roku's screen", "RemoteView.swift", `if !cec && !store.controlOnly {`, `if !cec {`, stepped},
	{"a cast to a Roku", "Store.swift", `controlOnly: !$0.can("cast")`, `controlOnly: false`, stepped},
	{"the Cast window takes any TV", "CastView.swift", `$0.kind != "cec" && !$0.controlOnly`, `$0.kind != "cec"`, stepped},

	// What other branches brought: a microphone key for a TV that listens, and a YouTube link for a Roku
	{"the list never has the microphone key", "RemoteView.swift", `listens: session.listens)`, `listens: false)`, listed},
	{"the list has the microphone key for every TV", "RemoteView.swift", `return listens ? known +`, `return true ? known +`, listed},
	{"the microphone key names no key", "RemoteView.swift", `help: RemoteSession.Talk.help + " (v)"`, `help: RemoteSession.Talk.help`, talked},
	{"VoiceOver can only tap the microphone key", "RemoteView.swift", `{ session.toggleTalk() }`, `{ session.key("VOICE") }`, talked},
	{"v does nothing", "RemoteView.swift", `case "v" where session.listens: press("VOICE")`, `case "v" where session.listens: break`, talked},
	{"nothing says that the TV listens", "RemoteView.swift", `.overlay { if let talk = session.talk { TalkNote(talk: talk) } }`, ``, talked},
	{"no Roku for a YouTube link", "CastView.swift", ` || (forYouTube && $0.opensYouTube)`, ``, linked},
	{"the app doesn't know that a Roku opens YouTube", "Store.swift", `opensYouTube: $0.bool("can_cast_youtube")`, `opensYouTube: false`, linked},

	{"a round i that says self", "RemoteView.swift", roundKey, strings.Replace(roundKey, "toggleHelp()", "self.toggleHelp()", 1), ""},
}

// errorFaults are for the rest of RemoteTests.swift, and for a case that AppTests.swift had before.
var errorFaults = []macFault{
	{"a key leaves the error", "RemoteSession.swift", "        store?.newAction()\n        pipe?.write(line)\n", "        pipe?.write(line)\n", ended},
	{"a search leaves the error", "RemoteSession.swift", "        store?.newAction()\n        ytResults = []\n        ytStatus = \"Searching YouTube…\"\n", "        ytResults = []\n        ytStatus = \"Searching YouTube…\"\n", ended},
	{"a search on the TV leaves the error", "RemoteSession.swift", "        store?.newAction()\n        search?.stop()\n", "        search?.stop()\n", ended},
	{"a video leaves the error", "RemoteSession.swift", "        store?.newAction()\n        linkRun += 1\n        let run = linkRun\n        ytStatus = status\n", "        linkRun += 1\n        let run = linkRun\n        ytStatus = status\n", ended},
	{"a link leaves the error", "RemoteSession.swift", "            store?.newAction()\n            linkRun += 1\n            let run = linkRun\n", "            linkRun += 1\n            let run = linkRun\n", ended},
	{"a link without a video leaves the error", "RemoteSession.swift", "            store?.newAction()\n            linkRun += 1   //", "            linkRun += 1   //", ended},
	{"a button of the cast leaves the error", "Caster.swift", "        store.newAction()\n        error = \"\"\n        Task {\n", "        error = \"\"\n        Task {\n", ended},
	{"a file that can't be cast leaves the error", "Caster.swift", "            store.newAction()\n            error = \"A file name", "            error = \"A file name", ended},
	{"a video from the Cast window leaves the error", "Caster.swift", "        store.newAction()\n        error = \"\"\n        ytStatus = ", "        error = \"\"\n        ytStatus = ", ended},
	{"a look at the screen leaves the error", "RemoteView.swift", "                    store.newAction()\n                    Shell.fire(\"rimokon\", store.tvArgs([\"tv\", \"peek\"])", "                    Shell.fire(\"rimokon\", store.tvArgs([\"tv\", \"peek\"])", ended},

	{"the apps of a TV that was away stay unasked", "Store.swift", stale, "false", again},
	{"the apps are asked for with each status", "Store.swift", stale, "(!appsChecked && reachable)", again},
	{"a TV that's away is asked for its apps", "Store.swift", stale, "(!appsChecked && !appsMadeReachable)", again},
	{"a list asked for meanwhile is forgotten", "Store.swift", `if force { forcePending = true }; return`, `return`, again},
	{"a list asked for meanwhile isn't made", "Store.swift", `defer { if again { refreshApps(force: true) } }`, `_ = again`, again},

	// The case is older; its test of the source is what it replaces
	{"the status line doesn't say why", "Store.swift", "        if let why { return why.line }\n", "", whyNot},
	{"the reason is never one that it knows", "Store.swift", `WhyNot(rawValue: tv.str("reason")) ?? WhyNot.other`, `WhyNot.other`, whyNot},
	{"a remote doesn't say why", "RemoteSession.swift", "        if !connected, let why = store.why, why != .other || error.isEmpty { return store.statusLine }\n", "", whyNot},
	{"the remote's window says what the panel does", "RemoteView.swift", `Text(session.line(store))`, `Text(store.statusLine)`, windowed},
	{"the remote's window says nothing", "RemoteView.swift", `Text(session.line(store))`, `Text("")`, windowed},
}

// castFaults are for CastWindowTests.swift.
var castFaults = []macFault{
	{"a jump in a queue that waits", "Caster.swift", seekable, `active && !status.live`, jumped},
	{"a jump in a live cast", "Caster.swift", seekable, `active && !status.waiting`, jumped},
	{"no jump at all", "Caster.swift", seekable, `false`, jumped},
	{"the bar is there while the queue waits", "CastView.swift", `if caster.canSeek && caster.duration > 0 {`, `if caster.duration > 0 {`, jumped},
	{"the way back stays on while the queue waits", "CastView.swift", `["seek", "-10"]) }` + disabledToo, `["seek", "-10"]) }`, jumped},
	{"the way on stays on while the queue waits", "CastView.swift", `["seek", "+10"]) }` + disabledToo, `["seek", "+10"]) }`, jumped},

	{"a media server is asked for what's new", "Caster.swift", `let browse = browsingDLNA && q.isEmpty`, `let browse = false`, folders},
	{"a folder is a film", "Caster.swift", `container = r.str("type") == "container"`, `container = false`, folders},
	{"every page is the first", "Caster.swift", `"--offset", String(pageOffset)]`, `"--offset", "0"]`, folders},
	{"the next page isn't read", "Caster.swift", `nextOffset = (page?["next_offset"] as? NSNumber)?.intValue`, `nextOffset = nil`, folders},
	{"every folder is the first", "Caster.swift", `let parent = pages.last?.id ?? "0"`, `let parent = "0"`, folders},
	{"the way back goes to the first page", "Caster.swift", "                pageOffset = parent.offset\n", "                pageOffset = 0\n", folders},
	{"no buttons for a media server", "CastView.swift", `if caster.browsingDLNA && trimmedQuery.isEmpty {`, `if false {`, folders},
	{"all in a folder by its name alone", "Caster.swift", `video.container ? "library:" + video.path : video.path`, `video.path`, folders},

	{"the chooser names no songs", "Caster.swift", `"Choose videos or songs to play on the TV"`, `"Choose videos to play on the TV"`, chosen},
	{"the chooser for a broadcast names no songs", "Caster.swift", `"Choose a video or a song to play on the TVs picked"`, `"Choose a video to play on the TVs picked"`, chosen},
	{"several files for a broadcast", "Caster.swift", `panel.allowsMultipleSelection = !broadcasting`, `panel.allowsMultipleSelection = true`, chosen},
	{"a folder for a broadcast", "Caster.swift", `panel.canChooseDirectories = !broadcasting`, `panel.canChooseDirectories = true`, chosen},
	{"the chosen files go nowhere", "Caster.swift", `cast(["play"] + broadcastArgs, panel.urls.map(\.path))`, `_ = panel.urls`, chosen},

	{"files in the arguments", "Caster.swift", `command(args + ["--stdin"], input: targets.joined(separator: "\n") + "\n")`, `command(args + targets)`, given},
	{"a search in the arguments", "Caster.swift", `["library", "search", "--json", "--library", name, "--stdin"]`, `["library", "search", "--json", "--library", name, q]`, given},
	{"a name with a line break is cast", "Caster.swift", `$0 == "\n" || $0 == "\r"`, `$0 == "\0"`, given},
	{"Windows' line break is missed", "Caster.swift", `path.unicodeScalars.contains { $0 == "\n" || $0 == "\r" }`, `path.contains { $0 == "\n" || $0 == "\r" }`, given},
	{"why isn't said with a film on", "CastView.swift", whyShown, strings.Replace(whyShown, "!caster.error.isEmpty", "!caster.error.isEmpty && caster.title.isEmpty", 1), given},
	{"why isn't said with nothing on", "CastView.swift", whyShown, strings.Replace(whyShown, "!caster.error.isEmpty", "!caster.error.isEmpty && !caster.title.isEmpty", 1), given},

	{"the library's name by another name", "Caster.swift", `let asked = libAsked, name = source`, `let asked = libAsked, name = self.source`, ""},
}

// faulty is a copy of the app's sources with one fault in it.
func faulty(t *testing.T, f macFault) string {
	t.Helper()
	dir := t.TempDir()
	files, err := filepath.Glob(filepath.Join(contract.Repo("macos", "Sources", "Beam"), "*.swift"))
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, file := range files {
		text := written(t, file)
		if filepath.Base(file) == f.file {
			if n := strings.Count(text, f.old); n != 1 || f.old == f.now {
				t.Fatalf("%s: its place is in %s %d times", f.what, f.file, n)
			}
			text = strings.Replace(text, f.old, f.now, 1)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(file)), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Each fault has its place in the app as it is now, and a case with the name that has to catch it.
func TestMacFaultsApply(t *testing.T) {
	cases := read(t, "macos", "Tests", "AppTests", "AppTests.swift")
	for _, f := range slices.Concat(remoteFaults, errorFaults, castFaults) {
		t.Run(f.what, func(t *testing.T) {
			faulty(t, f)
			if f.caught != "" && !strings.Contains(cases, `("`+f.caught+`", `) {
				t.Errorf("no case is called %q", f.caught)
			}
		})
	}
}
