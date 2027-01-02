//go:build linux || darwin

package lg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	soundShare = "com.webos.app.btspeakerapp"
	soundLabel = "Sound Share (Bluetooth speaker)"
)

func TestSoundShareIsAScreenNotAConnection(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"app": soundShare})
	want := strings.Replace(status, liveTV, soundShare+"\nscreen:  "+soundLabel, 1)
	h.Rimokon("status").Want(0, want, "")
	h.Rimokon("tv", "status").Want(0, want, "")
	h.Rimokon("tv", "foreground").Want(0, soundShare+"\n", "")
	h.Rimokon("status", "--json").Want(0, h.statusJSON(`"app": "`+liveTV+`"`, `"app": "`+soundShare+`"`,
		`"app_name": "Live TV"`, `"app_name": "`+soundLabel+`"`, `"app_builtin": "liveTv"`, `"app_builtin": "soundShare"`), "")
	h.baseWantApp(soundShare)
	h.baseWantLaunches()
	h.sim.Set(to{"app": "netflix"})
	h.Rimokon("status").Want(0, strings.Replace(status, liveTV, "netflix", 1), "")
}

func TestSoundShareDoesNotStickWhenTheTVStopsAnswering(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"app": soundShare})
	for _, state := range []to{{}, {"errors": to{"ssap://com.webos.applicationManager/getForegroundAppInfo": "401 insufficient permissions"}}, {"errors": to{}, "power": "Active Standby"}} {
		h.sim.Set(state)
		r := h.Rimokon("status", "--json")
		var got struct {
			TV struct {
				App   string
				Label string `json:"app_name"`
				Key   string `json:"app_builtin"`
			}
		}
		if err := json.Unmarshal([]byte(r.Out), &got); err != nil || r.Code != 0 {
			t.Fatalf("status failed: %v, exit %d", err, r.Code)
		}
		if len(state) == 0 {
			if got.TV.Label != soundLabel || got.TV.Key != "soundShare" || got.TV.App != soundShare {
				t.Fatal("no Sound Share label with the raw app ID")
			}
		} else if got.TV.Key != "" || got.TV.Label != "" || got.TV.App == soundShare {
			t.Fatal("the previous screen survived standby or an unanswered read")
		}
	}
}

func TestSoundShareCommandsWhenTheLauncherOmitsTheScreen(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"errors": to{"ssap://com.webos.applicationManager/listLaunchPoints": "401 insufficient permissions"}})
	h.Rimokon("tv", "app", "sound", "share").Want(0, "launched Sound Share\n", "")
	h.baseWantApp(soundShare)
	h.Rimokon("tv", "close", soundShare).Want(1, "", pickInput)
	h.sim.Set(to{"errors": to{"ssap://system.launcher/launch": "401 not allowed"}})
	h.Rimokon("tv", "app", soundShare).Want(1, "", "rimokon: app failed: 401 not allowed\n")
}

const pickInput = "rimokon: close failed: This TV won't close Sound Share directly. Choose an input with rimokon input.\n"

func TestSoundShareCloseDoesNotGuessThePreviousInput(t *testing.T) {
	h := newTV(t)
	h.Rimokon("input", "2").Want(0, "switched to HDMI_2 (PC)\n", "")
	h.Rimokon("app", "Sound Share").Want(0, "launched Sound Share\n", "")
	h.baseWantApp(soundShare)
	// The usual twelve-hour note, even a very recent one, can't prove
	// that the viewer never left and came back while we weren't looking.
	h.Rimokon("close", "Sound Share").Want(1, "", pickInput)
	h.Rimokon("tv", "close", soundShare).Want(1, "", pickInput)
	h.baseWantApp(soundShare)
	if len(h.state().Launches) != 1 {
		t.Fatal("submission launched another app")
	}
	h.sim.Set(to{"app": "netflix", "errors": to{"ssap://system.launcher/close": "500 do not send"}})
	h.Rimokon("close", soundShare).Want(0, "Sound Share isn't on screen.\n", "")
	h.baseWantApp("netflix")
}

func soundOn(t *testing.T, h *home) *screenPipe {
	t.Helper()
	p := h.pipe("tv").opened()
	for _, id := range []string{"com.webos.app.hdmi2", soundShare} {
		h.sim.Set(to{"app": id})
		p.say(`{"app": "` + id + `", "grid": ""}`)
	}
	return p
}

func TestSoundShareRefusalGoesBackOnlyWithLiveEvidence(t *testing.T) {
	h := newTV(t)
	p := soundOn(t, h)
	defer p.close()
	h.Home.Rimokon("tv", "close", soundShare).Want(0, "Left Sound Share for HDMI 2. Bluetooth connection unknown.\n", "")
	h.baseWantApp("com.webos.app.hdmi2")
	p.say(`{"app": "com.webos.app.hdmi2", "grid": ""}`)
	h.baseWantLaunches()
}

