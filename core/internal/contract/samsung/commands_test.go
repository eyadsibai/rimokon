//go:build linux || darwin

package samsung

// Status, power, sound, keys, inputs, the remote, and what a Samsung TV can't do.

import (
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

func TestStatus_Status(t *testing.T) { newTV(t).Rimokon("status").Want(0, on, "") }

func TestStatus_Standby(t *testing.T) {
	// rimokon tv status exits 1 in standby, before the volume; rimokon status still exits 0
	h := newTV(t)
	h.sim.Set(to{"power": "standby"})
	h.Rimokon("status").Want(0, standby, "")
}

func TestStatus_ParamsAreRefusedBeforeAnythingAsksTheTV(t *testing.T) {
	// An unsupported option must never become part of the app name.
	h := newTV(t)
	h.Rimokon("app", "netflix", "--params", `{"a": 1}`).Want(2, "", cant("open an app with --params"))
	h.wantUntouched()
}

func TestStatus_TheTVOff(t *testing.T) {
	h := newTV(t)
	h.tv(nowhere)
	h.Rimokon("status").Want(0, "", notReachable)
}

func TestStatus_ATVThatNeverAnswers(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"silent": []string{"rest"}})
	h.Rimokon("status").Want(0, "", notReachable)
}

func TestStatus_AReplyThatIsntJSONIsNotReachable(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"garbled": "text"})
	h.Rimokon("status").Want(0, "", notReachable)
}

func TestStatus_AReplyWithNoDeviceIsOn(t *testing.T) {
	// No device description, so no name ("?") and no PowerState ("on")
	h := newTV(t)
	h.sim.Set(to{"garbled": "no_device"})
	h.Rimokon("status").Want(0, "tv:      ? \npower:   on\nvolume:  15\n", "")
}

func TestStatus_ItSavesTheMAC(t *testing.T) {
	h := newTV(t)
	h.noMAC()
	h.Rimokon("status").Want(0, on, "")
	h.wantFile(config, "default = 'living'\n[tv.living]\nkind = 'samsung'\nhost = '"+h.host+"'\nmac = '"+mac+"'\n")
}

func TestStatus_ButNotForATVGivenBySamsungtvHost(t *testing.T) {
	h := newTV(t)
	h.noMAC()
	before := h.read(config)
	h.with("RIMOKON_SAMSUNG_HOST="+h.host).Rimokon("status").Want(0, on, "")
	h.wantFile(config, before)
}

func TestStatus_StatusNeverAsksToPair(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"forget": true})
	h.Rimokon("status").Want(0, on, "")
	h.wantPrompts(0)
}

// statusJSON is rimokon status --json for the TV at host, on, with each old text (there once) as new.
func (h *home) statusJSON(host string, oldnew ...string) string {
	h.t.Helper()
	s := contract.StatusGolden(h.t, "status.json")
	for i, pairs := 0, append(oldnew, "HOST", host); i < len(pairs); i += 2 {
		if !strings.Contains(s, pairs[i]) {
			h.t.Fatalf("status.json has no %q", pairs[i])
		}
		s = strings.Replace(s, pairs[i], pairs[i+1], 1)
	}
	return s
}

func TestStatus_JSON(t *testing.T) {
	h := newTV(t)
	h.Rimokon("status", "--json").Want(0, h.statusJSON(h.host), "")
}

func TestStatus_JSONInStandby(t *testing.T) {
	// The name and power, but not reachable (rimokon tv status exits 1), so not on
	h := newTV(t)
	h.sim.Set(to{"power": "standby"})
	h.Rimokon("status", "--json").Want(0, h.statusJSON(h.host, `"reachable": true`, `"reachable": false`, `"power": "on"`, `"power": "standby"`,
		`"on": true`, `"on": false`, `"volume": 15`, `"volume": null`, `"can_level": true`, `"can_level": true,`+"\n    "+`"reason": "off"`), "")
}

