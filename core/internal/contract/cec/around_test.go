//go:build linux

package cec

// A linked speaker, rimokon adapters, rimokon setup and other commands around the TV itself.

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// With a speaker linked to the TV, rimokon status has its line too, and rimokon vol and mute are the
// speaker's; the pipe, the keys and rimokon tv vol and mute are the TV's own all the same.

// linked is a home whose TV is linked to a speaker nobody answers at.
func linked(t *testing.T) *home {
	h := newTV(t, "auto")
	h.ConfigTOML("default = 'desk'\n[tv.desk]\nspeaker = 'den'\nkind = 'cec'\nhost = 'auto'\n[speaker.den]\nkind = 'heos'\nhost = '127.0.0.9'\n")
	return h
}

func TestSpeakerLinked_ThePipe(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"pipe"}, {"tv", "pipe"}} {
		t.Run(name(args), func(t *testing.T) {
			h := linked(t)
			h.Input("key up\n").Rimokon(args...).Want(0, active+ready, "")
			h.wantSent(append(withSelf("pow 0"), press("01")...)...)
		})
	}
}

func TestSpeakerLinked_StatusAndTheTVsVolume(t *testing.T) {
	t.Parallel()
	// rimokon status asks both; rimokon tv vol and mute are the TV's own
	for _, c := range []struct {
		args []string
		out  string
		sent []string
	}{
		{[]string{"status"}, on + "heos:    volume ?\n", withSelf("pow 0", "name 0", "gas")},
		{[]string{"tv", "vol", "up"}, "", append(withSelf("volup"), press("41")...)},
		{[]string{"tv", "mute"}, "", append(withSelf("gas"), press("65")...)},
	} {
		t.Run(name(c.args), func(t *testing.T) {
			h := linked(t)
			h.Rimokon(c.args...).Want(0, c.out, "")
			h.wantSent(c.sent...)
		})
	}
}

func TestSpeakerLinked_BusyStatusStillSaysTimerAndSpeaker(t *testing.T) {
	h := linked(t)
	// A synthetic port name that is also loopback lets the seal read the
	// timer's identity JSON. Both the adapter and the timer remain scratch.
	h.ConfigTOML("default = 'desk'\n[tv.desk]\nspeaker = 'den'\nkind = 'cec'\nhost = '127.0.0.1'\n[speaker.den]\nkind = 'heos'\nhost = '127.0.0.9'\n")
	h.Rimokon("tv", "off", "--in", "45m").WantMatch(0,
		`^desk turns off in 45 min, at [0-9]{2}:[0-9]{2} \(cancel: rimokon -t desk tv off --cancel\)\n$`, "")
	defer func() { h.Rimokon("tv", "off", "--cancel").Want(0, "cancelled desk's sleep timer\n", "") }()
	release := h.holdAdapter()
	defer release()
	h.With(impatient).Rimokon("status").Want(1, "sleep:   off in 45 min\nheos:    volume ?\n", busy)
	h.wantUntouched()
}

func TestSpeakerLinked_Keys(t *testing.T) {
	h := linked(t)
	h.Rimokon("key", "up").Want(0, "", "")
	h.wantSent(keyed("01")...)
}

// A scene can contain commands for the TV and the computer.
func TestAScene(t *testing.T) {
	h := newTV(t, "auto")
	must(t, os.Mkdir(h.Path("config/rimokon/scenes"), 0o700))
	h.File("config/rimokon/scenes/evening", "on\nkey up\nadapters\ntv app x\n", 0o600)
	h.Rimokon("evening").Want(2, "> rimokon on\n"+turnedOn+"> rimokon key up\n> rimokon adapters\n"+usb+"> rimokon tv app x\n",
		"rimokon: the desk (cec) can't open apps\n")
	h.wantSent(append([]string{"on 0"}, keyed("01")...)...)
}

