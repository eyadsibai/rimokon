//go:build linux || darwin

package androidtv

import "testing"

const clip = "[show.clip]\nservice='YouTube'\nid='dQw4w9WgXcQ'\n"

// A TV refuses a link that no app of its takes. Over network debugging it says so with the link in it. Where only
// the app opens, its package's name would say nothing to whoever pressed the button.
func TestShowNamesTheAppThatRefusedIt(t *testing.T) {
	h := newTV(t)
	shows := clip + "[show.family]\nservice='Netflix'\nid='814111000001'\n[show.news]\nservice='Plex'\nid='show/the-news'\n"
	check := func() {
		t.Helper()
		h.File("config/rimokon/config.toml", h.read("config/rimokon/config.toml")+shows, 0o600)
		for name, service := range map[string]string{"clip": "YouTube", "family": "Netflix"} {
			h.Rimokon("show", name).WantMatch(1, "", `\w+: the TV couldn't open `+service+`; check that the app is installed\n`)
		}
	}
	h.sim.Set(to{"refuse_link": true})
	check()
	h.Rimokon("show", "news").Want(1, "", errf("the TV couldn't open Plex"+playStoreHint))
	h.sim.Set(to{"refuse_link": false})
	h.withADB(map[string]string{"am_start_err": "Error: Activity not started, unable to resolve Intent { act=android.intent.action.VIEW dat=https://www.netflix.com/title/814111000001?source=30 flg=0x10000000 pkg=com.netflix.ninja }\n"})
	check()
}

// Network debugging is off after many a restart of the TV. The remote opens a title just as well.
func TestShowWithoutADBStillOpensByTheRemote(t *testing.T) {
	h := newTV(t)
	h.withADB(map[string]string{"devstate": "unauthorized", "serial": h.serial()})
	h.File("config/rimokon/config.toml", h.read("config/rimokon/config.toml")+clip, 0o600)
	h.Rimokon("app", "netflix").Want(0, "", "")
	h.sim.Set(to{"clear": true})
	r := h.Rimokon("show", "clip")
	if r.Code != 0 {
		t.Errorf("exit %d: %s", r.Code, r.Err)
	}
	h.wantLaunches("https://www.youtube.com/watch?v=dQw4w9WgXcQ")
}
