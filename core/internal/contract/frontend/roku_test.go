//go:build linux || darwin

package frontend

import (
	"regexp"
	"strings"
	"testing"
)

// A Roku has a remote and an app picker but can't report a volume level or accept a cast.
func TestRokuRemoteControls(t *testing.T) {
	for _, parts := range [][]string{{".config", "omarchy", "plugins", "eyad.rimokon", "Service.qml"}, {"apps", "linux", "Service.qml"}} {
		source := read(t, parts...)
		if kinds := regexp.MustCompile(`(tv|t)\.(backend|kind) [!=]== "\w+"|"roku"`).FindAllString(source, -1); kinds != nil {
			t.Errorf("%v chooses controls by brand instead of driver capabilities: %q", parts, kinds)
		}
		for _, want := range []string{"hasSonos ? sonos.can_level", "tvs.map(function(t)", "function nudgeVolume"} {
			if !strings.Contains(source, want) {
				t.Errorf("%v needs %q", parts, want)
			}
		}
		if !strings.Contains(source, `tvCan("level")`) && !strings.Contains(source, "tv.can_level") {
			t.Errorf("%v doesn't go by whether the TV takes a level", parts)
		}
	}
	for _, app := range []struct{ file, want string }{
		{"Store.swift", `!tv.can("level")`},
		{"Store.swift", `["vol", delta > 0 ? "up" : "down"]`},
		{"Store.swift", `controlOnly: !$0.can("cast")`},
		{"PanelView.swift", "store.stepVolumeOnly"},
		{"RemoteView.swift", "store.stepVolumeOnly"},
		{"CastView.swift", `!$0.controlOnly`},
	} {
		if !strings.Contains(read(t, "macos", "Sources", "Beam", app.file), app.want) {
			t.Errorf("%s misses %q", app.file, app.want)
		}
	}
	if !strings.Contains(read(t, "apps", "linux", "RemoteWindow.qml"), "remoteOnly: !svc.tvCasts") {
		t.Error("remote offers casting for a control-only device")
	}
	if !strings.Contains(read(t, "apps", "linux", "CastWindow.qml"), "svc.castableTvs") {
		t.Error("broadcast picker offers Roku")
	}
}