func TestCommands_TheKeysTheRemotesAndCompletionsSend(t *testing.T) {
	keys := []string{"UP", "DOWN", "LEFT", "RIGHT", "ENTER", "BACK", "HOME", "MENU", "INFO", "VOLUMEUP", "VOLUMEDOWN",
		"MUTE", "PLAY", "PAUSE", "PLAYPAUSE"}
	completion, err := os.ReadFile(contract.Repo(".local/share/bash-completion/completions/rimokon"))
	must(t, err)
	offered := regexp.MustCompile(`_rimokon_cectv_keys="([^"]+)"`).FindSubmatch(completion)
	if offered == nil {
		t.Fatal("the completion offers no keys")
	}
	newTV(t, "auto").Rimokon(append([]string{"key"}, append(keys, strings.Fields(string(offered[1]))...)...)...).Want(0, "", "")
}

func TestCommands_CastAndFirewall(t *testing.T) {
	h := newTV(t, "auto")
	h.Stub("cast", `printf '%s\n' "$*" >>"$HOME/cast-calls"`)
	calls := func() string {
		b, err := os.ReadFile(h.Path("cast-calls"))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return string(b)
	}
	h.Rimokon("cast", "movie.mkv").WantMatch(2, "", `(?s).*can't cast.*`)
	h.Rimokon("cast", "add", "movie.mkv").WantMatch(2, "", `(?s).*can't cast.*`)
	if got := calls(); got != "" {
		t.Errorf("a refused cast ran the tool: %q", got)
	}
	h.Rimokon("cast", "status").Want(0, "", "")
	if got := calls(); got != "status\n" {
		t.Errorf("cast ran as %q", got)
	}
	// An explicit RIMOKON_CAST_HOST is a different device, even when a CEC TV is selected.
	h.With("RIMOKON_CAST_HOST=127.250.250.250").Rimokon("cast", "movie.mkv").Want(0, "", "")
	if got := calls(); got != "status\nplay movie.mkv\n" {
		t.Errorf("cast with an explicit host ran as %q", got)
	}
	h.Rimokon("firewall").Want(0, "desk is controlled over HDMI-CEC, with no network, so there's nothing to let through.\n", "")
}

func TestCommands_WaitTV(t *testing.T) {
	h := newTV(t, "auto")
	h.Rimokon("wait-tv", "5").Want(0, "waiting for the TV (up to 5s)...\n", "")
	h.With("CEC_STUB_POWER=standby").Rimokon("wait-tv", "1").Want(1, "waiting for the TV (up to 1s)...\n",
		"rimokon: TV didn't come up within 1s\n")
}

// Invalid TOML settings: Rimokon says which line, and nothing reaches the TV
func TestSettingsThatArentPlain(t *testing.T) {
	h := newTV(t, "auto")
	h.ConfigTOML("default = 'desk'\n[tv.desk]\nkind = 'cec'\nhost = 'auto'\naddr = $A\n")
	h.Rimokon("on").Want(2, "", "rimokon: "+h.Path("config/rimokon/config.toml")+":5: invalid TOML settings\n")
	h.wantRuns()
}

func TestCommands_TheOtherNamesOfItsKind(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"hdmi", "HDMICEC", "cec"} {
		t.Run(kind, func(t *testing.T) {
			h := newTV(t, "auto")
			h.ConfigTOML("default = 'desk'\n[tv.desk]\nkind = '" + (kind) + "'\nhost = 'auto'\n")
			h.Rimokon("tv", "key", "up").Want(0, "", "")
			h.wantSent(keyed("01")...)
		})
	}
}

func (h *home) rimokonLog() string {
	h.t.Helper()
	b, err := os.ReadFile(h.Path("state/rimokon/rimokon.log"))
	must(h.t, err)
	return string(b)
}

func TestCommands_AnErrorIsTheLogLines(t *testing.T) {
	h := newTV(t, "auto")
	h.With(noAdapters).Rimokon("on").Want(1, "", noAdapter)
	if log := h.rimokonLog(); !regexp.MustCompile(` ERROR \[\d+\] (tv )?on: exit 1 in \S+: (rimokon: )?no HDMI-CEC adapter found`).MatchString(log) {
		t.Errorf("the log says %q", log)
	}
}

