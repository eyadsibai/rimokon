//go:build linux || darwin

package frontend

import (
	"strings"
	"testing"
)

// The Mac app says that a TV isn't paired where it would say that it can't reach it (#884), in the
// remote's window too, whose own error says less.
func TestMacSaysTheTVIsntPaired(t *testing.T) {
	store := read(t, "macos", "Sources", "Beam", "Store.swift")
	says, unreachable := strings.Index(store, `if notPaired { return "Not paired: run rimokon pair" }`), strings.Index(store, "if !reachable {")
	if says < 0 || unreachable < says {
		t.Error("the status line doesn't say it first")
	}
	if !strings.Contains(store, `notPaired = tv["paired"] as? Bool == false`) {
		t.Error("it isn't read from the status")
	}
	if !strings.Contains(read(t, "macos", "Sources", "Beam", "RemoteSession.swift"), "if store.notPaired && !connected { return store.statusLine }") ||
		!strings.Contains(read(t, "macos", "Sources", "Beam", "RemoteView.swift"), "Text(session.line(store))") {
		t.Error("the remote's window doesn't say it")
	}
}
