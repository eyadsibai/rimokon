//go:build linux || darwin

package lg

// rimokon tv <command>, the TV's own commands and a linked speaker.

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestCommands_UnknownTVKind(t *testing.T) {
	h := newTV(t)
	h.tvs("living", tvSettings("living", "lg", h.host), tvSettings("box", "bose", nowhere))
	for _, args := range [][]string{{"-t", "box", "status"}, {"box", "vol", "5"}, {"-t", "box", "on"}, {"box", "off"}} {
		h.Rimokon(args...).Want(1, "", "rimokon: TV 'box' has an unknown kind 'bose' (lg, samsung, androidtv, firetv, roku, chromecast, dlna or cec)\n")
	}
}

// Invalid TOML types are refused before any command reaches the TV.
func TestSettingsThatArentPlain(t *testing.T) {
	h := newTV(t)
	before := h.state()
	conf := h.Path(config)
	h.ConfigTOML("default = ['living']\n" + tvSettings("living", "lg", h.host) + tvSettings("box", "dlna", nowhere))
	for _, args := range [][]string{{"-t", "box", "status"}, {"vol"}, {"off"}} {
		h.Rimokon(args...).Want(2, "", "rimokon: "+conf+":1: invalid or unknown TOML setting 'default'\n")
	}
	h.ConfigTOML("default = 'living'\n" + tvSettings("living", "lg", h.host, "mac = true"))
	for _, args := range [][]string{{"vol"}, {"on"}} {
		h.Rimokon(args...).Want(2, "", "rimokon: "+conf+":5: invalid or unknown TOML setting 'tv.living.mac'\n")
	}
	if after := h.state(); after.Registrations != before.Registrations || after.Power != before.Power || after.Volume != before.Volume {
		t.Errorf("invalid settings reached the TV: before %+v after %+v", before, after)
	}
}

func TestSpeakerLinked_ALinkedSpeaker(t *testing.T) {
	// Volume goes to the speaker (nothing answers at its
	// address); status adds its line
	h := newTV(t)
	h.speaker()
	h.wantSpeakerCommands()
}

func TestSpeakerLinked_ASpeakerTheConfigPicks(t *testing.T) {
	// RIMOKON_SPEAKER in the config, with none linked to the TV: volume goes to it
	h := newTV(t)
	h.ConfigTOML("default = 'living'\n[tv.living]\nkind = 'lg'\nhost = '" + (h.host) + "'\n[speaker.den]\nkind = 'heos'\nhost = '" + (nowhere) + "'\n[environment]\nRIMOKON_SPEAKER = 'den'\n")
	h.wantSpeakerCommands()
}

func (h *home) wantSpeakerCommands() {
	h.t.Helper()
	const err = `rimokon: (?:can't reach the HEOS speaker \(port 1255\): [^\n]+|the HEOS speaker didn't answer \(port 1255\))\n`
	for _, args := range [][]string{{"vol"}, {"mute"}} {
		h.Rimokon(args...).WantMatch(1, "", err)
		h.wantVolume(12, false)
	}
	h.Rimokon("status").Want(0, status+"heos:    volume ?\n", "")
	r := h.Rimokon("status", "--json")
	r.WantMatch(0, "(?s).*", "")
	var got struct {
		Speaker struct {
			ID        string
			Kind      string
			Reachable bool
		}
		TV struct { // what the TV says stays the TV's
			Reachable  bool
			Power, App string
			Volume     any
		}
	}
	must(h.t, json.Unmarshal([]byte(r.Out), &got))
	if got.Speaker.ID != "den" || got.Speaker.Kind != "heos" || got.Speaker.Reachable {
		h.t.Errorf("rimokon status --json: speaker %+v", got.Speaker)
	}
	if got.TV.Power != "Active" || got.TV.App != liveTV || got.TV.Volume != 12.0 || !got.TV.Reachable {
		h.t.Errorf("rimokon status --json: TV %+v", got.TV)
	}
	h.wantVolume(12, false)
}

func TestTVCommands_StatusIsTheTVsAlone(t *testing.T) {
	h := newTV(t)
	h.Rimokon("tv", "status").Want(0, status, "")
	h.speaker()
	h.Rimokon("tv", "status").Want(0, status, "")
}

func TestTVCommands_VolumeIsTheTVsWithASpeakerLinked(t *testing.T) {
	h := newTV(t)
	h.speaker()
	h.Rimokon("tv", "vol", "30").Want(0, "", "")
	h.Rimokon("tv", "volume").Want(0, "30\n", "")
	h.Rimokon("tv", "mute").Want(0, "", "")
	h.wantVolume(30, true)
}

func TestTVCommands_HostAndForeground(t *testing.T) {
	h := newTV(t)
	h.Rimokon("tv", "host").Want(0, h.host+"\n", "")
	h.Rimokon("tv", "foreground").Want(0, liveTV+"\n", "")
	h.sim.Set(to{"app": "netflix"})
	h.Rimokon("tv", "foreground").Want(0, "netflix\n", "")
}

func TestTVCommands_AppsAsLgtvListedThem(t *testing.T) {
	h := newTV(t)
	r := h.Rimokon("tv", "apps", "--json")
	if r.Code != 0 || r.Err != "" || strings.Count(r.Out, "\n") != 1 {
		t.Fatalf("rimokon tv apps --json: exit %d, %q, %q", r.Code, r.Out, r.Err)
	}
	var apps []map[string]any
	must(t, json.Unmarshal([]byte(r.Out), &apps))
	var table strings.Builder
	for _, a := range apps {
		_, hasID := a["id"]
		_, hasName := a["name"]
		if len(a) != 2 || !hasID || !hasName {
			t.Errorf("an app listed as %v, want an id and a name", a)
		}
		fmt.Fprintf(&table, "%-28v %v\n", a["name"], a["id"])
	}
	if len(apps) == 0 {
		t.Error("no apps listed")
	}
	h.Rimokon("tv", "apps").Want(0, table.String(), "")
}

func TestTVCommands_AScenesLines(t *testing.T) {
	h := newTV(t)
	h.scene("evening", "# an evening in\nvol 20\nnotify hello\ntv screen off\n")
	h.Home.Rimokon("evening").Want(0, "> rimokon vol 20\n> rimokon notify hello\n> rimokon tv screen off\n", "")
	if s := h.state(); s.Volume != 20 || !reflect.DeepEqual(s.Toasts, []string{"hello"}) || s.Power != "Screen Off" {
		t.Errorf("the TV: volume %d, toasts %q, power %q; want 20, [hello], Screen Off", s.Volume, s.Toasts, s.Power)
	}
}

func TestTVCommands_WaitTV(t *testing.T) {
	// Wait for the TV to answer.
	h := newTV(t)
	h.Home.Rimokon("wait-tv", "5").Want(0, "waiting for the TV (up to 5s)...\n", "")
}

func TestCommands_HelpAndUnknown(t *testing.T) {
	h := newTV(t)
	r := h.Rimokon("help")
	if r.Code != 0 || r.Out == "" || r.Err != "" {
		t.Errorf("rimokon help: exit %d, stdout %q, stderr %q", r.Code, r.Out, r.Err)
	}
	h.Rimokon("nope", "x").Want(2, "", "rimokon: unknown command or scene 'nope' (rimokon --help, rimokon scenes)\n")
}