// rimokon adapters [--json]: the CEC adapters on this computer, with no TV set up too.

func TestAdaptersCommand_ListsThem(t *testing.T) {
	h := newTV(t, "auto")
	h.Rimokon("adapters").Want(0, usb, "")
	h.wantRuns([]string{"-l"})
	h.With("CEC_STUB_ADAPTERS=/dev/cec0,/dev/ttyACM0").Rimokon("adapters").Want(0, "/dev/cec0        Linux\n"+usb, "")
	h.Rimokon("adapters", "--json").Want(0, usbJSON, "")
	h.With(noAdapters).Rimokon("adapters").Want(0, noneFound, "")
	h.With(noAdapters).Rimokon("adapters", "--json").Want(0, "[]\n", "")
}

func TestAdaptersCommand_WhateverIsSetUp(t *testing.T) {
	h := newTV(t, "auto")
	h.Rimokon("desk", "adapters").Want(0, usb, "")
	h.Rimokon("-t", "nosuch", "adapters").Want(0, usb, "")
	for _, config := range []string{"", "default = 'gone'\n[tv.desk]\nkind = 'cec'\nhost = 'auto'\n", "[tv.den]\nkind = 'lg'\nhost = '127.250.250.250'\n",
		"[tv.desk]\nkind = 'cec'\nhost = 'auto'\nX=$HOME"} {
		h.ConfigTOML(config)
		h.Rimokon("adapters").Want(0, usb, "")
	}
	h.Rimokon("-t", "nosuch", "adapters").Want(0, usb, "")
}

func TestAdaptersCommand_Usage(t *testing.T) {
	h := newTV(t, "auto")
	h.Rimokon("adapters", "x").Want(2, "", "rimokon: usage: rimokon adapters [--json]\n")
	h.Rimokon("adapters", "--json", "x").Want(2, "", "rimokon: usage: rimokon adapters [--json]\n")
	h.wantUntouched()
}

func TestAdaptersCommand_Failures(t *testing.T) {
	h := newTV(t, "auto")
	release := h.holdAdapter()
	h.With(impatient).Rimokon("adapters").Want(1, "", strings.Replace(busy, "cectv", "rimokon", 1))
	h.wantUntouched()
	release()
	must(t, os.Remove(h.Path("bin/cec-client")))
	h.Rimokon("adapters").WantMatch(1, "", `rimokon: cec-client isn't installed\. [^\n]+\n`)
}

func TestAdaptersCommand_ItsLineInTheLog(t *testing.T) {
	h := newTV(t, "auto")
	h.Rimokon("adapters").Want(0, usb, "")
	if log := h.rimokonLog(); !regexp.MustCompile(`\A\S+ rimokon INFO \[\d+\] adapters: exit 0 in \S+\n\z`).MatchString(log) {
		t.Errorf("the log says %q", log)
	}
}

// rimokon setup finds an adapter as rimokon adapters does and checks the TV as rimokon tv status does.

// toSetUp is a home with nothing set up. (With RIMOKON_NO_DISCOVERY the network isn't searched.)
func toSetUp(t *testing.T) *home {
	h := newTV(t, "auto")
	h.ConfigTOML("")
	return h
}

// wantSaved checks what rimokon setup saved for the TV it calls name ("": it saved none).
func (h *home) wantSaved(name, value string) {
	h.t.Helper()
	settings, err := config.ReadSettings(h.Path("config/rimokon/config.toml"))
	must(h.t, err)
	_, tvs := config.TVs(settings)
	saved := ""
	if tv := tvs[name]; tv != nil {
		saved = config.FormatTV(tv)
	}
	if saved != value {
		h.t.Errorf("tv.%s is %q, want %q", name, saved, value)
	}
}

func contains(s string) string { return "(?s).*" + regexp.QuoteMeta(s) + ".*" }

const anything = "(?s).*"

