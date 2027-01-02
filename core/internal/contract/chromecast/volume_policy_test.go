//go:build linux || darwin

package chromecast

import (
	"os"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

func TestVolumePolicyChromecast(t *testing.T) {
	h := newCast(t)
	h.ConfigTOML("default='kitchen'\n[tv.kitchen]\nkind='chromecast'\nhost='" + h.sim.Host() + "'\n" + `
[volume_limits]
timezone="UTC"
[volume_limits.tv.kitchen]
quiet_hours=[{from="00:00",to="12:00",max=25},{from="12:00",to="00:00",max=25}]
`)
	h.Rimokon("vol", "26").WantMatch(1, "^$", ".*volume limit is 25 right now.*\n")
	h.wantVolume(30, false)
	h.Rimokon("vol", "down").Want(0, "", "")
	h.Rimokon("vol", "up").WantMatch(1, "^$", ".*volume limit is 25 right now.*\n")
	h.wantVolume(25, false)
	h.sim.Set(map[string]any{"volume": 35, "muted": true})
	h.Rimokon("unmute").WantMatch(1, "^$", ".*volume limit is 25 right now.*\n")
	h.wantVolume(35, true)
}

func TestVolumePolicyChromecastLockUnavailable(t *testing.T) {
	h := newCast(t)
	h.ConfigTOML("default='kitchen'\n[tv.kitchen]\nkind='chromecast'\nhost='" + h.sim.Host() + "'\n" + `
[volume_limits]
timezone="UTC"
[volume_limits.tv.kitchen]
quiet_hours=[{from="00:00",to="12:00",max=25},{from="12:00",to="00:00",max=25}]
`)
	if err := os.MkdirAll(h.Path("state/rimokon", (device.AudioTarget{Output: "tv", Info: device.Info{Kind: "chromecast", Host: h.sim.Host()}}).PolicyLockNames(t.Context())[0]), 0700); err != nil {
		t.Fatal(err)
	}
	h.Rimokon("mute").Want(0, "", "")
	// A step down is a read/absolute write, so it cannot safely bypass
	// another command that may have changed the level.
	for _, args := range [][]string{{"vol", "down"}, {"vol", "up"}, {"unmute"}} {
		h.Rimokon(args...).WantMatch(1, "^$", ".*volume policy lock.*\n")
	}
	h.wantVolume(30, true)
	h.wantTypeCount("receiver", "SET_VOLUME", 1)
}
