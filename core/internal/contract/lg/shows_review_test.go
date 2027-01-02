//go:build linux || darwin

package lg

import (
	"strings"
	"testing"
)

const twoFilms = "[show.first]\nservice='Netflix'\nid='movie:111'\n[show.second]\nservice='Netflix'\nid='movie:222'"

func TestShowTwoOfOneService(t *testing.T) {
	h := newTV(t)
	h.appendConfig(twoFilms)
	if out := h.Beam("status", "--json").Out; !strings.Contains(out, `"first"`) || !strings.Contains(out, `"second"`) {
		t.Error("a button is missing")
	}
	h.Beam("show", "second").Want(0, "Asked Netflix to open it.\n", "")
	h.Beam("show", "first").Want(0, "Asked Netflix to open it.\n", "")
	l := h.state().Launches
	if len(l) != 2 || !strings.Contains(l[0].ContentID, "%2F222&") || !strings.Contains(l[1].ContentID, "%2F111&") {
		t.Errorf("opened %+v", l)
	}
	h.sim.Set(to{"power": "off"})
	if out := h.Beam("status", "--json").Out; !strings.Contains(out, `"first"`) {
		t.Errorf("no button while the TV is off: %s", out)
	}
	if r := h.Beam("show", "first"); r.Code == 0 || r.Err == "" {
		t.Errorf("the TV is off: exit %d, %q %q", r.Code, r.Out, r.Err)
	}
}

func TestShowIsNotInTheLog(t *testing.T) {
	h := newTV(t)
	film := "98765432109" // longer than a process's number, which each line of the log has
	h.appendConfig(strings.Replace(twoFilms, "222", film, 1))
	h.with("BEAM_LOG_DEBUG=1", "LGTV_DEBUG=1").Beam("show", "second")
	h.Beam("show", "secret_name")
	log := h.Beam("logs", "-n", "100").Out
	if !strings.Contains(log, "show: exit") {
		t.Fatal("no log to look at:", log)
	}
	for _, private := range []string{film, "second", "secret_name"} {
		if strings.Contains(log, private) {
			t.Errorf("%q is in the log:\n%s", private, log)
		}
	}
}

func TestShowInEverySceneFormIsCheckedFirst(t *testing.T) {
	h := newTV(t)
	h.appendConfig(twoFilms)
	h.scene("inner", "show gone\n")
	for _, line := range []string{"show gone", "-t living show gone", "--tv=living show gone", "inner", "show", "show first second"} {
		h.scene("evening", "app Netflix\n"+line+"\n")
		if r := h.Home.Beam("evening"); r.Code == 0 || len(h.state().Launches) != 0 {
			t.Errorf("%q: exit %d, opened %+v", line, r.Code, h.state().Launches)
			h.sim.Set(to{"clear": true})
		}
	}
	h.scene("both", "show first\nshow second\n")
	if r := h.Home.Beam("both"); r.Code != 0 || len(h.state().Launches) != 2 {
		t.Errorf("both: exit %d, %s", r.Code, r.Err)
	}
	h.scene("evening", "show first\n")
	if r := h.Home.Beam("activity", "evening", "--plan"); r.Code == 0 || r.Err == "" {
		t.Errorf("an activity can't check a show: exit %d, %q %q", r.Code, r.Out, r.Err)
	}
}

// A scene called show, from before that was a command, is one that rimokon scenes says to rename.
func TestShowTakesTheNameOfAScene(t *testing.T) {
	h := newTV(t)
	h.appendConfig(twoFilms)
	h.scene("show", "app Netflix\n")
	if r := h.Beam("scenes"); !strings.Contains(r.Out+r.Err, "command") {
		t.Errorf("rimokon scenes: %q %q", r.Out, r.Err)
	}
	h.scene("evening", "-t =living show first\n")
	if r := h.Home.Beam("schedule", "add", "daily", "20:00", "evening"); r.Code == 0 || r.Err == "" {
		t.Errorf("a schedule took a show: exit %d, %q %q", r.Code, r.Out, r.Err)
	}
}

// A YouTube show's startup volume is confirmed before it opens, so an LG that answers nothing isn't woken
// for one. The answer says why, and what to do. One in Quick Start+ standby is woken, and that's said.
func TestShowSaysThatTheTVIsOff(t *testing.T) {
	h := newTV(t)
	h.withMAC()
	h.appendConfig(twoFilms, "[show.clip]\nservice='YouTube'\nid='dQw4w9WgXcQ'", tvCaps, `app_startup={"youtube.leanback.v4"=20}`)
	h.sim.Set(to{"quick_start": true, "power": "Active Standby", "standby_dial": false, "volume": 10})
	p := h.with(noWOL).start("show", "clip")
	h.Until("word of the TV", func() bool { return p.Out() != "" || p.Ended() })
	if p.Out() != waking {
		t.Errorf("in standby: %q %q", p.Out(), p.Err())
	}
	p.CtrlC()
	p.Wait()
	h.sim.Set(to{"quick_start": false, "power": "off"})
	for _, name := range []string{"clip", "first"} {
		if r := h.with(noWOL).Beam("show", name); r.Code != 1 || !strings.Contains(r.Err, "not reachable") || !strings.Contains(r.Err, "Is it on? Try: rimokon on") {
			t.Errorf("%s: exit %d, %q %q", name, r.Code, r.Out, r.Err)
		}
	}
}