func TestStatus_JSONWithTheTVOff(t *testing.T) {
	h := newTV(t)
	h.tv(nowhere)
	h.Rimokon("status", "--json").Want(0, h.statusJSON(nowhere, `"reachable": true`, `"reachable": false`, `"power": "on"`, `"power": ""`,
		`"on": true`, `"on": false`, `"volume": 15`, `"volume": null`, `"name": "`+tv+`"`, `"name": ""`,
		`"can_level": true`, `"can_level": true,`+"\n    "+`"reason": "unreachable"`), "")
}

func TestPower_Off(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"off"}, {"tv", "off"}} {
		t.Run(name(args), func(t *testing.T) {
			h := newTV(t)
			h.Rimokon(args...).Did("", "")
			h.wantKeys("KEY_POWER")
			h.Until("the TV to go to standby", func() bool { return h.state().Power == "standby" })
		})
	}
}

func TestPower_OffWhenItsInStandbySendsNoToggle(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"power": "standby"})
	h.Rimokon("off").Want(0, "already off\n", "")
	h.wantKeys()
}

func TestPower_OffWhenItDoesntAnswer(t *testing.T) {
	h := newTV(t)
	h.tv(nowhere)
	h.Rimokon("off").Want(0, "already off\n", "")
}

func TestPower_OffWhenTheReplyIsntJSON(t *testing.T) {
	// A reply that isn't JSON counts as no answer
	h := newTV(t)
	h.sim.Set(to{"garbled": "text"})
	h.Rimokon("off").Want(0, "already off\n", "")
	h.wantKeys()
}

func TestPower_OffWhenTheReplyIsntADeviceDescription(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"garbled": "no_device"})
	h.Rimokon("off").Want(1, "", "rimokon: the TV sent an answer that isn't a device description, so the power key wasn't sent\n")
	h.wantKeys()
}

func TestPower_OnWhenItsOn(t *testing.T) {
	h := newTV(t)
	h.Rimokon("on").Want(0, "already on\n", "")
	h.Rimokon("tv", "on").Want(0, "already on\n", "")
	h.noMAC() // the MAC isn't needed then
	h.Rimokon("on").Want(0, "already on\n", "")
}

func TestPower_OnSendsTheWakePacket(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"power": "standby"})
	h.with(noWOL).Rimokon("on").Want(0, woken, "")
	h.with(noWOL).Rimokon("tv", "on").Want(0, woken, "")
	h.tv(nowhere) // off altogether
	h.with(noWOL).Rimokon("on").Want(0, woken, "")
}

func TestPower_OnWithoutASavedMAC(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"power": "standby"})
	h.noMAC()
	h.with(noWOL).Rimokon("on").Want(1, "", "rimokon: no MAC address saved yet; run rimokon status once while the TV is on\n")
}

func TestPower_OnForATVGivenBySamsungtvHost(t *testing.T) {
	h := newTV(t)
	h.with(noWOL, "RIMOKON_SAMSUNG_HOST="+nowhere).Rimokon("on").Want(1, "", "rimokon: the TV isn't on, and Wake-on-LAN needs "+
		"its MAC address, which is only saved for the configured TV (RIMOKON_SAMSUNG_HOST points elsewhere)\n")
}

func TestPower_OnHeldBackByNoDiscovery(t *testing.T) {
	// ::1 has no /24 of its own to broadcast to, so only 255.255.255.255 is left, which
	// RIMOKON_NO_DISCOVERY drops. What's tested is that nothing is sent, so there's no
	// RIMOKON_TEST_NO_WOL: in a run without a network of its own, only RIMOKON_NO_DISCOVERY (which
	// every run has) keeps a packet for a made-up MAC from going out
	h := newTV(t)
	h.tv("::1")
	h.Rimokon("on").Want(1, "", "rimokon: not waking the TV: discovery is off ([discovery] disabled, or RIMOKON_NO_DISCOVERY), and that holds back wake packets too\n")
}

func TestSound_Volume(t *testing.T) {
	h := newTV(t)
	h.Rimokon("vol").Want(0, "15\n", "")
	h.Rimokon("volume").Want(0, "15\n", "")
}

