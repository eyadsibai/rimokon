//go:build linux

package linuxapp

import (
	"strings"
	"testing"
)

// An app opens by OK on the TV's Home: the line under the TV's name follows when the box above the touchpad does, which
// then searches that app, and not with the next look at the TV.
func TestTheRemoteNamesAnAppAsItOpens(t *testing.T) {
	t.Parallel()
	s := closedControls(t, fakeStatus, func(cast string) string { return cast })
	s.edit("Service.qml", "fastPolling ? 5", "fastPolling ? 5000") // the next look is far away
	s.start("remote")
	s.waitFor("connection", func(state appState) bool { return state.Connected })
	s.sees("remote", "the TV's Home", func(l looked) bool { return l.text("TV on · Home") })

	s.write("status.json", replaceOne(t, fakeStatus, `"app":"com.webos.app.home","app_builtin":"home"`, `"app":"cdp-30","app_name":"Plex"`), 0600)
	s.says("tv", `{"grid":"Plex"}`)
	s.sees("remote", "Plex", func(l looked) bool { return l.text("TV on · Plex") })
	s.write("status.json", fakeStatus, 0600)
	s.says("tv", `{"grid":""}`)
	s.sees("remote", "the TV's Home again", func(l looked) bool { return l.text("TV on · Home") })

	asked := strings.Count(s.calls(), "status --json")
	s.says("tv", `{"grid":""}`)
	s.says("tv", `{"volume":13,"muted":false}`)
	s.sees("remote", "the volume", func(l looked) bool { return l.text("13") })
	if again := strings.Count(s.calls(), "status --json"); again != asked {
		t.Errorf("nothing changed, and it looked %d times more", again-asked)
	}
	s.quit()
}
