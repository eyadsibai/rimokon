//go:build linux

package cec

import (
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
)

var notSent = keypress.ErrLate.Error()

const (
	hangsAWhile = "CEC_STUB_HANG_FOR=3" // and then does what it hung at, if it's still there
	limited     = `
[volume_limits]
timezone="UTC"
[volume_limits.tv.desk]
quiet_hours=[{from="00:00",to="12:00",max=60},{from="12:00",to="00:00",max=60}]
`
)

// hanging is a TV with an audio system, whose cec-client hangs at this command. Its keys can be late.
func hanging(t *testing.T, command string) *home {
	h := newTV(t, "auto")
	h.Home = h.With(audio20, "CEC_STUB_HANG="+command, hangsAWhile).Without("RIMOKON_TEST_KEY_WAIT")
	return h
}

// late is what a cec-client did after it had hung there.
func (h *home) late() (lines []string) {
	h.t.Helper()
	for _, e := range h.log() {
		if e.Late != nil {
			lines = append(lines, *e.Late)
		}
	}
	return lines
}

// neverLate waits until the cec-client that hangs has ended: that's how the key can't come any more.
func (h *home) neverLate() {
	h.t.Helper()
	h.Until("the cec-client that hangs to end", func() bool { return len(h.late()) > 0 || !isStandIn(h.log()[0].PID) })
	if late := h.late(); len(late) > 0 {
		h.t.Errorf("cec-client did %q late", late)
	}
}

// A key that cec-client has, and hangs on, is dropped once its second is over, and said, as any other. Rimokon ends that
// cec-client, which would do it whenever it goes on. The next key goes to another (#760).
func TestAKeyThatCecClientHangsOnNeverComes(t *testing.T) {
	for _, c := range []struct {
		name, hangs, key, next string
		limits, alone          bool // alone: no other key follows, which would have to end that cec-client too
	}{
		{name: "a key", hangs: "tx", key: "UP", next: "VOLUMEUP"},
		{name: "a key alone", hangs: "tx", key: "UP", next: "VOLUMEUP", alone: true},
		{name: "volume", hangs: "volup", key: "VOLUMEUP", next: "UP"},
		{name: "volume within a limit", hangs: "voldown", key: "VOLUMEUP", next: "UP", limits: true}, // measured first
		{name: "volume within a limit, on the way back", hangs: "volup", key: "VOLUMEUP", next: "UP", limits: true},
		{name: "mute", hangs: "mute", key: "MUTE", next: "UP"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := hanging(t, c.hangs)
			if c.limits {
				h.ConfigTOML("default = 'desk'\n[tv.desk]\nkind = 'cec'\nhost = 'auto'\n" + limited)
			}
			p := h.Start("tv", "pipe")
			h.Until("the pipe to be ready", func() bool { return strings.Contains(p.Out(), ready) })
			ids := []string{"1", "2"}
			if c.alone {
				ids = ids[:1]
			}
			for _, id := range ids {
				p.Write("@" + id + ":0 key " + c.key + "\n")
			}
			h.neverLate()
			h.Until("what became of them", func() bool { return strings.Count(p.Out(), `"id"`) == len(ids) })
			for _, id := range ids {
				if !strings.Contains(p.Out(), `{"id": `+id+`, "sent": false}`) {
					t.Errorf("the pipe said %q", p.Out())
				}
			}
			h.Until("why", func() bool { return strings.HasSuffix(p.Err(), "\n") }) // it comes by another way than the answer
			h.goes(p, c.next)
			p.CloseInput()
			if r := p.Wait(); r.Code != 0 || strings.Count(r.Err, "\n") != 1 || !strings.HasSuffix(r.Err, notSent+"\n") {
				t.Errorf("exit %d, and it isn't said once, and alone: %q", r.Code, r.Err)
			}
		})
	}
}

// goes presses a key that the TV gets, at once or nearly (a slow computer may take its time over one).
func (h *home) goes(p *contract.Process, key string) {
	h.t.Helper()
	for id := "3"; len(id) < 5; id += "3" {
		p.Write("@" + id + ":0 key " + key + "\n")
		h.Until("an answer", func() bool { return strings.Contains(p.Out(), `{"id": `+id+`,`) })
		if strings.Contains(p.Out(), `{"id": `+id+`, "sent": true}`) {
			return
		}
	}
	h.t.Fatalf("the key after it didn't go: %q, %q", p.Out(), p.Err())
}

// A cec-client that hangs at a question before a key, the level within a limit, holds up no other key.
func TestAQuestionThatHangsHoldsUpOneKey(t *testing.T) {
	h := hanging(t, "gas")
	h.ConfigTOML("default = 'desk'\n[tv.desk]\nkind = 'cec'\nhost = 'auto'\n" + limited)
	p := h.With("CEC_STUB_HANG_FOR=30").Start("tv", "pipe")
	h.Until("the pipe to be ready", func() bool { return strings.Contains(p.Out(), ready) })
	p.Write("@1:0 key VOLUMEUP\n")
	h.Until("what became of it", func() bool { return strings.Contains(p.Out(), `{"id": 1, "sent": false}`) })
	h.goes(p, "UP")
	p.CloseInput()
	if r := p.Wait(); r.Code != 0 || strings.Count(r.Err, "\n") != 1 || slices.Contains(h.sent(), "volup") {
		t.Errorf("exit %d: %q; cec-client was sent %q", r.Code, r.Err, h.sent())
	}
}

