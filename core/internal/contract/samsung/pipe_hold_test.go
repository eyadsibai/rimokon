//go:build linux || darwin

package samsung

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/samsung"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// A key held down in a remote (#270): the TV gets it pressed once and let go once, and repeats it by itself,
// quicker and quicker, as with its own remote.

func down(key string) samsung.KeyAction { return samsung.KeyAction{Command: "Press", Key: key} }
func up(key string) samsung.KeyAction   { return samsung.KeyAction{Command: "Release", Key: key} }

// isHeld is what the pipe has said that holding gives.
const isHeld = active + ready + `{"id": 9, "sent": true}` + "\n"

// holding is a TV that notes presses and releases, and a pipe to it that holds this key down.
func holding(t *testing.T, key, code string, env ...string) (*home, *contract.Process) {
	t.Helper()
	h := newTV(t)
	h.sim.Set(to{"record_key_actions": true})
	p := h.with(env...).piping(active + ready)
	p.Write("@9:0 hold " + key + "\n")
	h.says(p, isHeld)
	h.wantKeyActions(down(code))
	return h, p
}

func sent(id int) string { return `{"id": ` + strconv.Itoa(id) + `, "sent": true}` + "\n" }

func couldnt(id int, why string) string {
	return `{"id": ` + strconv.Itoa(id) + `, "sent": false, "why": "` + why + `"}` + "\n"
}

func TestPipeHold_PressedOnceAndLetGoOnce(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"record_key_actions": true})
	p := h.piping(active + ready)
	p.Write("@1:0 hold RIGHT\n")
	h.says(p, active+ready+sent(1))
	time.Sleep(900 * time.Millisecond) // the TV repeats it, not Rimokon
	h.wantKeyActions(down("KEY_RIGHT"))
	p.Write("@2:0 release RIGHT\n@3:0 key LEFT\n")
	h.says(p, active+ready+sent(1)+sent(2)+sent(3))
	edges := h.wantKeyActions(down("KEY_RIGHT"), up("KEY_RIGHT"))
	if held := edges[1].At - edges[0].At; held < 0.8 {
		t.Errorf("the TV saw the key held for %.3f s", held)
	}
	h.wantKeys("KEY_RIGHT", "KEY_LEFT")
	h.connections(1)
	p.CloseInput()
	p.Wait().Want(0, active+ready+sent(1)+sent(2)+sent(3), "")
	h.wantKeyActions(down("KEY_RIGHT"), up("KEY_RIGHT"))
}

func TestPipeHold_TheKeysItNames(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"record_key_actions": true})
	p := h.piping(active + ready)
	var want []samsung.KeyAction
	for _, k := range [][2]string{{"UP", "KEY_UP"}, {"DOWN", "KEY_DOWN"}, {"LEFT", "KEY_LEFT"}, {"RIGHT", "KEY_RIGHT"},
		{"ENTER", "KEY_ENTER"}, {"HOME", "KEY_HOME"}, {"BACK", "KEY_RETURN"}} {
		p.Write("hold " + k[0] + "\nrelease " + k[0] + "\n")
		want = append(want, down(k[1]), up(k[1]))
	}
	edges := h.wantKeyActions(want...)
	// The TV misses what comes quicker than 0.2 s. On a busy computer one is seen late here, and the next one sooner
	// after it: so each gap may be shorter, but not all of them together.
	for i := 1; i < len(edges); i++ {
		if gap := edges[i].At - edges[i-1].At; gap < 0.1 {
			t.Errorf("%v came %.3f s after %v", edges[i], gap, edges[i-1])
		}
	}
	if n := len(edges) - 1; edges[n].At-edges[0].At < simkit.Seconds(n)/5-0.1 {
		t.Errorf("%d presses and releases within %.3f s", n+1, edges[n].At-edges[0].At)
	}
	p.CloseInput()
	p.Wait().Want(0, active+ready, "")
}

// Volume keys go one step at a time, each within the volume limits, and a key like the power key does
// something else when it's held.
func TestPipeHold_NotTheVolume(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"record_key_actions": true})
	p := h.piping(active + ready)
	want := active + ready
	for i, key := range []string{"VOLUMEUP", "VOLUMEDOWN", "MUTE", "KEY_VOLUP", "POWER", "PLAY", "NO_SUCH"} {
		p.Write("@" + strconv.Itoa(i+1) + ":0 hold " + key + "\n")
		want += couldnt(i+1, "can't hold that remote key")
	}
	h.says(p, want)
	p.CloseInput()
	p.Wait().WantMatch(0, anything, "(rimokon: pipe: hold: can't hold that remote key\n){7}")
	h.wantKeys()
	h.wantKeyActions()
}

