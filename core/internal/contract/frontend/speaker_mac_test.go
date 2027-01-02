//go:build linux || darwin

package frontend

import (
	"regexp"
	"strings"
	"testing"
)

// What the Mac app does is tested in macos/Tests. These look at its source, for what no test there can
// show (#864, #792). The first is how BeamApp puts its windows together: the tests open them one by one.
func TestMacAppsWindows(t *testing.T) {
	app := read(t, "macos", "Sources", "Beam", "BeamApp.swift")
	for want, why := range map[string]string{
		`Window("Rimokon remote", id: "remote")`:                                    "the remote's window has another title",
		"store.speakerMode && store.tvs.isEmpty":                                    "the Cast window doesn't know a home with speakers alone",
		"RemoteWindow(initialSpeakerID: store.selectedSpeakerID, menuStore: store)": "the remote doesn't open with the panel's speaker",
		"if !store.loaded && store.tvs.isEmpty":                                     "going back to a TV can take the Cast window's search away",
		"Caster(store: store)":                                                      "a command of the Cast window leaves the last one's error in the panel, as that has another store",
	} {
		if !wired(app, want) {
			t.Errorf("%s: no %s", why, want)
		}
	}
	if !strings.Contains(read(t, "macos", "ci-stub", "screenshots.sh"), `wid "Rimokon remote"`) {
		t.Error("CI's pictures look for the remote's window by another title")
	}
}

// Taking one of these out changes nothing that can be seen: each is a second guard.
func TestMacRemotesSecondGuards(t *testing.T) {
	session := read(t, "macos", "Sources", "Beam", "RemoteSession.swift")
	for want, why := range map[string]string{
		"private func ended(_ code: Int32, _ reason: String) {\n        discardInput()": "a held key's next beat finds the pipe gone, and lets go too",
		"pipe === press.pipe":    "a new pipe has let go of the key already",
		"wanted && pipeReady":    "a pipe that's not wanted any more isn't ready either",
		`pipeArgs(["tv", "on"])`: "it runs only where no TV is bound, and names none there",
	} {
		if !wired(session, want) {
			t.Errorf("the remote's session has no %s (%s)", want, why)
		}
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
