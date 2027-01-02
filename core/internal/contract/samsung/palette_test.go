//go:build linux || darwin

package samsung

import (
	"encoding/json"
	"syscall"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

// choose is the palette's ID of the row of this kind and name.
func (h *home) choose(kind, name string) string {
	h.t.Helper()
	r := h.Run("rimokon", "palette", "--json")
	var rows []struct{ ID, Kind, Name string }
	if r.Code != 0 || json.Unmarshal([]byte(r.Out), &rows) != nil {
		h.t.Fatalf("the palette: exit %d, %q %q", r.Code, r.Out, r.Err)
	}
	for _, row := range rows {
		if row.Kind == kind && row.Name == name {
			return row.ID
		}
	}
	h.t.Fatalf("no %s %s in %s", kind, name, r.Out)
	return ""
}

// A Samsung that's asleep is turned on first, for an app and for a saved show, as by their buttons.
func TestPaletteTurnsTheTVOnForAShow(t *testing.T) {
	h := newTV(t)
	h.ConfigTOML("apps=['Netflix']\n[tv.living]\nkind='samsung'\nhost='" + h.host + "'\nmac='" + mac + "'\n[show.news]\nservice='Plex'\nid='show/the-news'\n")
	for _, row := range [][2]string{{"app", "Netflix"}, {"show", "news"}} {
		h.sim.Set(to{"power": "standby", "clear": true})
		id, reads := h.choose(row[0], row[1]), h.sim.Simulator.(*samsung.Sim).InfoAsks
		before := reads()
		p := h.with(noWOL).Start("palette", "--run", id)
		p.CloseInput()
		h.Until("it to wait for the TV", func() bool { return reads() > before+2 || p.Ended() })
		h.sim.Set(to{"power": "on"})
		p.Wait().Want(0, "", "")
		if sent := h.state().Launches; len(sent) != 1 || sent[0].ActionType != "" {
			t.Errorf("%s: opened %+v", row, sent)
		}
	}
}

// Ctrl-C while it waits for the TV ends it, as it ends the app's own command. Nothing is wrong with the TV then.
func TestPaletteEndsByCtrlCWhileTheTVTurnsOn(t *testing.T) {
	h := newTV(t)
	h.ConfigTOML("apps=['Netflix']\n[tv.living]\nkind='samsung'\nhost='" + h.host + "'\nmac='" + mac + "'\n[show.news]\nservice='Plex'\nid='show/the-news'\n")
	h.sim.Set(to{"power": "standby"})
	for _, row := range [][2]string{{"app", "Netflix"}, {"show", "news"}} {
		id, reads := h.choose(row[0], row[1]), h.sim.Simulator.(*samsung.Sim).InfoAsks
		before := reads()
		p := h.with(noWOL).Start("palette", "--run", id)
		p.CloseInput()
		h.Until("it to wait for the TV", func() bool { return reads() > before+2 || p.Ended() })
		p.CtrlC()
		p.Wait().Want(-int(syscall.SIGINT), "", "")
	}
	h.wantLaunches()
}
