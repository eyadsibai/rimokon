//go:build linux || darwin

package androidtv

import "testing"

const clip = "[show.clip]\nservice='YouTube'\nid='dQw4w9WgXcQ'\n"

// A TV refuses a link that no app of its takes. Over network debugging it says so with the link in it.
func TestShowNamesTheAppThatRefusedIt(t *testing.T) {
	h := newTV(t)
	shows := clip + "[show.family]\nservice='Netflix'\nid='814111000001'\n"
	check := func() {
		t.Helper()
		h.File("config/beam/config.toml", h.read("config/beam/config.toml")+shows, 0o600)
		for name, service := range map[string]string{"clip": "YouTube", "family": "Netflix"} {
			h.Beam("show", name).Want(1, "", "androidtv: the TV couldn't open "+service+"; check that the app is installed\n")
		}
	}
	h.sim.Set(to{"refuse_link": true})
	check()
	h.sim.Set(to{"refuse_link": false})
	h.withADB(map[string]string{"am_start_err": "Error: Activity not started, unable to resolve Intent { act=android.intent.action.VIEW dat=https://www.netflix.com/title/814111000001?source=30 flg=0x10000000 pkg=com.netflix.ninja }\n"})
	check()
}

// Network debugging is off after many a restart of the TV. The remote opens a title just as well.
func TestShowWithoutADBStillOpensByTheRemote(t *testing.T) {
	h := newTV(t)
	h.withADB(map[string]string{"devstate": "unauthorized", "serial": h.serial()})
	h.File("config/beam/config.toml", h.read("config/beam/config.toml")+clip, 0o600)
	h.Beam("app", "netflix").Want(0, "", "")
	h.sim.Set(to{"clear": true})
	r := h.Beam("show", "clip")
	if r.Code != 0 {
		t.Errorf("exit %d: %s", r.Code, r.Err)
	}
	h.wantLaunches("https://www.youtube.com/watch?v=dQw4w9WgXcQ")
}
