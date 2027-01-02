//go:build linux || darwin

package firetv

import (
	"fmt"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// What keeps going: rimokon pipe, which the remotes keep open (commands in, a line of JSON out for what changes), and
// rimokon remote, in a terminal.

// What the pipe says first of a TV that shows its Home screen and plays nothing.
const (
	ready  = `{"ready": true, "keyboard": true, "pad": "dpad"}` + "\n"
	active = `{"power": "Active"}` + "\n"
	atHome = `{"app": "com.amazon.tv.launcher", "grid": ""}` + "\n"
	silent = `{"playing": null}` + "\n"
)

// pipe is rimokon pipe, which reads what it's to do until its input ends.
type pipe struct {
	*contract.Process
	h *home
}

// pipe starts one and waits until it has said how the TV is.
func (h *home) pipe() *pipe {
	h.t.Helper()
	p := &pipe{h.Script("exec rimokon pipe"), h}
	p.says(ready + active + atHome + silent)
	return p
}

// says waits for all that it has said so far to end like this.
func (p *pipe) says(text string) {
	p.h.t.Helper()
	for end := time.Now().Add(20 * time.Second); !strings.HasSuffix(p.Out(), text); time.Sleep(10 * time.Millisecond) {
		if p.Ended() || time.Now().After(end) {
			p.h.t.Fatalf("the pipe said %q and %q, want %q last", p.Out(), p.Err(), text)
		}
	}
}

// ends ends its input, and checks that it ended well, having said this on stderr.
func (p *pipe) ends(said string) {
	p.h.t.Helper()
	p.CloseInput()
	if r := p.Wait(); r.Code != 0 || r.Err != said {
		p.h.t.Errorf("exit %d, it said %q, want %q", r.Code, r.Err, said)
	}
}

// pressed waits for this many keys.
func (h *home) pressed(n int) {
	h.t.Helper()
	h.Until(fmt.Sprintf("%d keys", n), func() bool { return len(h.tv.State().Keys) >= n })
}

func TestPipe(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newTV(t, map[string]any{"fire_os": version})
		p := h.pipe()
		p.Write("key UP\ntext hi there\nenter\ndel 2\nmove 200 0\nmove 0 -100\nclick\nscroll 3\nkey INFO\n")
		h.pressed(12)
		p.ends("")
		if s := h.tv.State(); s.Text != "hi the" {
			t.Errorf("typed %q", s.Text)
		}
		h.Until("the connection to end", func() bool { return h.tv.State().Open == 0 })
		h.keys(19, 66, 67, 67, 22, 22, 19, 23, 20, 20, 20, 82)
	})
}

// Keys that were pressed while the TV was busy with one go to it together, in their order, and not too many at once.
func TestPipeKeysThatWaited(t *testing.T) {
	h := newTV(t, nil)
	p := h.pipe()
	h.set(map[string]any{"clear": true, "hold": "answers"})
	p.Write("key LEFT\n")
	h.pressed(1)
	p.Write(strings.Repeat("key UP\n", 25) + "text ab\ntext cd\ndel\nenter\nkey DOWN\n")
	h.set(map[string]any{"hold": ""})
	h.pressed(1 + 25 + 2 + 1)
	p.ends("")
	s := h.tv.State()
	presses := 0
	for _, line := range s.Lines {
		if keys, ok := strings.CutPrefix(line, "input keyevent "); ok {
			presses++
			if strings.Count(keys, "19") > 10 {
				t.Errorf("all at once: %q", line)
			}
		}
	}
	if presses > 12 || s.Text != "abc" {
		t.Errorf("%d programs pressed the keys, and %q was typed: %q", presses, s.Text, s.Lines)
	}
	h.keys(slices.Concat([]int{21}, slices.Repeat([]int{19}, 25), []int{67, 66, 20})...)
}