func TestSound_SetVolume(t *testing.T) {
	h := newTV(t)
	h.Rimokon("vol", "30").Want(0, "", "")
	if v := h.state().Volume; v != 30 {
		t.Errorf("the volume is %d, want 30", v)
	}
	h.wantKeys() // over DLNA, not keys
}

func TestSound_StepsAreKeys(t *testing.T) {
	h := newTV(t)
	for arg, key := range map[string]string{"up": "KEY_VOLUP", "+": "KEY_VOLUP", "down": "KEY_VOLDOWN", "-": "KEY_VOLDOWN"} {
		h.sim.Set(to{"clear": true})
		h.Rimokon("vol", arg).Want(0, "", "")
		h.wantKeys(key)
	}
}

func TestSound_ABadLevel(t *testing.T) {
	h := newTV(t)
	for _, arg := range []string{"loud", "-5", "150", ""} {
		h.Rimokon("vol", arg).Want(2, "", "rimokon: the volume is a number from 0 to 100, up or down\n")
	}
}

func TestSound_MuteAndUnmute(t *testing.T) {
	h := newTV(t)
	h.Rimokon("mute").Want(0, "", "")
	if !h.state().Muted {
		t.Error("the TV isn't muted")
	}
	h.Rimokon("status").Want(0, strings.Replace(on, "volume:  15", "volume:  15 (muted)", 1), "") // every remote's mute key goes by it (#759)
	h.Rimokon("status", "--json").Want(0, h.statusJSON(h.host, `"muted": false`, `"muted": true`), "")
	h.Rimokon("unmute").Want(0, "", "")
	if h.state().Muted {
		t.Error("the TV is still muted")
	}
	h.Rimokon("status").Want(0, on, "")
	h.wantKeys() // over DLNA, not KEY_MUTE (a toggle)
}

func TestSound_InStandbyDLNASaysSo(t *testing.T) {
	t.Parallel()
	// dlna's own message and exit code come through
	for _, args := range [][]string{{"vol"}, {"vol", "20"}, {"mute"}, {"unmute"}} {
		t.Run(name(args), func(t *testing.T) {
			h := newTV(t)
			h.sim.Set(to{"power": "standby"})
			h.Rimokon(args...).Want(1, "", "rimokon: the TV didn't answer DLNA discovery. Is it on? If it is, the firewall is "+
				"probably dropping the reply. Fix it once with: rimokon firewall\n")
		})
	}
}

func TestKeys_SharedNamesBecomeSamsungs(t *testing.T) {
	h := newTV(t)
	h.Rimokon("key", "back", "ok", "select", "volumeup", "volumedown", "channelup", "channeldown", "input", "fastforward", "rew",
		"blue", "up", "home").Want(0, "", "")
	h.wantKeys("KEY_RETURN", "KEY_ENTER", "KEY_ENTER", "KEY_VOLUP", "KEY_VOLDOWN", "KEY_CHUP", "KEY_CHDOWN", "KEY_SOURCE",
		"KEY_FF", "KEY_REWIND", "KEY_CYAN", "KEY_UP", "KEY_HOME")
}

func TestKeys_Info(t *testing.T) {
	// KEY_INFO, which Samsung lists (Info, 457): what it does on a Tizen TV is unverified (#305)
	h := newTV(t)
	h.Rimokon("key", "info").Want(0, "", "")
	h.wantKeys("KEY_INFO")
}

func TestKeys_RawCodesPassThrough(t *testing.T) {
	h := newTV(t)
	h.Rimokon("key", "KEY_MENU", "key_tools").Want(0, "", "")
	h.wantKeys("KEY_MENU", "KEY_TOOLS")
}

func TestKeys_AGapBetweenKeys(t *testing.T) {
	// The whole command needs two 200ms waits. The driver's sender-side
	// tests assert each wait independently: queued frames can be read
	// back-to-back when the simulated TV's reader was delayed (#524).
	h := newTV(t)
	began := time.Now()
	h.Rimokon("key", "up", "down", "left").Did("", "")
	if elapsed := time.Since(began); elapsed < 400*time.Millisecond {
		t.Errorf("three keys took %v, want at least 400ms", elapsed)
	}
	h.Until("all three keys to arrive", func() bool { return len(h.state().Keys) >= 3 })
	h.wantKeys("KEY_UP", "KEY_DOWN", "KEY_LEFT")
	if got := h.state().Clients; len(got) != 1 || got[0] != "Beam" {
		t.Errorf("keys used connections %q, want one", got)
	}
}

