//go:build linux || darwin

package frontend

import (
	"regexp"
	"strings"
	"testing"
)

// What the Mac app does is tested in macos/Tests. These look at its source, for wiring that no test
// there was seen to catch a fault in yet, and go one by one as one is (#864, #792).

func TestMacSpeakerOnlyViews(t *testing.T) {
	for _, test := range []struct {
		file string
		want []string
	}{
		{"PanelView.swift", []string{"DevicePicker()"}},
		{"RemoteView.swift", []string{"SpeakerControls()", "else if store.loaded", "TVRemoteView(menuStore: menuStore)", "DevicePicker(confirmSwitch: true)"}},
		{"BeamApp.swift", []string{`Window("Rimokon remote", id: "remote")`, "store.speakerMode && store.tvs.isEmpty"}},
		{"Store.swift", []string{"SpeakerOutput.statusArgs", "SpeakerOutput.initialSelection", "speakerOutput?.transportArgs", "guard !speakerMode", "guard revision == selectionRevision"}},
	} {
		source := read(t, "macos", "Sources", "Beam", test.file)
		for _, want := range test.want {
			if !wired(source, want) {
				t.Errorf("%s does not wire %s", test.file, want)
			}
		}
	}
	if !strings.Contains(read(t, "macos", "ci-stub", "screenshots.sh"), `wid "Rimokon remote"`) {
		t.Error("Mac CI screenshot title does not match the Remote window")
	}
}

// The outputs offered are the current TV and the speakers: which TV is the current one has its own picker.
func TestMacSpeakerPickerOffersOneTV(t *testing.T) {
	picker := read(t, "macos", "Sources", "Beam", "SpeakerControls.swift")
	if strings.Contains(picker, "ForEach(store.tvs)") {
		t.Error("speaker picker must only offer the current TV, not act as a TV default picker")
	}
}

// Opening a Remote seeds its own speaker choice. A later panel selection must
// not change the output of a running window.
func TestMacSpeakerRemoteOwnsItsSelection(t *testing.T) {
	app := read(t, "macos", "Sources", "Beam", "BeamApp.swift")
	if !wired(app, "RemoteWindow(initialSpeakerID: store.selectedSpeakerID, menuStore: store)") {
		t.Error("the remote uses the shared panel selection")
	}
	remote := read(t, "macos", "Sources", "Beam", "RemoteView.swift")
	if !wired(remote, "StateObject(wrappedValue: Store(initialSpeakerID: initialSpeakerID, pollWhenIdle: false))") {
		t.Error("the remote must own its speaker choice and stop polling when it closes")
	}
	picker := read(t, "macos", "Sources", "Beam", "SpeakerControls.swift")
	if strings.Count(remote, "DevicePicker(confirmSwitch: true)") != 3 ||
		!strings.Contains(picker, `.alert("Switch remote?"`) {
		t.Error("a running Remote must ask before changing rooms")
	}
}

// Leaving the TV branch discards its pipe and its queued editing/pointer state.
// A newly selected TV must never inherit that earlier session.
func TestMacSpeakerSelectionReleasesTVSession(t *testing.T) {
	remote := read(t, "macos", "Sources", "Beam", "RemoteView.swift")
	speakerView, tvView, ok := strings.Cut(remote, "private struct TVRemoteView: View")
	if !ok {
		t.Fatal("TV session is shared across independent outputs")
	}
	if strings.Contains(speakerView, "RemoteSession()") || !strings.Contains(tvView, "RemoteSession()") ||
		!strings.Contains(tvView, "session.stop()") {
		t.Error("TV session must belong only to the TV view and stop when it disappears")
	}
}

