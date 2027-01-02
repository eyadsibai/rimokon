//go:build linux || darwin

package web

import (
	"testing"
	"time"
)

// An app's button while a Samsung TV is off: the page's command wakes the TV, waits for it to come on, and opens
// the app (#270).
func TestAnAppOnASleepingTV(t *testing.T) {
	w, tv := onSamsung(t, "RIMOKON_TEST_NO_WOL=1") // (the wake packet is made, not sent)
	w.statusWithApps()
	must(t, tv.Set(object{"power": "standby"}))
	asked := tv.InfoAsks()
	go func() {
		for tv.InfoAsks() < asked+3 && t.Context().Err() == nil { // the command has found it off, and waits
			time.Sleep(20 * time.Millisecond)
		}
		tv.Set(object{"power": "on"})
	}()
	jsonEqual(t, w.api("app", object{"app": "3201907018807"}), successful(nil))
	if got := tv.State().Launches; len(got) != 1 || got[0].AppID != "3201907018807" {
		t.Errorf("the TV opened %v", got)
	}
}
