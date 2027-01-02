//go:build linux || darwin

package androidtv

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
	"github.com/eyadsibai/rimokon/core/internal/sim/recorder"
)

// aMac is whether what's said comes from Rimokon Sound, a small app inside the Rimokon app (#188). On a Mac the tests of
// talking go that way: macOS's open and that app are stand-ins there too (sim/recorder). The real one has a test of its own
// (TestMacMicrophoneApp).
const aMac = runtime.GOOS == "darwin"

const macSound = "Rimokon.app/Contents/Helpers/Rimokon Sound.app"

// has gives this computer these recorders. A Mac has its own in their place.
func (h *home) has(recorders []string) {
	h.t.Helper()
	switch {
	case !aMac:
		for _, name := range recorders {
			h.Install(name)
		}
	case recorders != nil:
		h.Install("open")
		must(h.t, os.MkdirAll(h.Path("Applications", macSound), 0o700))
	default:
		if _, err := os.Stat("/Applications/" + macSound); err == nil {
			h.t.Skip("this Mac has the Rimokon app")
		}
	}
}

// losesRecorders takes them away again.
func (h *home) losesRecorders() {
	h.t.Helper()
	if aMac {
		must(h.t, os.RemoveAll(h.Path("Applications")))
		return
	}
	must(h.t, os.Remove(h.Path("bin/pw-record")))
}

// ofLinux skips what's set for one of Linux's recorders alone (MIC_STUB_X) on a Mac.
func ofLinux(t *testing.T, env string) {
	t.Helper()
	if aMac && (strings.HasPrefix(env, "MIC_STUB_PIPEWIRE=") || strings.HasPrefix(env, "MIC_STUB_FAILS=")) {
		t.Skip("a Mac has another recorder")
	}
}

// noRecorder is what's said where there's none.
func noRecorder() string {
	if aMac {
		return "recording what you say needs the Rimokon app in Applications, as new as this rimokon: brew install --cask eyadsibai/tap/rimokon"
	}
	return "recording what you say needs pw-record (PipeWire) or arecord (ALSA). Install one: " + installhint.Recorder.Hint()
}

// pulledOut is what's said when the microphone is, while one talks.
func pulledOut() string {
	if aMac {
		return "the recording ended early: the microphone was disconnected"
	}
	return "the recording ended early: pw-record failed: stream node 57 error: no target node available"
}

// What Rimokon Sound says of itself goes to the person, in the terminal and in the app. The TV isn't asked to listen then.
func TestVoice_WhatRimokonSoundSays(t *testing.T) {
	if !aMac {
		t.Skip("only a Mac has Rimokon Sound")
	}
	const why = "Rimokon Sound may not use the microphone. Allow it in System Settings > Privacy & Security > Microphone, then talk again"
	h := newListener(t, recorder.RimokonSound).with("MIC_STUB_WHY=" + why)
	h.Rimokon("voice").Want(1, "", errf("%s", why))
	p := h.pipeThatTalks()
	p.send("hold VOICE")
	p.expect(talkedOut)
	if e, want := p.finish(), "rimokon: pipe: voice: "+why+"\n"; e != want {
		t.Errorf("stderr %q, want %q", e, want)
	}
	h.wantQuiet()
	h.with("MIC_STUB_WHY=", "MIC_STUB_FAILS=open").Rimokon("voice").Want(1, "", errf("macOS didn't open Rimokon Sound: "+
		"_LSOpenURLsWithCompletionHandler() failed for the application the app with error -10810. Open the Rimokon app once, then try again"))
	h.wantKeys()
	if got := h.recorded(); got != nil {
		t.Errorf("%q recorded", got)
	}
}
