//go:build linux

package caster

import (
	"bytes"
	"testing"
	"time"
)

// A broadcast that's stopped while the TV asks who's watching doesn't go on telling its YouTube to play.
func TestBroadcastStoppedWhileTheTVAsks(t *testing.T) {
	a := newAskingLG(t, "0.4") // the command would go on for half a minute by itself
	waits := func() (running bool) {
		for _, command := range a.processCommands() {
			running = running || bytes.Contains(command, []byte("\x00youtube\x00"))
		}
		return running
	}
	a.broadcast()
	if !waits() {
		t.Error("rimokon youtube doesn't run")
	}
	stopped := time.Now()
	a.ok("stop")
	equal(t, a.groupStates(object{"living": "stopped"})["living"]["waits_for"], nil)
	a.Until("rimokon youtube to end", func() bool { return !waits() })
	if took := time.Since(stopped); took > 15*time.Second {
		t.Errorf("it ended %v after the stop", took)
	}
	if s, loads := a.now(); len(s.Lounge.Picker) == 0 || len(s.Keys) != 0 || loads != 0 {
		t.Errorf("YouTube is %+v; the TV got the keys %q and %q", *s.Lounge, s.Keys, s.DLNA.Actions)
	}
}
