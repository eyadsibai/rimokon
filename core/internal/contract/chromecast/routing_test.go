//go:build linux || darwin

package chromecast

import (
	"testing"
	"time"
)

func TestRouting_Unsupported(t *testing.T) {
	h := newCast(t)
	for _, tc := range []struct {
		what string
		args []string
	}{
		{"press keys", []string{"key", "up"}}, {"press keys", []string{"tv", "key", "up"}}, {"open apps", []string{"app", "netflix"}},
		{"switch inputs", []string{"input"}}, {"switch inputs", []string{"input", "hdmi1"}}, {"open a link", []string{"open", "http://x"}},
		{"type", []string{"type", "hi"}}, {"close apps", []string{"close", "x"}}, {"run a pipe", []string{"pipe"}},
		{"run a remote", []string{"remote"}}, {"pair; it works without", []string{"pair"}}, {"take a screenshot", []string{"shot"}},
		{"take a screenshot", []string{"peek"}}, {"type on an app's letter grid", []string{"gridtype", "a"}},
		{"wind what's on it", []string{"ff"}}, {"wind what's on it", []string{"rew"}}, {"list its apps", []string{"tv", "apps"}},
	} {
		h.Rimokon(tc.args...).Want(2, "", cant(tc.what))
	}
	h.Rimokon("tv", "bogus").Want(2, "", "rimokon: unknown command 'bogus'; see: rimokon tv --help\n")
	h.Rimokon("notify", "hi").Want(2, "", "rimokon: the kitchen (chromecast) can't show a message\n")
	h.wantNoMessages()
	for _, args := range [][]string{{"apps", "--all"}, {"apps", "--all", "--json"}} {
		h.Rimokon(args...).Want(2, "", "rimokon: the kitchen (chromecast) can't list its apps\n")
	}
	h.Rimokon("tv").Want(0, h.Rimokon("tv", "--help").Out, "")
}

func TestRouting_NoAddress(t *testing.T) {
	h := newCast(t)
	h.ConfigTOML("default = 'kitchen'\n[tv.kitchen]\nkind = 'chromecast'\n")
	err := "rimokon: set the TV's host in " + h.Path("config/rimokon/config.toml") + " (or run: rimokon setup)\n"
	for _, args := range [][]string{
		{"vol"}, {"vol", "20"}, {"tv", "vol"}, {"on"}, {"tv", "on"}, {"mute"}, {"play"}, {"youtube", video}, {"tv", "host"},
		{"tv", "status"},
	} {
		h.Rimokon(args...).Want(1, "", err)
	}
	h.Rimokon("status").Want(0, "", err)
	h.wantNoMessages()

	p := h.Start("wait-tv", "60")
	p.CloseInput()
	h.Within(30*time.Second, "wait-tv without an address to exit", p.Ended)
	p.Wait().Want(1, "", err)

	for _, args := range [][]string{{"status"}, {"tv", "status"}, {"wait-tv", "20"}} {
		h.With("RIMOKON_CAST_HOST="+h.sim.Host()).Rimokon(args...).WantMatch(0, `(?s).*`, "")
	}
}

func TestRouting_SelectByName(t *testing.T) {
	h := newCast(t)
	h.ConfigTOML("default = 'den'\n[tv.kitchen]\nkind = 'chromecast'\nhost = '" + (h.sim.Host()) + "'\n[tv.den]\nkind = 'chromecast'\nhost = '" + (nowhere) + "'\n")
	for _, args := range [][]string{{"kitchen", "vol"}, {"kitchen", "tv", "vol"}, {"-t", "kitchen", "vol"}, {"kit", "vol"}} {
		h.Rimokon(args...).Want(0, "30\n", "")
	}
	h.With("RIMOKON_TV=kitchen").Rimokon("vol").Want(0, "30\n", "")
	h.Rimokon("vol").Want(1, "", "rimokon: den: can't reach the Cast device\n")
}

func TestRouting_KindAliasesAndAddressOverride(t *testing.T) {
	h := newCast(t)
	for _, kind := range []string{"googlecast", "nest", "ChromeCast"} {
		h.ConfigTOML("default = 'kitchen'\n[tv.kitchen]\nkind = '" + (kind) + "'\nhost = '" + (h.sim.Host()) + "'\n")
		h.Rimokon("vol").Want(0, "30\n", "")
		h.Rimokon("tv", "vol").Want(0, "30\n", "")
	}
	h.tv(nowhere)
	h.With("RIMOKON_CAST_HOST="+h.sim.Host()).Rimokon("vol").Want(0, "30\n", "")
	h.tv(h.sim.Host())
	h.Rimokon("tv", "host").Want(0, h.sim.Host()+"\n", "")
}

func TestSpeaker_LinkedButOff(t *testing.T) {
	h := newCast(t)
	h.ConfigTOML("default = 'kitchen'\n[tv.kitchen]\nspeaker = 'den'\nkind = 'chromecast'\nhost = '" + (h.sim.Host()) + "'\n[speaker.den]\nkind = 'heos'\nhost = '" + (nowhere) + "'\n")
	h.Rimokon("tv", "vol", "20").Want(0, "", "")
	h.wantVolume(20, false)
	h.Rimokon("tv", "mute").Want(0, "", "")
	h.wantVolume(20, true)
	h.Rimokon("tv", "unmute").Want(0, "", "")
	h.wantVolume(20, false)

	h.reset()
	const err = `rimokon: (?:can't reach the HEOS speaker \(port 1255\): [^\n]+|the HEOS speaker didn't answer \(port 1255\))\n`
	h.Rimokon("vol", "20").WantMatch(1, "", err)
	h.wantNoMessages()
	h.wantVolume(30, false)

}