func TestKeys_NoKeys(t *testing.T) {
	newTV(t).Rimokon("key").Want(2, "", "rimokon: usage: rimokon tv key UP|DOWN|ENTER|RETURN|HOME|... (several allowed)\n")
}

func TestKeys_TheTVOff(t *testing.T) {
	h := newTV(t)
	h.tv(nowhere)
	h.Rimokon("key", "up").WantMatch(1, "", didntTake(".+"))
}

func TestKeys_InStandby(t *testing.T) {
	// The WebSocket isn't served in standby: the handshake's 503 is the reason
	h := newTV(t)
	h.sim.Set(to{"power": "standby"})
	h.Rimokon("key", "up").WantMatch(1, "", didntTake("Handshake status 503 Service Unavailable.*"))
}

func TestKeys_ATVThatNeverAnswers(t *testing.T) {
	t.Parallel()
	// Ten seconds for the connect message. It may hang, or have forgotten this computer and ask somebody again.
	for what, set := range map[string]to{"it hangs": {"silent": []string{"ws"}}, "it asks again": {"forget": true, "pairing_delay_ms": 30000}} {
		t.Run(what, func(t *testing.T) {
			h := newTV(t)
			h.sim.Set(set)
			h.Rimokon("key", "up").Want(1, "", "rimokon: the TV didn't take the key press (Connection timed out). "+
				"Is it on and paired? If it asks whether to allow this computer, run: rimokon -t living pair\n")
		})
	}
}

func TestKeys_MediaKeys(t *testing.T) {
	h := newTV(t)
	for cmd, key := range map[string]string{"play": "KEY_PLAY", "pause": "KEY_PAUSE", "stop": "KEY_STOP", "ff": "KEY_FF", "rew": "KEY_REWIND"} {
		for _, args := range [][]string{{cmd}, {"tv", cmd}} {
			h.sim.Set(to{"clear": true})
			h.Rimokon(args...).Want(0, "", "")
			h.wantKeys(key)
		}
	}
}

func TestKeys_AMediaKeyWithTheTVOff(t *testing.T) {
	h := newTV(t)
	h.tv(nowhere)
	h.Rimokon("pause").WantMatch(1, "", didntTake(".+"))
}

func TestInputs_NoArgumentOpensTheSourceMenu(t *testing.T) {
	h := newTV(t)
	h.Rimokon("input").Want(0, "", "")
	h.wantKeys("KEY_SOURCE")
}

func TestInputs_HDMIN(t *testing.T) {
	h := newTV(t)
	h.Rimokon("input", "3").Want(0, "", "")
	h.wantKeys("KEY_HDMI3")
	if s := h.state().Source; s != "HDMI3" {
		t.Errorf("the TV shows %s", s)
	}
}

func TestInputs_ABadInput(t *testing.T) {
	newTV(t).Rimokon("input", "hdmi2").Want(2, "", "rimokon: usage: rimokon tv input [N]   (N = HDMI number)\n")
}

func TestUnsupported_WhatSamsungCant(t *testing.T) {
	// Report the same refusal for any arguments without contacting the TV.
	h := newTV(t)
	for _, c := range []struct {
		what string
		args []string
	}{
		{"show a message", []string{"notify", "hi"}}, {"show a message", []string{"notify"}},
		{"close apps", []string{"close", "netflix"}}, {"close apps", []string{"close"}}, {"type", []string{"type", "hello"}},
		{"type", []string{"type"}}, {"type on an app's letter grid", []string{"gridtype", "hello"}},
		{"take a screenshot", []string{"shot"}}, {"take a screenshot", []string{"shot", "x.txt"}}, {"take a screenshot", []string{"peek"}},
		{"turn its screen off or on", []string{"tv", "screen", "off"}}, {"turn its screen off or on", []string{"tv", "screen"}},
	} {
		h.Rimokon(c.args...).Want(2, "", cant(c.what))
		if c.args[0] != "tv" {
			h.Rimokon(append([]string{"tv"}, c.args...)...).Want(2, "", cant(c.what))
		}
	}
	h.wantUntouched()
}

