//go:build linux || darwin

package androidtv

import (
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"
)

// ---------- power ----------

func TestPower_OnWhenOn(t *testing.T) {
	h := newTV(t)
	h.Rimokon("on").Want(0, "on\n", "")
	h.wantKeys()
}

func TestPower_OnFromStandby(t *testing.T) {
	// POWER toggles, so it's pressed only knowing the TV is in standby
	h := newTV(t)
	h.sim.Set(to{"power": "standby"})
	h.Rimokon("on").Want(0, "on\n", "")
	h.wantKeys("POWER")
	if p := h.state().Power; p != "on" {
		t.Errorf("the TV is %s", p)
	}
}

func TestPower_TVOn(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"power": "standby"})
	h.Rimokon("tv", "on").Want(0, "on\n", "")
	h.wantKeys("POWER")
}

func TestPower_Off(t *testing.T) {
	h := newTV(t)
	h.Rimokon("off").Want(0, "", "")
	h.wantKeys("POWER")
	if p := h.state().Power; p != "standby" {
		t.Errorf("the TV is %s", p)
	}
}

func TestPower_OffInStandbyPressesNothing(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"power": "standby"})
	h.Rimokon("off").Want(0, "", "")
	h.wantKeys()
}

func TestPower_OnUnreachableOnThisMachine(t *testing.T) {
	// Wake-on-LAN for a TV at a loopback address would leave this machine: refused
	h := newTV(t)
	h.tv(line{host: nowhere})
	h.Rimokon("on").Want(1, "", errf("the TV doesn't answer; it's on this machine, so there's nothing to wake over the network"))
}

func TestPower_OnUnreachableNoMAC(t *testing.T) {
	h := newTV(t)
	h.tv(line{host: nowhere, noMAC: true})
	h.Rimokon("on").Want(1, "", errf("the TV doesn't answer and no MAC address is saved for Wake-on-LAN"))
}

func TestPower_OnUnreachableElsewhere(t *testing.T) {
	h := newTV(t)
	h.with("RIMOKON_ANDROIDTV_HOST="+nowhere).Rimokon("on").Want(1, "", errf("the TV doesn't answer, and Wake-on-LAN "+
		"needs its MAC address, which is only saved for the configured TV (RIMOKON_ANDROIDTV_HOST points elsewhere)"))
}

func TestPower_OffUnreachable(t *testing.T) {
	h := newTV(t)
	h.tv(line{host: nowhere})
	h.Rimokon("off").WantMatch(1, "", notReachable)
}

// ---------- volume ----------

func TestVolume(t *testing.T) {
	h := newTV(t)
	h.Rimokon("vol").Want(0, "25\n", "")
	h.Rimokon("tv", "vol").Want(0, "25\n", "")
	h.Rimokon("tv", "volume").Want(0, "25\n", "")
	h.wantKeys()
}

func TestVolume_NUp(t *testing.T) {
	h := newTV(t)
	h.Rimokon("vol", "30").Want(0, "30\n", "")
	h.wantKeys(slices.Repeat([]string{"VOLUME_UP"}, 5)...)
}

func TestVolume_NDown(t *testing.T) {
	h := newTV(t)
	h.Rimokon("vol", "22").Want(0, "22\n", "")
	h.wantKeys(slices.Repeat([]string{"VOLUME_DOWN"}, 3)...)
}

func TestVolume_NAlreadyThere(t *testing.T) {
	h := newTV(t)
	h.Rimokon("vol", "25").Want(0, "25\n", "")
	h.wantKeys()
}

func TestVolume_NToZero(t *testing.T) {
	// vol 0 goes all the way down
	h := newTV(t)
	h.sim.Set(to{"volume": 2})
	h.Rimokon("vol", "0").Want(0, "0\n", "")
	h.wantKeys("VOLUME_DOWN", "VOLUME_DOWN")
}

func TestVolume_NPastTheMax(t *testing.T) {
	// 150 isn't as loud as it goes, which is never what was meant
	h := newTV(t)
	h.Rimokon("vol", "150").Want(2, "", errf("the volume is a number from 0 to 100, up or down"))
	h.wantKeys()
}

func TestVolume_NPastTheTVsOwnMax(t *testing.T) {
	// A TV whose volume goes to 60: vol 80 steps to 60, not past it
	h := newTV(t)
	h.sim.Set(to{"max": 60, "volume": 57})
	h.Rimokon("vol", "80").Want(0, "60\n", "")
	h.wantKeys(slices.Repeat([]string{"VOLUME_UP"}, 3)...)
}