// Whatever comes next lets the key go first, and so does the pipe's end, whichever it is.
func TestPipeHold_WhatLetsGo(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(h *home, p *contract.Process)
		keys []string // after the held one
		more []samsung.KeyAction
	}{
		{"another key", func(h *home, p *contract.Process) { p.Write("key LEFT\n"); h.pressed("KEY_RIGHT", "KEY_LEFT") }, []string{"KEY_LEFT"}, nil},
		{"the same key", func(h *home, p *contract.Process) { p.Write("key RIGHT\n"); h.pressed("KEY_RIGHT", "KEY_RIGHT") }, []string{"KEY_RIGHT"}, nil},
		{"Enter", func(h *home, p *contract.Process) { p.Write("enter\n"); h.pressed("KEY_RIGHT", "KEY_ENTER") }, []string{"KEY_ENTER"}, nil},
		{"another that's held", func(h *home, p *contract.Process) { p.Write("hold UP\n"); h.pressed("KEY_RIGHT", "KEY_UP") }, []string{"KEY_UP"},
			[]samsung.KeyAction{down("KEY_UP"), up("KEY_UP")}},
		{"a word that the TV doesn't know", func(h *home, p *contract.Process) { p.Write("move 3 4\n") }, nil, nil},
		{"the end of its input", func(h *home, p *contract.Process) { p.CloseInput() }, nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, p := holding(t, "RIGHT", "KEY_RIGHT")
			c.do(h, p)
			h.wantKeyActions(append([]samsung.KeyAction{down("KEY_RIGHT"), up("KEY_RIGHT")}, c.more[:len(c.more)/2]...)...)
			p.CloseInput()
			p.Wait().Want(0, isHeld, "")
			edges := h.wantKeyActions(append([]samsung.KeyAction{down("KEY_RIGHT"), up("KEY_RIGHT")}, c.more...)...)
			h.wantKeys(append([]string{"KEY_RIGHT"}, c.keys...)...)
			if times := h.state().KeyTimes; len(times) > 1 && times[1] < edges[1].At {
				t.Errorf("%s came at %v, before the key was let go at %v", c.keys[0], times[1], edges[1].At)
			}
			h.connections(1)
		})
	}
}

// How the Linux window, the Mac app and the phone page's server end their pipe.
func TestPipeHold_ASignalLetsGo(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			h, p := holding(t, "DOWN", "KEY_DOWN")
			p.Signal(sig)
			p.Wait()
			h.wantKeyActions(down("KEY_DOWN"), up("KEY_DOWN"))
			h.connections(1)
		})
	}
}

// Letting go of another key, or of none, does nothing.
func TestPipeHold_AnotherKeysRelease(t *testing.T) {
	h, p := holding(t, "RIGHT", "KEY_RIGHT")
	p.Write("@1:0 release LEFT\n")
	h.says(p, isHeld+sent(1))
	h.wantKeyActions(down("KEY_RIGHT"))
	p.Write("release RIGHT\n@2:0 release RIGHT\n")
	h.says(p, isHeld+sent(1)+sent(2))
	h.wantKeyActions(down("KEY_RIGHT"), up("KEY_RIGHT"))
	p.CloseInput()
	p.Wait().Want(0, isHeld+sent(1)+sent(2), "")
	h.wantKeyActions(down("KEY_RIGHT"), up("KEY_RIGHT"))
}

// A hold that waited too long isn't begun, and then there's nothing to let go of.
func TestPipeHold_TooLate(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"record_key_actions": true})
	p := h.with("RIMOKON_TEST_KEY_WAIT=0").piping(active + ready)
	p.Write("hold RIGHT\nrelease RIGHT\n")
	p.CloseInput()
	p.Wait().Want(0, active+ready, "rimokon: pipe: hold: not sent, the TV is taking too long\n")
	h.wantKeys()
	h.wantKeyActions()
}