func TestSoundShareNoSwitchOnUncertainty(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings to
		why      string
	}{
		{"home", nil, pickInput},
		{"lost remote", nil, pickInput},
		{"nothing plugged in", to{"inputs": to{"HDMI_2": to{"connected": false, "hdmiPlugIn": false}}}, pickInput},
		{"inputs refused", to{"errors": to{"ssap://tv/getExternalInputList": "401 no list"}}, pickInput},
		{"other refusal", to{"errors": to{"ssap://system.launcher/close": "500 TV busy"}}, "rimokon: close failed: 500 TV busy\n"},
		{"refused foreground", to{"errors": to{"ssap://com.webos.applicationManager/getForegroundAppInfo": "401 denied"}}, "rimokon: close failed: the TV didn't say what's on screen\n"},
		{"refused input", to{"errors": to{"ssap://tv/switchInput": "500 TV busy"}}, "rimokon: close failed: 500 TV busy\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTV(t)
			p := soundOn(t, h)
			if tc.name == "lost remote" {
				p.close()
			} else {
				defer p.close()
			}
			if tc.settings != nil {
				h.sim.Set(tc.settings)
			}
			args := []string{"close", "Sound Share"}
			if tc.name == "home" {
				args = append(args, "--home")
			}
			h.Home.Rimokon(args...).Want(1, "", tc.why)
			h.baseWantApp(soundShare)
			h.baseWantLaunches()
		})
	}
}

func TestSoundShareNoSwitchFromAnOlderVisit(t *testing.T) {
	h := newTV(t)
	p := soundOn(t, h)
	defer p.close()
	for _, id := range []string{"netflix", soundShare} {
		h.sim.Set(to{"app": id})
		p.say(`{"app": "` + id + `", "grid": ""}`)
	}
	h.Rimokon("close", soundShare).Want(1, "", pickInput)
	h.baseWantApp(soundShare)
	h.baseWantLaunches()
}

func TestSoundShareLeavesAnAppThatWinsTheRaceAlone(t *testing.T) {
	h := newTV(t)
	p := soundOn(t, h)
	defer p.close()
	h.sim.Set(to{"leave_once_seen": to{soundShare: "netflix"}})
	h.Home.Rimokon("close", "Sound Share").Want(0, "Sound Share isn't on screen.\n", "")
	h.baseWantApp("netflix")
	p.say(`{"app": "netflix", "grid": ""}`)
	h.baseWantLaunches()
}

func TestSoundSharePrefersNormalCloseEvenWhenItCouldSwitch(t *testing.T) {
	h := newTV(t)
	p := soundOn(t, h)
	defer p.close()
	h.sim.Set(to{"allow_sound_share_close": true})
	h.Home.Rimokon("close", soundShare).Want(0, "Left Sound Share. Bluetooth connection unknown.\n", "")
	h.baseWantApp(baseHomeApp)
	p.say(`{"app": "` + baseHomeApp + `", "grid": ""}`)
	h.baseWantLaunches()
}

func TestSoundShareCannotUseAnOldVisitDuringClose(t *testing.T) {
	h := newTV(t)
	p := soundOn(t, h)
	defer p.close()
	h.sim.Set(to{"app": "netflix"})
	p.say(`{"app": "netflix", "grid": ""}`)
	h.sim.Set(to{"app": soundShare})
	p.say(`{"app": "` + soundShare + `", "grid": ""}`)
	h.Home.Rimokon("close", "Sound Share").Want(1, "", pickInput)
	h.baseWantApp(soundShare)
}

func TestSoundShareCannotUseAnExpiredVisit(t *testing.T) {
	h := newTV(t)
	p := soundOn(t, h)
	defer p.close()
	files, err := filepath.Glob(h.Path("run", "rimokon-lg", "share-*"))
	if err != nil || len(files) != 1 {
		t.Fatalf("live visit: %d files (%v)", len(files), err)
	}
	longAgo := time.Now().Add(-time.Hour)
	if err := os.Chtimes(files[0], longAgo, longAgo); err != nil {
		t.Fatal(err)
	}
	h.Home.Rimokon("close", "Sound Share").Want(1, "", pickInput)
	h.baseWantApp(soundShare)
}

func TestSoundShareNeedsConfirmedDeparture(t *testing.T) {
	h := newTV(t)
	p := soundOn(t, h)
	defer p.close()
	h.sim.Set(to{"ignore_sound_share_close": true})
	h.Home.Rimokon("close", soundShare).Want(1, "", "rimokon: close failed: couldn't confirm leaving Sound Share. Check the TV before choosing an input.\n")
	h.baseWantApp(soundShare)
	h.baseWantLaunches()
}

func TestSoundShareForgetsTheVisitWhenTheRemoteLeaves(t *testing.T) {
	h := newTV(t)
	p := soundOn(t, h)
	p.close()
	files, err := filepath.Glob(h.Path("run", "rimokon-lg", "share-*"))
	if err != nil || len(files) != 0 {
		t.Fatalf("kept the last input after the remote closed: %d files (%v)", len(files), err)
	}
}

func TestSoundShareForegroundMustBeUnambiguous(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"app": "?"})
	h.Rimokon("tv", "close", soundShare).Want(1, "", "rimokon: close failed: the TV didn't say what's on screen\n")
	h.baseWantLaunches()
}
