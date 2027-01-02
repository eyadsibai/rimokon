//go:build linux || darwin

package samsung

// rimokon tv <command> and related public commands.

import (
	"os"
	"strings"
	"testing"
)

func TestTVCommands_ATVThatWontListItsApps(t *testing.T) {
	h := newTV(t)
	h.sim.Set(listError)
	h.Rimokon("tv", "apps").Want(0, table(known), "")
	h.Rimokon("tv", "apps", "--json").Want(0, toolJSON(false, known), "")
	h.Rimokon("apps", "--all").Want(2, "", cant("list its apps"))
	h.Rimokon("apps", "--all", "--json").Want(2, "", cant("list its apps"))
}

func TestTVCommands_AppsWithNoAddress(t *testing.T) {
	// The IDs Rimokon knows are a guess about a TV that's there: with no address, an error
	h := newTV(t)
	h.ConfigTOML("default = 'living'\n[tv.living]\nkind = 'samsung'\n")
	for _, args := range [][]string{{"tv", "apps"}, {"tv", "apps", "--json"}, {"apps", "--all"}} {
		h.Rimokon(args...).Want(1, "", "rimokon: set the TV's host in "+h.Path(config)+" (or run: rimokon setup)\n")
	}
}

func TestTVCommands_AppsAsJSON(t *testing.T) {
	newTV(t).Rimokon("tv", "apps", "--json").Want(0, toolJSON(true, listed), "")
}

func TestTVCommands_WithASpeakerLinked(t *testing.T) {
	// The TV's own volume, not the speaker's
	h := newTV(t)
	h.speaker()
	louder := strings.Replace(on, "15", "31", 1)
	h.sim.Set(to{"volume": 15, "muted": false})
	h.Rimokon("tv", "vol").Want(0, "15\n", "")
	h.Rimokon("tv", "vol", "31").Want(0, "", "")
	h.Rimokon("tv", "mute").Want(0, "", "")
	if s := h.state(); s.Volume != 31 || !s.Muted {
		t.Errorf("the TV is at %d, muted: %v", s.Volume, s.Muted)
	}
	h.Rimokon("tv", "unmute").Want(0, "", "")
	if h.state().Muted {
		t.Error("the TV is still muted")
	}
	h.Rimokon("tv", "status").Want(0, louder, "")
	// The full status includes the linked speaker too.
	h.Rimokon("status").Want(0, louder+"heos:    volume ?\n", "")
}

func TestTVCommands_EveryNameOfTheKind(t *testing.T) {
	h := newTV(t)
	for _, kind := range []string{"samsung", "samsungtv", "tizen", "Samsung"} {
		h.ConfigTOML("default = 'living'\n[tv.living]\nkind = '" + (kind) + "'\nhost = '" + (h.host) + "'\n")
		h.Rimokon("tv", "host").Want(0, h.host+"\n", "")
	}
}

func TestTVCommands_StatusInStandbyExits1(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"power": "standby"})
	h.Rimokon("tv", "status").Want(1, standby, "")
}

func TestTVCommands_Help(t *testing.T) {
	h := newTV(t)
	help := h.Rimokon("tv", "--help").Out
	if !strings.Contains(help, "On a Samsung Tizen TV") || strings.Contains(help, "samsungtv") {
		t.Errorf("the help is %q", help)
	}
	h.Home.Rimokon("tv").Want(0, help, "")
	h.Rimokon("tv", "help").Want(0, help, "")
	h.Rimokon("tv", "frob").Want(2, "", "rimokon: unknown command 'frob'; see: rimokon tv --help\n")
}

func TestTVCommands_Host(t *testing.T) {
	h := newTV(t)
	h.Rimokon("tv", "host").Want(0, h.host+"\n", "")
	h.with("RIMOKON_SAMSUNG_HOST="+nowhere).Rimokon("tv", "host").Want(0, nowhere+"\n", "")
}

func TestTVCommands_Cast(t *testing.T) {
	newTV(t).Rimokon("tv", "cast").Want(2, "", "rimokon: usage: rimokon cast <file|dir|url>... | --library <id>...  or  rimokon cast pause|next|status|...  "+
		"(rimokon cast --help)\n")
}

func TestTVCommands_AScene(t *testing.T) {
	h := newTV(t)
	must(t, os.Mkdir(h.Path("config/rimokon/scenes"), 0o700))
	h.File("config/rimokon/scenes/movie", "tv vol 21\nkey up\napp netflix\n", 0o600)
	h.Home.Rimokon("movie").Want(0, "> rimokon tv vol 21\n> rimokon key up\n> rimokon app netflix\nlaunched Netflix\n", "")
	if v := h.state().Volume; v != 21 {
		t.Errorf("the volume is %d, want 21", v)
	}
	h.wantKeys("KEY_UP")
	h.wantLaunches(overREST("3201907018807"))
}

func TestTVCommands_WaitTV(t *testing.T) {
	h := newTV(t)
	h.Home.Rimokon("wait-tv", "5").Want(0, "waiting for the TV (up to 5s)...\n", "")
	h.sim.Set(to{"power": "standby"}) // answers, but isn't on
	h.Home.Rimokon("wait-tv", "1").Want(1, "waiting for the TV (up to 1s)...\n", "rimokon: TV didn't come up within 1s\n")
}

func TestTVCommands_TheFavouritesAskTheTV(t *testing.T) {
	// Refresh asks the TV for its current list.
	h := newTV(t)
	r := h.Home.Rimokon("apps", "--json", "--refresh")
	var said struct {
		Apps []struct {
			Label, ID string
			Available bool
		}
	}
	decode(t, r.Out, &said)
	found := false
	for _, a := range said.Apps {
		found = found || a.Label == "Netflix" && a.ID == "3201907018807" && a.Available
	}
	if r.Code != 0 || !found {
		t.Errorf("exit %d, %q, %q", r.Code, r.Out, r.Err)
	}
	h.wantListAsks(1)
}

func TestYouTubeSearchOnTVIsRefused(t *testing.T) {
	newTV(t).Rimokon("youtube", "search", "--on-tv", "cats").Want(2, "",
		cant("show a YouTube search on its screen; without --on-tv it's listed here"))
}

// Developer Mode is an LG TV's.
func TestTVCommands_Devmode(t *testing.T) {
	h := newTV(t)
	for _, args := range [][]string{{"devmode"}, {"devmode", "renew"}, {"devmode", "renew", "--quiet"}} {
		h.Home.Rimokon(args...).Want(2, "", cant("use LG's Developer Mode"))
	}
}
