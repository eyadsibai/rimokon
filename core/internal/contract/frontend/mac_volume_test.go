//go:build linux || darwin

package frontend

import "testing"

// The native Mac suite runs the app's Store and RemoteSession against the LG simulator. These look at
// the source, for what no test there was seen to catch a fault in yet (#864).
func TestMacPipeVolumeWiring(t *testing.T) {
	session := read(t, "macos", "Sources", "Beam", "RemoteSession.swift")
	for _, want := range []string{"wanted && pipeReady", "pipeReady &&", "audioTarget = nil"} {
		if !wired(session, want) {
			t.Errorf("the Mac pipe lacks %s", want)
		}
	}
	if !wired(read(t, "macos", "Sources", "Beam", "Store.swift"), "audioTarget != previousAudioTarget") {
		t.Error("a status from another address doesn't end what waited for the one before")
	}
}