// Within a limit one press is three keys: one down and one back up, to see how far they go, and then the one that was
// pressed. A bus that takes its time over them isn't a TV that doesn't answer: the TV gets them all.
func TestAVolumeKeyWithinALimitOnASlowBus(t *testing.T) {
	h := newTV(t, "auto")
	h.Home = h.With(audio20, "CEC_STUB_TAKES=200").Without("RIMOKON_TEST_KEY_WAIT")
	h.ConfigTOML("default = 'desk'\n[tv.desk]\nkind = 'cec'\nhost = 'auto'\n" + limited)
	p := h.Start("tv", "pipe")
	h.Until("the pipe to be ready", func() bool { return strings.Contains(p.Out(), ready) })
	p.Write("@1:0 key VOLUMEUP\n")
	h.Until("what became of it", func() bool { return strings.Contains(p.Out(), `{"id": 1,`) })
	volume := slices.DeleteFunc(h.sent(), func(l string) bool { return !strings.HasPrefix(l, "vol") })
	if !strings.Contains(p.Out(), `{"id": 1, "sent": true}`) || !slices.Equal(volume, []string{"voldown", "volup", "volup"}) {
		t.Errorf("the pipe said %q, %q, and cec-client was sent %q", p.Out(), p.Err(), volume)
	}
	p.CloseInput()
	p.Wait()
}

// A remote keeps the adapter for its next key. It lets it go for a press that a command is run for, as a volume button's
// on the phone, however often its own keys come. Waiting until they rest, that press would be too late (#760).
func TestAPressGetsTheAdapterThatARemoteKeeps(t *testing.T) {
	for _, c := range []struct {
		name string
		open func(h *home) (press, end func())
	}{
		{"pipe", func(h *home) (press, end func()) {
			p := h.Start("tv", "pipe")
			return func() { p.Write("key UP\n") }, func() {
				p.CloseInput()
				p.Wait().Want(0, active+ready, "")
			}
		}},
		{"terminal", func(h *home) (press, end func()) {
			tm := h.remote()
			return func() { tm.Type(up) }, func() {
				tm.Type("q")
				tm.WantEnd(0)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newTV(t, "auto")
			h.Home = h.With("RIMOKON_TEST_CEC_WAIT=10") // for the adapter too
			press, end := c.open(h)
			ups := func() (n int) {
				for _, l := range h.sent() {
					if l == "tx 40:44:01" {
						n++
					}
				}
				return n
			}
			press()
			pressed := 1
			h.Until("the remote to have the adapter", func() bool { return ups() == 1 })
			volume := h.With("RIMOKON_PRESS=0").Start("vol", "up")
			for ; !volume.Ended(); pressed++ {
				press()
				time.Sleep(300 * time.Millisecond)
			}
			volume.Wait().Want(0, "", "")
			if !slices.Contains(h.sent(), "tx 40:44:41") {
				t.Errorf("cec-client was sent %q", h.sent())
			}
			h.Until("all of the remote's own keys", func() bool { return ups() == pressed })
			end()
		})
	}
}

func TestAKeyOfTheTerminalThatHangsNeverComes(t *testing.T) {
	h := hanging(t, "tx")
	tm := h.remote()
	tm.Type(up + up + up) // at once: one pressed later could still be in time for the next cec-client, and hang that
	h.stuck()
	h.neverLate()
	tm.WaitFor(notSent)
	h.types(tm, "+", len(h.sent())+1)
	tm.Type("q")
	tm.WantEnd(0)
	if n := strings.Count(tm.Screen(), notSent); n != 1 {
		t.Errorf("said %d times: %q", n, tm.Screen())
	}
}

// Nor does it come once the remote it was pressed in has been closed.
func TestAKeyThatHangsAsTheRemoteIsClosedNeverComes(t *testing.T) {
	for _, c := range []struct {
		name  string
		close func(p *contract.Process)
	}{
		{"its input ends", (*contract.Process).CloseInput},
		{"stopped", func(p *contract.Process) { p.Signal(syscall.SIGTERM) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := hanging(t, "tx")
			p := h.Start("tv", "pipe")
			p.Write("key UP\n")
			h.stuck()
			c.close(p)
			p.Wait()
			h.neverLate()
		})
	}
}

// A command that's run for a press is a press. One that's typed stays as it is: it waits for the TV.
func TestACommandsKeyThatHangs(t *testing.T) {
	for _, args := range [][]string{{"tv", "key", "up"}, {"tv", "pause"}} {
		t.Run(name(args), func(t *testing.T) {
			h := hanging(t, "tx")
			if r := h.With("RIMOKON_PRESS=0").Rimokon(args...); r.Code != 1 || strings.Count(r.Err, "\n") != 1 || !strings.HasSuffix(r.Err, notSent+"\n") {
				t.Errorf("exit %d, %q", r.Code, r.Err)
			}
			h.neverLate()
			h.forget()
			h.Rimokon(args...).Want(0, "", "")
			if late := h.late(); !slices.Equal(late, slices.DeleteFunc(h.sent(), func(l string) bool { return l == "self" })) {
				t.Errorf("typed, cec-client did %q", late)
			}
		})
	}
}