// A volume key goes further than 1 on some TVs: it ends at the level, or as near below it as the keys allow.
func TestVolume_NOnATVWhoseKeysGoFurther(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		step, to, got int
		keys          []string
	}{
		{5, 40, 40, slices.Repeat([]string{"VOLUME_UP"}, 3)},
		{4, 40, 37, slices.Repeat([]string{"VOLUME_UP"}, 3)},
		{10, 26, 25, []string{"VOLUME_UP", "VOLUME_DOWN"}},
		{10, 10, 5, []string{"VOLUME_DOWN", "VOLUME_DOWN"}},
	} {
		t.Run(fmt.Sprintf("by %d to %d", c.step, c.to), func(t *testing.T) {
			h := newTV(t)
			h.sim.Set(to{"volume_step": c.step})
			h.Rimokon("vol", strconv.Itoa(c.to)).Want(0, strconv.Itoa(c.got)+"\n", "")
			h.wantKeys(c.keys...)
		})
	}
}

// paced runs rimokon with these arguments, n keys, and is at least how long it took from the TV's
// first key to its last: what load can make longer, never shorter. It's timed from the last look
// that found rimokon not yet connected, which is before its first key (rimokon needs the volume the TV
// says once it's connected), to the first look that found the last key. Seeing a key late, the
// test or the simulator starved of the CPU, only adds to it; and so does rimokon's start, which
// isn't counted at all. (Timed from the first key the test saw, a first key seen late made the
// keys look closer together than they were: 2.6 s for 60 keys 60 ms apart, on a Mac runner.)
func (h *home) paced(n int, out string, args ...string) time.Duration {
	h.t.Helper()
	before := h.state().Connections
	since := time.Now()
	p := h.Start(args...)
	p.CloseInput()
	h.Until("rimokon to connect", func() bool {
		looked := time.Now()
		if h.state().Connections == before {
			since = looked
			return false
		}
		return true
	})
	h.Until(fmt.Sprintf("key %d", n), func() bool { return len(h.state().Keys) >= n })
	took := time.Since(since)
	p.Wait().Want(0, out, "")
	if got := len(h.state().Keys); got != n {
		h.t.Errorf("the TV got %d keys, want %d", got, n)
	}
	return took
}

func TestVolume_StepsArePaced(t *testing.T) {
	// 60 ms between volume steps: 59 gaps from the first to the last
	if took := newTV(t).paced(60, "85\n", "vol", "85"); took < 59*50*time.Millisecond {
		t.Errorf("60 steps took %v from the first to the last", took)
	}
}

func TestVolume_UpAndDown(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ arg, key string }{{"up", "VOLUME_UP"}, {"+", "VOLUME_UP"}, {"down", "VOLUME_DOWN"},
		{"-", "VOLUME_DOWN"}} {
		t.Run(c.arg, func(t *testing.T) {
			h := newTV(t)
			h.Rimokon("vol", c.arg).Want(0, "", "")
			h.wantKeys(c.key)
		})
	}
}

func TestVolume_NoLevel(t *testing.T) {
	// A TV that doesn't say its volume: ? and up/down only (it waits 2 s for it, as androidtv did)
	h := newTV(t)
	h.sim.Set(to{"volume": nil})
	h.Rimokon("vol").Want(0, "?\n", "")
	h.Rimokon("vol", "5").Want(1, "", errf("the TV didn't say its volume, so it can't be set to a number; use vol up / down"))
	h.Rimokon("vol", "up").Want(0, "", "")
	h.wantKeys("VOLUME_UP")
}

func TestVolume_BadArgument(t *testing.T) {
	h := newTV(t)
	h.Rimokon("vol", "loud").Want(2, "", errf("the volume is a number from 0 to 100, up or down"))
	h.wantKeys()
}

func TestVolume_MuteAndUnmute(t *testing.T) {
	h := newTV(t)
	h.Rimokon("mute").Want(0, "", "")
	h.wantKeys("VOLUME_MUTE")
	if !h.state().Muted {
		t.Error("not muted")
	}
	h.Rimokon("mute").Want(0, "", "") // already muted: no second toggle
	h.wantKeys("VOLUME_MUTE")
	h.Rimokon("unmute").Want(0, "", "")
	h.wantKeys("VOLUME_MUTE", "VOLUME_MUTE")
	h.Rimokon("unmute").Want(0, "", "")
	h.wantKeys("VOLUME_MUTE", "VOLUME_MUTE")
	if h.state().Muted {
		t.Error("still muted")
	}
}

