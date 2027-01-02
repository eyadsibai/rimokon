//go:build linux || darwin

package chromecast

import (
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/cast"
)

// A Cast device says its name in an answer of its own, which has 2 s at home, and is asked for twice. It's waited
// for from one away from home (#191).
func TestAway_ALongWay(t *testing.T) {
	const late = 4500 * time.Millisecond
	contract.HomeAndAway(t, func(t *testing.T, away bool) {
		h := newCast(t)
		far := contract.Far(t, h.sim.Host(), cast.CastPort, cast.HTTPSPort, cast.HTTPPort)
		h.tv(far.Host)
		if away {
			h.Away()
		}
		h.Beam("status").Want(0, textStatus(deviceName, "idle", "30"), "")
		far.Late(late, cast.HTTPSPort, cast.HTTPPort)
		if away {
			h.Beam("status").Want(0, textStatus(deviceName, "idle", "30"), "")
			return
		}
		h.Beam("status").Want(0, textStatus(far.Host, "idle", "30"), "")
	})
}

// Its volume, and what plays on it, are the device's own.
func TestAway_Control(t *testing.T) {
	h := newCast(t)
	h.Away()
	h.Beam("vol", "20").Want(0, "", "")
	h.Beam("mute").Want(0, "", "")
	h.wantVolume(20, true)
	h.playing("PLAYING")
	h.Beam("pause").Want(0, "", "")
	h.Beam("youtube", video).WantMatch(1, "", loungeDown) // (the app is asked; YouTube itself isn't there in a test)
	h.wantYouTube(1)
}
