//go:build linux || darwin

package samsung

import (
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// Holding a key in the terminal remote (#270), in a terminal that says when a key is let go, as on Android TV:
// it goes as a tap when it's let go before the keyboard repeats it, and else the TV holds it.

const keyEvents = "\x1b[>27u" // what the remote asks the terminal for

// What such a terminal sends: a key goes down, repeats, and comes up. Arrows are \x1b[1;1:1A, and so on.
func presses(key string) string { return event(key, "1") }
func repeats(key string) string { return event(key, "2") }
func lets(key string) string    { return event(key, "3") }

func event(key, phase string) string {
	if key >= "A" && key <= "D" {
		return "\x1b[1;1:" + phase + key
	}
	return "\x1b[" + map[string]string{"enter": "13", "h": "104", "m": "109", "q": "113", "-": "45", "x": "120"}[key] + ";1:" + phase + "u"
}

func holdingTerminal(t *testing.T, env ...string) (*home, *contract.Terminal) {
	t.Helper()
	h := newTV(t)
	h.sim.Set(to{"record_key_actions": true})
	tm := h.with(append(env, "RIMOKON_REMOTE_KEY_EVENTS=1")...).Terminal("remote")
	tm.WaitRaw()
	tm.WaitFor(keyEvents)
	return h, tm
}

func TestRemoteHold_LetGo(t *testing.T) {
	h, tm := holdingTerminal(t)
	tm.Type(presses("C") + repeats("C") + repeats("C"))
	h.wantKeyActions(down("KEY_RIGHT"))
	tm.Type(repeats("C") + lets("C"))
	h.wantKeyActions(down("KEY_RIGHT"), up("KEY_RIGHT"))
	tm.Type(presses("C") + lets("C") + presses("h") + lets("h")) // and quick ones are taps
	h.pressed("KEY_RIGHT", "KEY_RIGHT", "KEY_HOME")
	tm.Type(presses("q"))
	tm.WantEnd(0)
	tm.WaitFor("\x1b[?1004l\x1b[<u") // the terminal is as it was
	h.wantKeyActions(down("KEY_RIGHT"), up("KEY_RIGHT"))
	h.connections(1)
}

// A hold never goes on by itself: the terminal's window loses the focus, another key is pressed, or the remote
// ends. The release that comes after that doesn't tap.
func TestRemoteHold_WhatElseLetsGo(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		do   func(tm *contract.Terminal)
		keys []string // after the held one
		ends int
	}{
		{"the focus goes", func(tm *contract.Terminal) { tm.Type("\x1b[O") }, nil, 0},
		{"another key", func(tm *contract.Terminal) { tm.Type(presses("h") + lets("h")) }, []string{"KEY_HOME"}, 0},
		{"a key that does nothing", func(tm *contract.Terminal) { tm.Type(presses("x")) }, nil, 0},
		{"half a minute", func(*contract.Terminal) { time.Sleep(25 * time.Second) }, nil, 0}, // (and a few seconds of waiting for it)
		{"q", func(tm *contract.Terminal) { tm.Type(presses("q")) }, nil, 0},
		{"Ctrl-C", func(tm *contract.Terminal) { tm.Type("\x03") }, nil, 0},
		{"a signal", func(tm *contract.Terminal) { tm.Signal(syscall.SIGTERM) }, nil, -int(syscall.SIGTERM)},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, tm := holdingTerminal(t)
			tm.Type(presses("enter") + repeats("enter"))
			h.wantKeyActions(down("KEY_ENTER"))
			c.do(tm)
			h.wantKeyActions(down("KEY_ENTER"), up("KEY_ENTER"))
			if c.ends == 0 {
				tm.Type(lets("enter") + "q")
			}
			tm.WantEnd(c.ends)
			h.wantKeyActions(down("KEY_ENTER"), up("KEY_ENTER"))
			h.wantKeys(append([]string{"KEY_ENTER"}, c.keys...)...)
			h.connections(1)
		})
	}
}

// Each step of the volume is a key of its own, within the limits, and mute goes once.
func TestRemoteHold_NotTheVolume(t *testing.T) {
	h, tm := holdingTerminal(t, "RIMOKON_TEST_KEY_WAIT=60")
	tm.Type(presses("-") + repeats("-") + repeats("-") + lets("-") + presses("m") + repeats("m") + lets("m"))
	h.pressed("KEY_VOLDOWN", "KEY_VOLDOWN", "KEY_VOLDOWN", "KEY_MUTE")
	tm.Type("q")
	tm.WantEnd(0)
	h.wantKeys("KEY_VOLDOWN", "KEY_VOLDOWN", "KEY_VOLDOWN", "KEY_MUTE")
	h.wantKeyActions()
}

// As in the pipe: the key is let go on the next connection, and the remote goes on.
func TestRemoteHold_TheConnectionGoes(t *testing.T) {
	h, tm := holdingTerminal(t)
	tm.Type(presses("h") + lets("h") + presses("A") + repeats("A"))
	h.wantKeyActions(down("KEY_UP"))
	time.Sleep(500 * time.Millisecond) // the remote knows by then that the TV has the press
	h.sim.Set(to{"count_open": true, "hang_up": true})
	h.wantKeyActions(down("KEY_UP"), up("KEY_UP"))
	tm.Type(repeats("A") + lets("A") + presses("B") + lets("B"))
	h.pressed("KEY_HOME", "KEY_UP", "KEY_DOWN")
	tm.Type("q")
	tm.WantEnd(0)
	h.wantKeyActions(down("KEY_UP"), up("KEY_UP"))
	h.connections(2)
	h.wantPrompts(0)
}

func TestRemoteHold_TooLate(t *testing.T) {
	h, tm := holdingTerminal(t, "RIMOKON_TEST_KEY_WAIT=0")
	tm.Type(presses("enter") + repeats("enter") + lets("enter") + presses("h") + lets("h") + "q")
	tm.WantEnd(0)
	tm.WaitFor("not sent, the TV is taking too long")
	h.wantKeys()
	h.wantKeyActions()
}

// Any other terminal is asked for nothing, and its keys stay taps.
func TestRemoteHold_OnlyWhenAsked(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"record_key_actions": true})
	tm := h.Terminal("remote")
	tm.WaitRaw()
	h.types(tm, "\x1b[C", 1)
	h.types(tm, "\x1b[C", 2)
	tm.Type("q")
	tm.WantEnd(0)
	if strings.Contains(tm.Screen(), keyEvents) {
		t.Errorf("the terminal shows %q", tm.Screen())
	}
	h.wantKeys("KEY_RIGHT", "KEY_RIGHT")
	h.wantKeyActions()
}

func TestRemoteHold_TheHelpSaysHow(t *testing.T) {
	h := newTV(t)
	for _, args := range [][]string{{"help", "remote"}, {"remote", "--help"}} {
		if r := h.Rimokon(args...); r.Code != 0 || !strings.Contains(r.Out, "Samsung") || !strings.Contains(r.Out, "RIMOKON_REMOTE_KEY_EVENTS=1") {
			t.Errorf("%q exit %d, said %q", args, r.Code, r.Out)
		}
	}
}
