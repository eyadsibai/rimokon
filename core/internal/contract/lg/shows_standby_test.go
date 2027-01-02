//go:build linux || darwin

package lg

import (
	"strings"
	"testing"
)

// An LG in Quick Start+ standby takes a title too, and opens its app with the screen off. So a saved show turns the TV
// on first and says so, as a YouTube video does, and so it does for an LG that answers nothing.
func TestShowTurnsTheTVOnFirst(t *testing.T) {
	for _, off := range []struct {
		name string
		how  to
	}{
		{"standby", to{"quick_start": true, "power": "Active Standby"}},
		{"standby without DIAL", to{"quick_start": true, "power": "Active Standby", "standby_dial": false}},
		{"off", to{"power": "off"}},
	} {
		for _, show := range []struct{ name, app, says string }{
			{"first", "netflix", "Asked Netflix to open it.\n"},
			{"news", "cdp-30", "Opening Plex. Choose the title there. Rimokon doesn't know a way yet to open it directly on this TV.\n"},
		} {
			t.Run(off.name+"/"+show.name, func(t *testing.T) {
				h := newTV(t)
				h.withMAC()
				h.appendConfig(twoFilms, "[show.news]\nservice='Plex'\nid='show/the-news'")
				h.sim.Set(off.how)
				p := h.with(noWOL).start("show", show.name)
				h.Until("word of the TV", func() bool { return p.Out() != "" || p.Ended() })
				if l := h.state().Launches; p.Out() != waking || len(l) != 0 {
					t.Fatalf("while the TV is off: %q %q, opened %+v; want %q", p.Out(), p.Err(), l, waking)
				}
				h.sim.Set(to{"power": "on"}) // the wake packet isn't sent (noWOL): the TV wakes here
				p.Wait().Want(0, waking+show.says, "")
				if l := h.state().Launches; len(l) != 1 || l[0].ID != show.app || l[0].Power != "" {
					t.Errorf("opened %+v, want just %s on the TV that's on", l, show.app)
				}
			})
		}
	}
}

// A TV that's on is asked on one connection, and nothing is said of turning it on.
func TestShowOnATVThatsOnAsksOnce(t *testing.T) {
	h := newTV(t)
	h.withMAC()
	h.appendConfig(twoFilms)
	before := h.state().Registrations
	h.with(noWOL).Rimokon("show", "first").Want(0, "Asked Netflix to open it.\n", "")
	if s := h.state(); s.Registrations != before+1 || len(s.Launches) != 1 {
		t.Errorf("registered %d times, opened %+v; want one of each", s.Registrations-before, s.Launches)
	}
}

// The app's startup volume waits for the TV too: one in standby may not take it.
func TestShowSetsTheStartupVolumeOnceTheTVIsOn(t *testing.T) {
	h := newTV(t)
	h.withMAC()
	h.appendConfig(twoFilms, tvCaps, "app_startup={netflix=20}")
	h.sim.Set(to{"quick_start": true, "power": "Active Standby", "volume": 10})
	p := h.with(noWOL).start("show", "first")
	h.Until("word of the TV", func() bool { return p.Out() != "" || p.Ended() })
	h.wantVolume(10, false)
	h.sim.Set(to{"power": "on"})
	p.Wait().Want(0, waking+"Asked Netflix to open it.\n", "")
	h.wantVolume(20, false)
}

// Nothing is opened unseen on a TV that Rimokon can't turn on. It says why, and one that answers nothing isn't
// reachable, as for every command.
func TestShowOnATVThatCantBeTurnedOn(t *testing.T) {
	for _, c := range []struct{ name, mac, standby, off string }{
		{"no MAC address", "", notOn, "Is it on? Try: rimokon on"},
		{"away from home", "remote = true\nmac = '" + mac + "'", "a remote route", "not reachable"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newTV(t)
			h.tvs("living", tvSettings("living", "lg", h.host, c.mac))
			h.appendConfig(twoFilms, "[show.news]\nservice='Plex'\nid='show/the-news'")
			for _, tv := range []struct {
				how  to
				says string
			}{{to{"quick_start": true, "power": "Active Standby"}, c.standby}, {to{"quick_start": false, "power": "off"}, c.off}} {
				h.sim.Set(tv.how)
				for _, name := range []string{"first", "news"} {
					r := h.with(noWOL).Rimokon("show", name)
					if l := h.state().Launches; r.Code != 1 || r.Out != "" || !strings.Contains(r.Err, tv.says) || len(l) != 0 {
						t.Errorf("%v, %s: exit %d, %q %q, opened %+v; want %q", tv.how, name, r.Code, r.Out, r.Err, l, tv.says)
					}
				}
			}
		})
	}
}

// A TV that was off can answer in standby before it's on. It's being turned on all the while, which is said once.
func TestTurningTheTVOnIsSaidOnce(t *testing.T) {
	for _, c := range []struct {
		args []string
		says string
	}{
		{[]string{"show", "first"}, "Asked Netflix to open it.\n"},
		{[]string{"youtube", "search", "--on-tv", "rain"}, "the results are on the TV: pick one with the arrows\n"},
	} {
		t.Run(c.args[0], func(t *testing.T) {
			h := newTV(t)
			h.withMAC()
			h.appendConfig(twoFilms)
			h.sim.Set(to{"power": "off"})
			p := h.with(noWOL).start(c.args...)
			h.Until("word of the TV", func() bool { return p.Out() != "" || p.Ended() })
			h.sim.Set(to{"quick_start": true, "power": "Active Standby", "wakes_after": 2})
			p.Wait().Want(0, waking+c.says, "")
		})
	}
}
