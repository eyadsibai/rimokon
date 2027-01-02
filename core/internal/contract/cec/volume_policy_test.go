//go:build linux

package cec

import (
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

func TestVolumePolicyCEC(t *testing.T) {
	h := newTV(t, "auto")
	h.ConfigTOML("default='desk'\n[tv.desk]\nkind='cec'\nhost='auto'\n" + `
[volume_limits]
timezone="UTC"
[volume_limits.tv.desk]
quiet_hours=[{from="00:00",to="12:00",max=25},{from="12:00",to="00:00",max=25}]
`)
	for _, args := range [][]string{{"vol", "26"}, {"vol", "up"}, {"key", "VOLUMEUP"}, {"key", "0x41"}} {
		h.With("CEC_STUB_AUDIO=19").Rimokon(args...).WantMatch(1, "^$", ".*volume limit is 25 right now.*\n")
	}
	if slices.Contains(h.sent(), "volup") {
		t.Fatal("volume up reached the adapter")
	}
	h.With(audio20).Rimokon("vol", "down").Want(0, "", "")
	if !slices.Contains(h.sent(), "voldown") {
		t.Fatal("safe down did not reach adapter")
	}
}

func TestVolumePolicyCECAdapterOverride(t *testing.T) {
	h := newTV(t, "/dev/cec0")
	h.ConfigTOML(`
default="desk"
[tv.desk]
kind="cec"
host="/dev/cec0"
[tv.other]
kind="cec"
host="/dev/cec1"
[volume_limits]
timezone="UTC"
[volume_limits.tv.desk]
quiet_hours=[{from="00:00",to="12:00",max=25},{from="12:00",to="00:00",max=25}]
[volume_limits.tv.other]
quiet_hours=[{from="00:00",to="12:00",max=10},{from="12:00",to="00:00",max=10}]
`)
	h.With(audio20, "RIMOKON_CEC_ADAPTER=/dev/cec1").Rimokon("vol", "20").WantMatch(1, "^$", ".*volume limit is 10 right now.*\n")
	h.With(audio20).Rimokon("vol", "20").Want(0, "20\n", "")
}

func TestVolumePolicyCECRawMuteDoesNotUseAVRState(t *testing.T) {
	h := newTV(t, "auto")
	h.ConfigTOML(`default="desk"
[tv.desk]
kind="cec"
host="auto"
[volume_limits]
timezone="UTC"
[volume_limits.tv.desk]
quiet_hours=[{from="00:00",to="12:00",max=25},{from="12:00",to="00:00",max=25}]
`)
	for _, key := range []string{"0x43", "0x66", "MUTEOFF"} {
		h.With(audio20).Rimokon("key", key).WantMatch(1, "^$", ".*volume limit is 25 right now.*\n")
	}
	h.With(audio20).Rimokon("key", "0x65").Want(0, "", "")
	for _, sent := range h.sent() {
		if sent == "mute" || strings.HasSuffix(sent, ":44:43") || strings.HasSuffix(sent, ":44:66") {
			t.Fatalf("raw TV key misrouted or unsafe: %q", sent)
		}
	}
	if !slices.Contains(h.sent(), "tx 40:44:65") {
		t.Fatalf("explicit TV mute not sent: %v", h.sent())
	}
}

// Without an audio system nobody knows whether the TV is muted: in quiet hours its mute key mutes, and never unmutes.
func TestVolumePolicyCECTheMuteKeyMutes(t *testing.T) {
	h := newTV(t, "auto")
	h.ConfigTOML("default = 'desk'\n[tv.desk]\nkind = 'cec'\nhost = 'auto'\n" + limited)
	for _, args := range [][]string{{"key", "MUTE"}, {"tv", "key", "mute"}} {
		h.forget()
		h.Rimokon(args...).Want(0, "", "")
		if sent := h.sent(); !slices.Contains(sent, "tx 40:44:65") || slices.Contains(sent, "tx 40:44:43") {
			t.Errorf("%v: cec-client was sent %q", args, sent)
		}
	}
	h.Rimokon("unmute").WantMatch(1, "^$", ".*volume limit is 60 right now.*\n")
}

func TestVolumePolicyCECLockUnavailable(t *testing.T) {
	h := newTV(t, "auto")
	h.ConfigTOML(`default="desk"
[tv.desk]
kind="cec"
host="auto"
[volume_limits]
timezone="UTC"
[volume_limits.tv.desk]
quiet_hours=[{from="00:00",to="12:00",max=25},{from="12:00",to="00:00",max=25}]
`)
	if err := os.MkdirAll(h.Path("state/rimokon", (device.AudioTarget{Output: "tv", Info: device.Info{Kind: "cec", Host: "auto"}, Channel: "0"}).PolicyLockNames(t.Context())[0]), 0700); err != nil {
		t.Fatal(err)
	}
	h.With(audio20).Rimokon("vol", "down").Want(0, "", "")
	h.Rimokon("mute").Want(0, "", "")
	h.With(audio20).Rimokon("mute").WantMatch(1, "^$", ".*volume policy lock.*\n")
	h.With(audio20).Rimokon("unmute").WantMatch(1, "^$", ".*volume policy lock.*\n")
	h.With(audio20).Rimokon("key", "MUTE").WantMatch(1, "^$", ".*volume policy lock.*\n")
	sent := h.sent()
	if !slices.Contains(sent, "voldown") || !slices.Contains(sent, "tx 40:44:65") || slices.Contains(sent, "mute") {
		t.Fatalf("wrong mute/down writes: %v", sent)
	}
}

// The remote's window is a pipe held open: it keeps its limits while the config is being saved
// (#752), and says once that it does.
func TestVolumePolicyCECPipeKeepsItsLimitWhileTheConfigIsSaved(t *testing.T) {
	for _, how := range []string{"missing", "empty"} {
		t.Run(how, func(t *testing.T) {
			h := newTV(t, "auto")
			h.ConfigTOML(`default="desk"
[tv.desk]
kind="cec"
host="auto"
[volume_limits]
timezone="UTC"
[volume_limits.tv.desk]
quiet_hours=[{from="00:00",to="12:00",max=25},{from="12:00",to="00:00",max=25}]
`)
			p := h.With(audio20, "CEC_STUB_VOL_STEP=6").Start("pipe")
			h.Until("the pipe to be ready", func() bool { return strings.Contains(p.Out(), ready) || p.Ended() })
			h.ConfigTOML("")
			if how == "missing" {
				if err := os.Remove(h.Path("config/rimokon/config.toml")); err != nil {
					t.Fatal(err)
				}
			}
			p.Write("key VOLUMEUP\nkey VOLUMEUP\nkey up\n")
			p.CloseInput()
			p.Wait().Want(0, active+ready, "rimokon: pipe: config.toml could not be read; using last valid volume settings\n"+
				strings.Repeat("rimokon: pipe: key: volume limit is 25 right now, and the volume is 20; one press can turn it up by 7, which won't fit; the volume limit works only with equal, constant steps\n", 2))
			var volumes []string
			sent := h.sent()
			for _, k := range sent {
				if k == "volup" || k == "voldown" {
					volumes = append(volumes, k)
				}
			}
			if !slices.Equal(volumes, []string{"voldown", "volup", "voldown", "volup"}) || !slices.Contains(sent, press("01")[0]) {
				t.Errorf("cec-client was sent %q", sent)
			}
		})
	}
}

// Within a limit the audio system is turned up a press at a time, by what it says after each (#789).
func TestVolumePolicyCECTurnsUpWithinTheLimit(t *testing.T) {
	for _, tc := range []struct {
		name    string
		env     []string
		args    []string
		code    int
		said    string // on stdout, or in stderr's one line with code 1
		presses int
	}{
		{"up", []string{"CEC_STUB_VOL_STEP=1"}, []string{"vol", "up"}, 0, "", 2},
		{"a level, steps of 1", []string{"CEC_STUB_VOL_STEP=1"}, []string{"vol", "24"}, 0, "24\n", 5},
		{"the limit, steps of 2", []string{"CEC_STUB_VOL_STEP=2"}, []string{"vol", "50"}, 0, "46\n", 14},
		{"equal steps that read 2, 1, 2", []string{"CEC_STUB_VOL_STEPS=60"}, []string{"vol", "50"}, 0, "47\n", 17},
		{"each level on the way", []string{"CEC_STUB_VOL_STEP=3", "CEC_STUB_VOL_GLIDE=1"}, []string{"vol", "50"}, 0, "44\n", 9},
		{"an eleven point step fits", []string{"CEC_STUB_VOL_STEP=11"}, []string{"vol", "50"}, 0, "31\n", 2},
		{"a step clipped at zero", []string{"CEC_STUB_VOL_STEP=25"}, []string{"vol", "50"}, 1, "set a level once by hand", 0},
		{"no change", []string{"CEC_STUB_VOL_STEP=0"}, []string{"vol", "50"}, 1, "volume limit is 50 right now; volume down was pressed, but no lower level was reported in time", 0},
		{"the TV's own key", nil, []string{"key", "0x41"}, 1, "without a known level", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTV(t, "auto")
			h.ConfigTOML("default='desk'\n[tv.desk]\nkind='cec'\nhost='auto'\n" + `
[volume_limits]
timezone="UTC"
[volume_limits.tv.desk]
quiet_hours=[{from="00:00",to="12:00",max=50},{from="12:00",to="00:00",max=50}]
`)
			r := h.With(append([]string{audio20}, tc.env...)...).Rimokon(tc.args...)
			if tc.code == 0 {
				r.Want(0, tc.said, "")
			} else {
				r.WantMatch(1, "^$", ".*"+tc.said+".*\n")
			}
			n := 0
			for _, s := range h.sent() {
				if s == "volup" {
					n++
				}
			}
			if n != tc.presses {
				t.Errorf("volume up was pressed %d times, want %d", n, tc.presses)
			}
		})
	}
}