// A removed output must stay unavailable until the user explicitly chooses another.
func TestMacMissingSpeakerKeepsChoice(t *testing.T) {
	source := read(t, "macos", "Sources", "Beam", "Store.swift")
	if strings.Contains(source, `Shell.run("beam", SpeakerOutput.statusArgs(nil)`) {
		t.Error("another output is asked for in place of a missing speaker")
	}
	model := read(t, "macos", "Sources", "Beam", "SpeakerOutput.swift")
	if !strings.Contains(model, `["-s", "=" + entry.id]`) ||
		!strings.Contains(model, "if let selected { return selected }") {
		t.Error("speaker identity must remain exact and selected, even if it disappears")
	}
}

// The Cast window should keep its browse state while the panel changes output.
func TestMacCastKeepsSearchDuringSpeakerSwitch(t *testing.T) {
	source := read(t, "macos", "Sources", "Beam", "BeamApp.swift")
	if !wired(source, "if !store.loaded && store.tvs.isEmpty") {
		t.Error("returning to TV controls can unmount Cast and discard its search")
	}
}

// The new confirmed speaker-to-TV handoff binds a particular TV, even when the
// CLI default changes before the pipe or action is dispatched.
func TestMacSpeakerToTVHandoffPinsTV(t *testing.T) {
	store := read(t, "macos", "Sources", "Beam", "Store.swift")
	for _, want := range []string{"func tvArgs(", `tvArgs(SpeakerOutput.statusArgs(selected) + ["--target"])`} {
		if !wired(store, want) {
			t.Errorf("Store.swift lacks %s", want)
		}
	}
	remote := read(t, "macos", "Sources", "Beam", "RemoteSession.swift")
	for _, want := range []string{`pipeArgs(args)`, `pipeArgs(["tv", "on"])`, `tvArgs(["tv", "youtube", "--stdin"])`, "mayWakeOnPipeOpen", `targetTVID = store?.boundTVID ?? ""`, `pinned(words, to: pipeTVID)`, `pipeTVID = targetProtocol ? (store?.tvID ?? targetTVID) : targetTVID`} {
		if !wired(remote, want) {
			t.Errorf("RemoteSession.swift lacks %s", want)
		}
	}
	pin := read(t, "macos", "Sources", "Beam", "Pin.swift")
	if !strings.Contains(pin, `["-t", "=" + tv]`) {
		t.Error("TV selection must use exact names")
	}
}

var (
	selfDot = regexp.MustCompile(`\bself\.`)
	// The two sides of a comparison, or of an "and" or "or"
	sides = regexp.MustCompile(`([\w.?!()"]+) (==|!=|&&|\|\|) ([\w.?!()"]+)`)
)

// wired says whether the source has the code wanted, also when "self." is written or left out, or two
// operands have swapped places.
func wired(source, want string) bool {
	source, want = selfDot.ReplaceAllString(source, ""), selfDot.ReplaceAllString(want, "")
	if strings.Contains(source, want) {
		return true
	}
	for _, at := range sides.FindAllStringSubmatchIndex(want, -1) {
		if strings.Contains(source, want[:at[2]]+want[at[6]:at[7]]+" "+want[at[4]:at[5]]+" "+want[at[2]:at[3]]+want[at[7]:]) {
			return true
		}
	}
	return false
}

func TestWiredAllowsHarmlessRewrites(t *testing.T) {
	const want = `guard tvAudioTarget == target, !hasSonos else`
	for source, ok := range map[string]bool{
		`guard tvAudioTarget == target, !hasSonos else { return }`:      true,
		`guard self.tvAudioTarget == target, !self.hasSonos else {`:     true,
		`guard target == tvAudioTarget, !hasSonos else { return }`:      true,
		`guard target == self.tvAudioTarget, !hasSonos else { return }`: true,
		`guard tvAudioTarget != target, !hasSonos else { return }`:      false,
		`guard tvAudioTarget == target, hasSonos else { return }`:       false,
		`guard !hasSonos else { return }`:                               false,
	} {
		if wired(source, want) != ok {
			t.Errorf("%q: %v", source, !ok)
		}
	}
	if !wired("if store.tvs.isEmpty && self.store.speakerMode {", "store.speakerMode && store.tvs.isEmpty") {
		t.Error("swapped sides of an and")
	}
}
