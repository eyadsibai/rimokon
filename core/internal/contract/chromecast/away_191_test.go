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
		h.Rimokon("status").Want(0, textStatus(deviceName, "idle", "30"), "")
		far.Late(late, cast.HTTPSPort, cast.HTTPPort)
		if away {
			h.Rimokon("status").Want(0, textStatus(deviceName, "idle", "30"), "")
			return
		}
		h.Rimokon("status").Want(0, textStatus(far.Host, "idle", "30"), "")
	})
}

// What plays on it is asked for before it is paused. That answer has 3 s at home, and more from one away.
func TestAway_WhatPlaysIsSaidLate(t *testing.T) {
	contract.HomeAndAway(t, func(t *testing.T, away bool) {
		h := newCast(t)
		if away {
			h.Away()
		}
		h.playing("PLAYING")
		h.sim.Set(map[string]any{"slow_status": 4.5})
		if !away {
			h.Rimokon("pause").WantMatch(1, "", `\w+: the Cast device didn't pause .*\n`)
			return
		}
		h.Rimokon("pause").Want(0, "", "")
		if media := h.state().Media; media == nil || media.State != "PAUSED" {
			t.Errorf("media = %+v; want it paused", media)
		}
	})
}

// Its volume, and what plays on it, are the device's own.
func TestAway_Control(t *testing.T) {
	h := newCast(t)
	h.Away()
	h.Rimokon("vol", "20").Want(0, "", "")
	h.Rimokon("mute").Want(0, "", "")
	h.wantVolume(20, true)
	h.playing("PLAYING")
	h.Rimokon("pause").Want(0, "", "")
	h.Rimokon("youtube", video).WantMatch(1, "", loungeDown) // (the app is asked; YouTube itself isn't there in a test)
	h.wantYouTube(1)
}
