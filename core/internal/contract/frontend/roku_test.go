//go:build linux || darwin

package frontend

import (
	"strings"
	"testing"
)

// A Roku has a remote and an app picker but can't report a volume level or accept a cast. What the Linux
// windows and the widget show for it is seen in them, as for every kind (TestTheWindowsShowWhatEachKindOfTVCanDo
// in linuxapp, TestPanel_ShowsWhatEachKindOfTVCanDo in plugin).
func TestMacRokuRemoteControls(t *testing.T) {
	for _, app := range []struct{ file, want string }{
		{"Store.swift", `!tv.can("level")`},
		{"Store.swift", `["vol", delta > 0 ? "up" : "down"]`},
		{"Store.swift", `controlOnly: !$0.can("cast")`},
		{"PanelView.swift", "store.stepVolumeOnly"},
		{"RemoteView.swift", "store.stepVolumeOnly"},
		{"CastView.swift", `!$0.controlOnly`},
		// but for a YouTube link, which opens in its own app
		{"CastView.swift", `forYouTube && $0.opensYouTube`},
		{"Store.swift", `opensYouTube: $0.bool("can_cast_youtube")`},
		// The whole name: a short one may be the start of another's
		{"Caster.swift", `castTo.map { "=" + $0 }`},
	} {
		if !strings.Contains(read(t, "macos", "Sources", "Beam", app.file), app.want) {
			t.Errorf("%s misses %q", app.file, app.want)
		}
	}
}