func TestSetup_ItOffersTheTVOnTheAdapter(t *testing.T) {
	h := toSetUp(t)
	h.Rimokon("setup").WantMatch(0, contains("HDMI-CEC"), contains("the TV answers over HDMI-CEC"))
	h.wantSaved("cec", "cec auto")
	// run again, it knows the TV it set up
	h.Rimokon("setup").WantMatch(0, contains("[set up as cec]"), anything)
	h.wantSaved("cec2", "")
}

func TestSetup_WithAnotherTVCurrent(t *testing.T) {
	// The one it has just set up is the one it asks, not the current one (which answers nothing)
	h := toSetUp(t)
	h.ConfigTOML("default = 'bed'\n[tv.bed]\nkind = 'samsung'\nhost = '127.250.250.250'\n")
	h.Rimokon("setup").WantMatch(0, anything, contains("the TV answers over HDMI-CEC"))
	h.wantSaved("cec", "cec auto")
}

func TestSetup_TheFirewallIsntItsBusiness(t *testing.T) {
	// It isn't cast to, so a firewall that's on isn't mentioned
	h := toSetUp(t)
	h.Stub("ufw", "exit 1")
	h.Stub("systemctl", `[ "$*" = "is-active -q ufw" ]`)
	r := h.Rimokon("setup")
	r.WantMatch(0, anything, anything)
	h.wantSaved("cec", "cec auto")
	if strings.Contains(r.Out+r.Err, "firewall") {
		t.Errorf("it speaks of the firewall: %q, %q", r.Out, r.Err)
	}
}

func TestSetup_OneSetUpBeforeThatDoesntAnswer(t *testing.T) {
	// It keeps its line, what's on it and its place
	h := toSetUp(t)
	const config = "default = 'desk'\n[tv.desk]\nkind = 'cec'\nhost = 'auto'\naddr = 4\nspeaker = 'den'\n[tv.bed]\nkind = 'samsung'\nhost = '127.250.250.250'\n[speaker.den]\nkind = 'heos'\nhost = '127.250.250.251'\n"
	h.File("config/rimokon/config.toml", config, 0o600)
	h.With("CEC_STUB_POWER=unknown").Rimokon("setup").WantMatch(0, contains("[set up as desk]"), contains("turn on CEC in its settings"))
	b, err := os.ReadFile(h.Path("config/rimokon/config.toml"))
	must(t, err)
	if string(b) != config {
		t.Errorf("the config is %q, want %q", b, config)
	}
}

func TestSetup_TwoAdapters(t *testing.T) {
	h := toSetUp(t)
	two := h.With("CEC_STUB_ADAPTERS=/dev/cec0,/dev/ttyACM0")
	two.Rimokon("setup").WantMatch(1, anything, contains("found 2 TVs"))
	two.Rimokon("setup", "/dev/ttyACM0").WantMatch(0, anything, anything)
	h.wantSaved("cec", "cec /dev/ttyACM0")
	// the other adapter unplugged: setup still knows the TV saved under this one's port
	h.With("CEC_STUB_ADAPTERS=/dev/ttyACM0").Rimokon("setup").WantMatch(0, contains("[set up as cec]"), anything)
	h.wantSaved("cec2", "")
}

func TestSetup_ATVThatDoesntAnswerYet(t *testing.T) {
	h := toSetUp(t)
	h.With("CEC_STUB_POWER=unknown").Rimokon("setup").WantMatch(0, anything, contains("turn on CEC in its settings"))
	h.wantSaved("cec", "cec auto")
}

func TestSetup_NoAdapterOrNoCecClient(t *testing.T) {
	h := toSetUp(t)
	h.With(noAdapters).Rimokon("setup").WantMatch(1, anything, contains("no TV found"))
	release := h.holdAdapter() // rimokon adapters fails: no TV there, as none found
	h.With(impatient).Rimokon("setup").WantMatch(1, anything, contains("no TV found"))
	release()
	must(t, os.Remove(h.Path("bin/cec-client")))
	h.Rimokon("setup").WantMatch(1, anything, contains("no TV found"))
}
