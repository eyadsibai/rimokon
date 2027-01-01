//go:build linux || darwin

package frontend

import "testing"

// The hosted Mac exercises the state machine against the Swift session. On
// both platforms check that the native view actually hooks all cancellation
// paths, including those that do not generate a mouse-up or key-up.
func TestMacRemoteHoldEvents(t *testing.T) {
	view := read(t, "macos", "Sources", "Beam", "RemoteView.swift")
	session := read(t, "macos", "Sources", "Beam", "RemoteSession.swift")
	for _, want := range []string{
		"matching: [.keyDown, .keyUp]", "event.type == .keyUp", "event.isARepeat",
		"NSWindow.didResignKeyNotification", "NSApplication.willTerminateNotification",
		"onChange(of: typing)", "session.cancelHold()", "override func mouseDragged(",
		"override func mouseUp(", "override func mouseDown(",
	} {
		if !wired(view, want) {
			t.Errorf("Mac remote is missing %s", want)
		}
	}
	for _, want := range []string{"func stop() {\n        cancelHold()", "private func ended(_ code: Int32, _ reason: String) {\n        cancelHold()", "pipe ===", "cancelHold()"} {
		if !wired(session, want) {
			t.Errorf("Mac remote session lacks %s", want)
		}
	}
}