// Nobody knows whether a Samsung lets a key go by itself when the connection that holds it is gone, so it's let
// go on the next one, at once and without the TV asking anything. The hold is over then.
func TestPipeHold_TheConnectionGoes(t *testing.T) {
	for _, how := range []string{"hang_up", "cut"} {
		t.Run(how, func(t *testing.T) {
			h, p := holding(t, "RIGHT", "KEY_RIGHT")
			h.sim.Set(to{how: true})
			h.wantKeyActions(down("KEY_RIGHT"), up("KEY_RIGHT"))
			h.connections(2)
			p.Write("release RIGHT\n@1:0 key LEFT\n")
			h.says(p, isHeld+sent(1))
			p.CloseInput()
			p.Wait().Want(0, isHeld+sent(1), "")
			h.wantKeyActions(down("KEY_RIGHT"), up("KEY_RIGHT"))
			h.wantKeys("KEY_RIGHT", "KEY_LEFT")
			h.connections(2)
			h.wantPrompts(0)
		})
	}
}

// A TV whose device info hangs can't say whether it's on. The key is let go all the same.
func TestPipeHold_TheConnectionGoesAndTheTVIsHalfThere(t *testing.T) {
	h, p := holding(t, "RIGHT", "KEY_RIGHT")
	h.sim.Set(to{"hang_up": true, "silent": []string{"rest"}})
	h.wantKeyActions(down("KEY_RIGHT"), up("KEY_RIGHT"))
	p.Wait().WantMatch(1, anything, "rimokon: [^\n]+\n") // as without a hold: it's taken for a TV that's gone
	h.wantPrompts(0)
}

// A TV that's turned off meanwhile holds nothing: that's said, and no failure.
func TestPipeHold_TheTVIsTurnedOff(t *testing.T) {
	h, p := holding(t, "RIGHT", "KEY_RIGHT")
	h.sim.Set(to{"power": "standby"})
	h.says(p, isHeld+inStandby)
	p.Write("release RIGHT\n")
	h.sim.Set(to{"power": "on"})
	h.says(p, isHeld+inStandby+active)
	p.Write("@1:0 key LEFT\n")
	h.says(p, isHeld+inStandby+active+sent(1))
	p.CloseInput()
	p.Wait().Want(0, isHeld+inStandby+active+sent(1), "")
	h.wantKeys("KEY_RIGHT", "KEY_LEFT")
	h.wantKeyActions(down("KEY_RIGHT"))
}

// A TV that doesn't know this computer any more isn't asked to pair, only to let a key go.
func TestPipeHold_TheConnectionGoesWithThePairing(t *testing.T) {
	for what, ends := range map[string]func(h *home){
		"the TV has forgotten this computer": func(h *home) { h.sim.Set(to{"forget": true, "reject_unknown_token": true}) },
		"its token is gone":                  func(h *home) { must(h.t, os.Remove(h.Path(token("living")))) },
	} {
		t.Run(what, func(t *testing.T) {
			h, p := holding(t, "RIGHT", "KEY_RIGHT")
			ends(h)
			h.sim.Set(to{"hang_up": true})
			h.Until("the failure to be said", func() bool { return strings.Contains(p.Err(), "\n") })
			h.wantPrompts(0)
			p.CloseInput()
			p.Wait().WantMatch(0, anything, "rimokon: pipe: release: the connection to the TV closed before Rimokon let go of the key; "+
				"if the TV goes on with it, press the key on the TV's own remote\n")
			h.wantPrompts(0)
		})
	}
}

// A key that's held takes nothing from the keys that are tapped: a held key that a remote repeats itself is
// still thinned out (TestAHeldKeyDoesntGoOn), and quick taps all go.
func TestPipeHold_ThenTaps(t *testing.T) {
	h, p := holding(t, "RIGHT", "KEY_RIGHT", "RIMOKON_TEST_KEY_WAIT=60")
	p.Write("release RIGHT\n")
	want, keys := isHeld, []string{"KEY_RIGHT"}
	for i := range 4 {
		p.Write("@" + strconv.Itoa(i+1) + ":0 key RIGHT\n")
		want += sent(i + 1)
		keys = append(keys, "KEY_RIGHT")
	}
	h.says(p, want)
	p.CloseInput()
	p.Wait().Want(0, want, "")
	h.wantKeys(keys...)
}