func TestUnsupported_WhatOnlyLGHas(t *testing.T) {
	h := newTV(t)
	h.Rimokon("tv", "foreground").Want(2, "", cant("say which app is on screen"))
	h.Rimokon("tv", "devmode").Want(2, "", cant("use LG's Developer Mode"))
	for _, args := range [][]string{{"frob"}, {"find"}, {"tv", "on"}} {
		h.Rimokon(append([]string{"tv"}, args...)...).Want(2, "", "rimokon: unknown command '"+args[0]+"'; see: rimokon tv --help\n")
	}
}

const remoteHelp = "remote: arrows move · Enter OK · Backspace back · h home · s source · i info\r\n" +
	"        + / - volume · m mute · space pause · p play · q quit\r\n"

// types types a key, once, and waits for the TV to have had n keys in all.
func (h *home) types(tm *contract.Terminal, key string, n int) {
	h.t.Helper()
	tm.Type(key)
	h.Until("the TV to have the key", func() bool { return len(h.state().Keys) >= n })
}

func TestRemote_NeedsATerminal(t *testing.T) {
	newTV(t).Rimokon("remote").Want(1, "", "rimokon: remote needs a terminal\n")
}

func TestRemote_KeysFromTheTerminal(t *testing.T) {
	h := newTV(t)
	tm := h.Terminal("remote")
	tm.WaitFor("q quit\r\n")
	tm.WaitRaw()
	for i, key := range []string{"\x1b[A", "h", "+"} {
		h.types(tm, key, i+1)
	}
	tm.Type("q")
	tm.WantEnd(0)
	h.wantKeys("KEY_UP", "KEY_HOME", "KEY_VOLUP")
	if !strings.HasPrefix(tm.Screen(), remoteHelp) {
		t.Errorf("the terminal shows %q", tm.Screen())
	}
}

func TestRemote_TheTerminalGoesAway(t *testing.T) {
	// Its window closed: rimokon remote ends, exit 0, with nothing on stderr
	h := newTV(t)
	tm := h.KeysTerminal("remote")
	tm.WaitRaw()
	h.types(tm, "h", 1)
	tm.HangUp()
	tm.Wait().WantMatch(0, anything, "")
	h.wantKeys("KEY_HOME")
}

func TestRemote_ATerminalNobodyReads(t *testing.T) {
	// Neither raw mode nor the end of the remote waits for its output to be read: on macOS a
	// terminal's settings changed with TCSADRAIN do (Linux never waits)
	h := newTV(t)
	tm := h.UnreadTerminal("remote")
	tm.WaitRaw()
	h.types(tm, "h", 1)
	tm.Type("q")
	tm.WantEnd(0)
	h.wantKeys("KEY_HOME")
}

// twoTVs is newTV with another, bedroom, that's off.
func twoTVs(t *testing.T) *home {
	h := newTV(t)
	h.ConfigTOML("default = 'living'\n[tv.living]\nmac = '" + (mac) + "'\nkind = 'samsung'\nhost = '" + (h.host) + "'\n[tv.bedroom]\nkind = 'samsung'\nhost = '" + (nowhere) + "'\n")
	return h
}

func TestWhichTV_TheCurrentTV(t *testing.T) { twoTVs(t).Rimokon("vol").Want(0, "15\n", "") }

func TestWhichTV_TheTVNamedFirst(t *testing.T) {
	h := twoTVs(t)
	for _, args := range [][]string{{"living", "vol"}, {"liv", "vol"}, {"-t", "living", "vol"}, {"--tv=living", "vol"}} {
		h.Rimokon(args...).Want(0, "15\n", "")
	}
	h.Rimokon("bedroom", "status").Want(0, "", "rimokon: bedroom: TV not reachable. Is it on? Try: rimokon on\n")
	h.Rimokon("-t", "bed", "off").Want(0, "already off\n", "")
}