func TestCECMeasuresBeforeTheFirstUp(t *testing.T) {
	h := newTV(t, "auto")
	h.ConfigTOML(`default='desk'
[tv.desk]
kind='cec'
host='auto'
[volume_limits]
timezone="UTC"
[volume_limits.tv.desk]
quiet_hours=[{from="00:00",to="12:00",max=50},{from="12:00",to="00:00",max=50}]
`)
	r := h.With("CEC_STUB_AUDIO=28", "CEC_STUB_VOL_STEP=12").Rimokon("vol", "50")
	var presses []string
	for _, s := range h.sent() {
		if s == "volup" || s == "voldown" {
			presses = append(presses, s)
		}
	}
	if !slices.Equal(presses, []string{"voldown", "volup"}) {
		t.Errorf("from 40 with a limit of 50: %v, want down then back to 40 only", presses)
	}
	r.WantMatch(1, "^$", "(?s).*volume limit is 50 right now.*")
}

// As TestVolumePolicyAndroidPipeStoppedInAPress: an audio system's volume isn't left a step lower either.
func TestVolumePolicyCECPipeStoppedInAPress(t *testing.T) {
	h := newTV(t, "auto")
	h.ConfigTOML("default = 'desk'\n[tv.desk]\nkind = 'cec'\nhost = 'auto'\n" + limited)
	p := h.With(audio20, "CEC_STUB_TAKES=250").Start("pipe")
	h.Until("the pipe to be ready", func() bool { return strings.Contains(p.Out(), ready) || p.Ended() })
	p.Write("key VOLUMEUP\n")
	h.Until("the step down", func() bool { return slices.Contains(h.sent(), "voldown") || p.Ended() })
	p.Signal(syscall.SIGTERM)
	p.Wait()
	if sent := slices.DeleteFunc(h.sent(), func(l string) bool { return !strings.HasPrefix(l, "vol") }); !slices.Equal(sent, []string{"voldown", "volup"}) {
		t.Errorf("the audio system was sent %q", sent)
	}
}