func TestPipeSaysWhatChanges(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newTV(t, map[string]any{"fire_os": version})
		p := h.pipe()
		h.set(map[string]any{"app": "com.netflix.ninja", "playing": map[string]any{"package": "com.netflix.ninja", "title": "A Film", "state": 2, "position": 100, "jump": 10}})
		film := func(at int) string {
			return fmt.Sprintf(`{"playing": {"app": "Netflix", "package": "com.netflix.ninja", "id": "", "title": "A Film", "channel": "", "state": "paused", "position": %d, "duration": 0, `+
				`"actions": ["play", "pause", "stop", "prev", "next"]}}`+"\n", at)
		}
		p.says(`{"app": "com.netflix.ninja", "grid": ""}` + "\n" + film(100))
		p.Write("seek 130\n")
		p.says(film(130))
		h.set(map[string]any{"power": "Asleep", "playing": nil})
		p.says(`{"power": "Standby"}` + "\n" + silent)
		h.set(map[string]any{"clear": true})
		p.Write("wake\nwake\n")
		p.says(active + atHome)
		p.Write("key SLEEP\n")
		p.says(`{"power": "Standby"}` + "\n")
		p.ends("")
		h.keys(224, 3, 223)
	})
}

// A line that isn't right doesn't end the pipe.
func TestPipeBadLines(t *testing.T) {
	h := newTV(t, nil)
	p := h.pipe()
	h.set(map[string]any{"clear": true})
	p.Write("key nonsense\nmove nan 1\nscroll x\nnothing\n\ntext é\ndel x\ndel 99999\nseek x\nhold UP\ntext\nkey\nkey DOWN\n")
	h.pressed(1)
	p.ends("rimokon: pipe: key: unknown key 'nonsense'\n" +
		"rimokon: pipe: scroll: could not convert string to float: 'x'\n" +
		"rimokon: pipe: text: typing over adb takes plain ASCII letters, digits and punctuation only\n" +
		"rimokon: pipe: del: invalid literal for int() with base 10: 'x'\n" +
		"rimokon: pipe: del: that's too many\n" +
		"rimokon: pipe: seek: could not convert string to float: 'x'\n")
	h.keys(20)
}

// A key that a limit refuses says so, and the one after it is pressed.
func TestPipeWithAVolumeLimit(t *testing.T) {
	h := newTV(t, map[string]any{"kind": "set", "volume": 5, "max_volume": 100})
	h.limit(5)
	p := h.pipe()
	h.set(map[string]any{"clear": true})
	p.Write("key VOLUMEUP\nkey UP\nkey VOLUMEDOWN\n")
	h.pressed(2)
	p.CloseInput()
	if r := p.Wait(); r.Code != 0 || !strings.HasPrefix(r.Err, "rimokon: pipe: key: ") || !strings.Contains(r.Err, "volume limit is 5") || strings.Count(r.Err, "\n") != 1 {
		t.Errorf("exit %d, it said %q", r.Code, r.Err)
	}
	if s := h.tv.State(); s.Volume != 4 {
		t.Errorf("the volume is %d", s.Volume)
	}
	h.keys(19, 25)
}

// The TV goes away: the pipe ends, and says if what was typed can't have arrived.
func TestPipeWithoutTheTV(t *testing.T) {
	const closed = "rimokon: the connection to the Fire TV closed"
	h := newTV(t, nil)
	p := h.pipe()
	h.set(map[string]any{"drop": true})
	p.Wait().Want(1, ready+active+atHome+silent, closed+"\n")
	p = h.pipe()
	h.set(map[string]any{"debugging": false}) // somebody turns it off
	p.Wait().Want(1, ready+active+atHome+silent, closed+"\n")
	h.Run("rimokon", "pipe").WantMatch(1, "", `rimokon: ADB debugging is off on the Fire TV \(or that isn't the Fire TV any more\)\. .*\n`)
	h.set(map[string]any{"debugging": true})
	p = h.pipe()
	h.set(map[string]any{"hold": "answers"})
	p.Write("text ab\n")
	h.Until("the text to be on its way", func() bool { return h.tv.State().Text != "" }) // and the TV never says that it has it
	h.set(map[string]any{"drop": true})
	p.Wait().Want(1, ready+active+atHome+silent, closed+"; what you typed last wasn't sent\n")
}

func TestPipeIsStopped(t *testing.T) {
	h := newTV(t, nil)
	p := h.pipe()
	p.CtrlC()
	p.Wait().Want(-int(syscall.SIGINT), ready+active+atHome+silent, "")
	h.Until("the connection to end", func() bool { return h.tv.State().Open == 0 })
}

// ---------- the remote in a terminal ----------

func (h *home) remote() *contract.Terminal {
	h.t.Helper()
	tm := h.Terminal("remote")
	tm.WaitFor("q quit\r\n")
	tm.WaitRaw()
	h.t.Cleanup(func() {
		if h.t.Failed() {
			h.t.Logf("the terminal shows %q", tm.Screen())
		}
	})
	return tm
}

