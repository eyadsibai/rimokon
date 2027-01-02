//go:build linux || darwin

package lg

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

func TestLGPairing_OverrideHasItsOwnKey(t *testing.T) {
	h := newTV(t)
	h.tvs("living", tvSettings("living", "lg", nowhere))
	before := h.read(config)
	prompts := h.state().Prompts
	override := h.with("RIMOKON_LG_HOST=" + h.host)
	override.Rimokon("tv", "vol").Want(0, "12\n", prompt)
	override.Rimokon("tv", "host").Want(0, h.host+"\n", "")
	h.baseWantPrompts(prompts + 1)
	h.baseWantPrivateKey(filepath.Join(filepath.Dir(key), "override-"+h.host+".lg-client-key"))
	if got := h.read(config); got != before {
		t.Errorf("override changed the configured TV: got %q, want %q", got, before)
	}
	override.Rimokon("tv", "vol").Want(0, "12\n", "")
}

func TestLGPairing_StalledHandshake(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"stall_handshakes": 1})
	args := []string{"tv", "vol"}
	p := h.start(args...)
	// The retry deadline starts once the simulator has accepted and stalled the handshake.
	h.Until("the first stalled handshake", func() bool { return p.Ended() || h.state().Stalled > 0 })
	h.Within(5*time.Second, "rimokon to finish after the stalled handshake", p.Ended)
	p.Wait().Want(0, "12\n", "")
	if got := h.state().Stalled; got != 1 {
		t.Errorf("handshakes stalled %d, want one", got)
	}
}

func (h *home) baseWantPrompts(want int) {
	h.t.Helper()
	if got := h.state().Prompts; got != want {
		h.t.Errorf("pairing prompts %d, want %d", got, want)
	}
}

func (h *home) baseWantPrivateKey(path string) {
	h.t.Helper()
	info, err := os.Stat(h.Path(path))
	must(h.t, err)
	if info.Mode().Perm() != 0o600 {
		h.t.Errorf("%s permissions %o, want 0600", path, info.Mode().Perm())
	}
	if !regexp.MustCompile(`^[0-9a-f]{32}\n?$`).MatchString(h.read(path)) {
		h.t.Errorf("%s does not contain a 32-digit client key", path)
	}
}

func TestLGTVPower_Screen(t *testing.T) {
	h := newTV(t)
	h.Rimokon("tv", "screen", "off").Want(0, "", "")
	h.wantPower("Screen Off")
	h.Rimokon("tv", "status").Want(0, "power:   Screen Off\napp:     "+liveTV+"\nvolume:  12\n", "")
	h.Rimokon("tv", "screen", "on").Want(0, "", "")
	h.wantPower("Active")
	for _, args := range [][]string{{"tv", "screen"}, {"tv", "screen", "dim"}} {
		h.Rimokon(args...).Want(2, "", "rimokon: usage: rimokon tv screen off|on\n")
	}
}

func TestLGTVPower_CommandsWhileOff(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"power": "off"})
	for _, args := range [][]string{{"status"}, {"vol"}, {"off"}, {"apps"}, {"key", "up"}, {"pipe"}} {
		out := ""
		if args[0] == "pipe" {
			out = "{\"power\": \"off\"}\n"
		}
		h.Rimokon(append([]string{"tv"}, args...)...).WantMatch(1, out, unreachable)
	}
}

func TestLGTVSound_MuteAndSoundbar(t *testing.T) {
	h := newTV(t)
	h.Rimokon("tv", "mute").Want(0, "", "")
	h.wantMuted(true)
	h.Rimokon("tv", "vol").Want(0, "12\n", "")
	h.Rimokon("tv", "status").Want(0, muted, "")
	h.Rimokon("tv", "unmute").Want(0, "", "")
	h.wantMuted(false)
	h.Rimokon("tv", "vol").Want(0, "12\n", "")
	h.sim.Set(to{"sound_output": "external_arc"})
	h.Rimokon("tv", "vol", "25").Want(0, "", "")
	h.Rimokon("tv", "vol").Want(0, "25\n", "")
}

func TestLGTVInputs_Connected(t *testing.T) {
	h := newTV(t)
	h.Rimokon("tv", "input").Want(0, "HDMI_1       Game Console\nHDMI_2       PC\n"+
		"HDMI_3       HDMI 3   (nothing connected)\nHDMI_4       HDMI 4   (nothing connected)\n", "")
	h.sim.Set(to{"inputs": to{
		"HDMI_1": to{"connected": false, "hdmiPlugIn": false},
		"HDMI_3": to{"connected": true, "hdmiPlugIn": false},
	}})
	h.Rimokon("tv", "hdmi").Want(0, "HDMI_1       Game Console   (nothing connected)\nHDMI_2       PC\n"+
		"HDMI_3       HDMI 3\nHDMI_4       HDMI 4   (nothing connected)\n", "")
}

func TestLGTVErrors_RequestRefused(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"errors": to{"ssap://audio/getVolume": "401 insufficient permissions"}})
	h.Rimokon("tv", "vol").Want(1, "", "rimokon: vol failed: 401 insufficient permissions\n")
	h.sim.Set(to{"errors": to{"ssap://com.webos.applicationManager/listLaunchPoints": "401 insufficient permissions"}})
	h.Rimokon("tv", "apps").Want(1, "", "rimokon: apps failed: 401 insufficient permissions\n")
}

func TestLGTVErrors_NoTVSetUp(t *testing.T) {
	for _, cmd := range []string{"vol", "host"} {
		t.Run(cmd, func(t *testing.T) {
			h := newTV(t)
			h.tvs("")
			h.Home.Rimokon("tv", cmd).Want(1, "", "rimokon: no TV is set up yet; run: rimokon setup\n")
		})
	}
}