func TestVolume_MuteWhenTheTVDoesntSay(t *testing.T) {
	// Unknown: the key is pressed either way
	h := newTV(t)
	h.sim.Set(to{"volume": nil})
	h.Rimokon("mute").Want(0, "", "")
	h.Rimokon("unmute").Want(0, "", "")
	h.wantKeys("VOLUME_MUTE", "VOLUME_MUTE")
}

func TestVolume_Unreachable(t *testing.T) {
	h := newTV(t)
	h.tv(line{host: nowhere})
	h.Rimokon("vol").WantMatch(1, "", notReachable)
}

// ---------- keys and inputs ----------

func TestKeys_SharedNames(t *testing.T) {
	h := newTV(t)
	h.Rimokon("key", "up", "OK", "back", "home", "volumeup", "red", "5", "playpause", "exit", "channelup").Want(0, "", "")
	h.wantKeys("DPAD_UP", "DPAD_CENTER", "BACK", "HOME", "VOLUME_UP", "PROG_RED", "5", "MEDIA_PLAY_PAUSE", "BACK",
		"CHANNEL_UP")
}

func TestKeys_AndroidNamesPassThrough(t *testing.T) {
	h := newTV(t)
	h.Rimokon("key", "KEYCODE_SETTINGS", "dpad_left", "channel_down", "keycode_tv_input_hdmi_3").Want(0, "", "")
	h.wantKeys("SETTINGS", "DPAD_LEFT", "CHANNEL_DOWN", "TV_INPUT_HDMI_3")
}

func TestKeys_ArePaced(t *testing.T) {
	// 120 ms after every key: 19 gaps from the first to the last
	if took := newTV(t).paced(20, "", append([]string{"key"}, slices.Repeat([]string{"up"}, 20)...)...); took < 19*95*time.Millisecond {
		t.Errorf("20 keys took %v from the first to the last", took)
	}
}

func TestKeys_Unknown(t *testing.T) {
	// None of the keys goes out, not even the one before it
	h := newTV(t)
	h.Rimokon("key", "up", "nonsense", "down").Want(2, "", errf("unknown key 'nonsense'"))
	h.wantKeys()
}

func TestKeys_None(t *testing.T) {
	h := newTV(t)
	h.Rimokon("key").Want(2, "", errf("usage: rimokon tv key UP|DOWN|ENTER|BACK|HOME|... (several allowed)"))
	h.wantKeys()
}

func TestKeys_Input(t *testing.T) {
	h := newTV(t)
	h.Rimokon("input").Want(0, "", "")
	h.Rimokon("input", "2").Want(0, "", "")
	h.Rimokon("tv", "hdmi", "4").Want(0, "", "")
	h.wantKeys("TV_INPUT", "TV_INPUT_HDMI_2", "TV_INPUT_HDMI_4")
}

func TestKeys_BadInput(t *testing.T) {
	h := newTV(t)
	for _, arg := range []string{"9", "0", "hdmi"} {
		h.Rimokon("input", arg).Want(2, "", errf("usage: rimokon tv input [1-4]"))
	}
	h.wantKeys()
}

func TestKeys_MediaKeys(t *testing.T) {
	h := newTV(t)
	for _, args := range [][]string{{"play"}, {"pause"}, {"stop"}, {"ff"}, {"rew"}, {"tv", "next"}, {"tv", "prev"}} {
		h.Rimokon(args...).Want(0, "", "")
	}
	h.wantKeys("MEDIA_PLAY", "MEDIA_PAUSE", "MEDIA_STOP", "MEDIA_FAST_FORWARD", "MEDIA_REWIND", "MEDIA_NEXT",
		"MEDIA_PREVIOUS")
}

func TestKeys_Foreground(t *testing.T) {
	h := newTV(t)
	h.Rimokon("tv", "foreground").Want(0, launcher+"\n", "")
	h.sim.Set(to{"power": "standby"})
	h.Rimokon("tv", "foreground").Want(0, "\n", "")
}

func TestKeys_Host(t *testing.T) {
	h := newTV(t)
	h.Rimokon("tv", "host").Want(0, h.host+"\n", "")
	h.with("RIMOKON_ANDROIDTV_HOST="+nowhere).Rimokon("tv", "host").Want(0, nowhere+"\n", "")
}

func TestKeys_ATVNameFirst(t *testing.T) {
	h := newTV(t)
	h.Rimokon("living", "key", "up").Want(0, "", "")
	h.Rimokon("liv", "vol").Want(0, "25\n", "")
	h.Rimokon("-t", "living", "key", "down").Want(0, "", "")
	h.wantKeys("DPAD_UP", "DPAD_DOWN")
}