func TestTerminalRemote(t *testing.T) {
	h := newTV(t, nil)
	h.Run("rimokon", "remote").Want(1, "", "rimokon: remote needs a terminal\n")
	tm := h.remote()
	tm.Type("\x1b[A\x1b[B\x1b[C\x1b[D\r\x7fu+-m ?")
	h.pressed(11)
	h.keys(19, 20, 22, 21, 23, 4, 82, 24, 25, 164, 85)
	tm.Type("t")
	tm.Type("hi é\x7f\x7fx\r")
	h.Until("the text", func() bool { return h.tv.State().Text == "hix" })
	tm.Type("té\r")
	tm.WaitFor("plain ASCII letters")
	tm.Type("h")
	h.pressed(1)
	tm.Type("q")
	tm.WantEnd(0)
	h.keys(3)
}

// A key that's held down in the terminal comes faster than a slow TV takes it. It mustn't go on for seconds once it's let
// go: what comes of it then is what one line to the TV presses, and the next key still comes.
func TestTerminalRemoteKeyHeldDown(t *testing.T) {
	h := newTV(t, nil)
	tm := h.remote()
	h.set(map[string]any{"hold": "answers"})
	tm.Type("\x1b[C")
	h.pressed(1)
	tm.Type(strings.Repeat("+", 200) + "h")
	h.set(map[string]any{"hold": ""})
	h.Until("the key after it", func() bool { return slices.Contains(h.tv.State().Keys, 3) })
	tm.Type("q")
	tm.WantEnd(0)
	up := 0
	for _, key := range h.tv.State().Keys {
		if key == 24 {
			up++
		}
	}
	if up < 1 || up > 50 { // (the terminal may be read in a few parts)
		t.Errorf("the volume went up by %d steps after the key was let go", up)
	}
}

// What was typed while the remote connected isn't such a key: all of it comes.
func TestTerminalRemoteKeysTypedAhead(t *testing.T) {
	h := newTV(t, nil)
	h.set(map[string]any{"hold": "answers"})
	tm := h.Terminal("remote")
	tm.Type(strings.Repeat("\x1b[B", 25) + "h")
	h.set(map[string]any{"hold": ""})
	h.Until("the last key", func() bool { return slices.Contains(h.tv.State().Keys, 3) })
	tm.Type("q")
	tm.WantEnd(0)
	h.keys(append(slices.Repeat([]int{20}, 25), 3)...)
}

func TestTerminalRemoteWithoutTheTV(t *testing.T) {
	h := newTV(t, nil)
	tm := h.remote()
	h.set(map[string]any{"drop": true})
	tm.WaitFor("the connection to the Fire TV closed")
	tm.WantEnd(1)
}

// ---------- a TV that's slow, or two commands at once ----------

func TestCommandsAtOnce(t *testing.T) {
	h := newTV(t, map[string]any{"slow_ms": 200})
	var all []*contract.Process
	for range 4 {
		all = append(all, h.Program("rimokon", "key", "right"))
	}
	for _, p := range all {
		p.CloseInput()
		p.Wait().Want(0, "", "")
	}
	h.keys(22, 22, 22, 22)
}

// One that takes seconds over each command still does as it's told.
func TestASlowTV(t *testing.T) {
	h := newTV(t, map[string]any{"slow_ms": 3000})
	h.did("key", "up")
	h.keys(19)
	h.Run("rimokon", "tv", "status").WantMatch(0, `(?s).*power:   Active\n.*`, "")
}

// The connection ends in the middle of an answer.
func TestACutAnswer(t *testing.T) {
	h := newTV(t, nil)
	for _, args := range [][]string{{"apps", "--all"}, {"shot", "-"}, {"vol"}, {"tv", "playing"}} {
		h.set(map[string]any{"breaks": "gone"})
		h.Run("rimokon", args...).Want(1, "", "rimokon: the connection to the Fire TV closed\n")
	}
	h.set(map[string]any{"breaks": "gone"}) // all it has said is its model, as it let us in
	h.Run("rimokon", "tv", "status").Want(1, "tv:      Fire TV (AFTSSS)\n", "rimokon: the connection to the Fire TV closed\n")
}
