//go:build linux || darwin

package samsung

import (
	"fmt"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
)

// beam pipe, which the remote window and rimokon web keep open for quick keys (#185).

const (
	active     = `{"power": "Active"}` + "\n"
	inStandby  = `{"power": "Standby"}` + "\n"
	ready      = `{"ready": true, "keyboard": false, "hold_keys": ["UP", "DOWN", "LEFT", "RIGHT", "ENTER", "HOME", "BACK"]}` + "\n"
	remoteOnce = "the remote control connection to be open"
)

// piping is a pipe that has said this.
func (h *home) piping(said string, args ...string) *contract.Process {
	h.t.Helper()
	p := h.Start(append(args, "pipe")...)
	h.says(p, said)
	return p
}

// says waits for all that the pipe has said to be this.
func (h *home) says(p *contract.Process, want string) {
	h.t.Helper()
	h.Until("the pipe to say it", func() bool { return len(p.Out()) >= len(want) || p.Ended() })
	if p.Out() != want {
		h.t.Fatalf("the pipe said %q, want %q; stderr %q", p.Out(), want, p.Err())
	}
}

// pressed waits for the TV to have had these keys.
func (h *home) pressed(keys ...string) {
	h.t.Helper()
	h.Until("the keys", func() bool { return len(h.state().Keys) >= len(keys) })
	h.wantKeys(keys...)
}

// connections is how many the remote control has had.
func (h *home) connections(want int) {
	h.t.Helper()
	if got := h.state().Clients; len(got) != want {
		h.t.Errorf("%d connections to the remote control, want %d", len(got), want)
	}
}

func TestPipe_OneConnectionForAllItsKeys(t *testing.T) {
	h := newTV(t)
	p := h.piping(active + ready)
	h.connections(1) // before the first key, so that it's as quick as the others
	p.Write("key UP\nkey KEY_RED\nenter\nmove 3 4\ntext my words\ndel 2\nkey HOME\n")
	h.pressed("KEY_UP", "KEY_RED", "KEY_ENTER", "KEY_HOME")
	h.connections(1)
	p.CloseInput()
	p.Wait().Want(0, active+ready, "")
	if n := h.state().Prompts; n != 0 {
		t.Errorf("the TV asked %d times whether to pair", n)
	}
	if strings.Contains(h.read(log), "10203040") {
		t.Error("the TV's token is in the log")
	}
}

// Who numbers its lines is told what became of each.
func TestPipe_AnswersItsLines(t *testing.T) {
	h := newTV(t)
	p := h.piping(active + ready)
	p.Write("@1:0 key UP\n@2:0 text my words\n@3:0 del 1\n")
	h.says(p, active+ready+`{"id": 1, "sent": true}`+"\n"+
		`{"id": 2, "sent": false, "why": "can't type"}`+"\n"+`{"id": 3, "sent": false, "why": "can't type"}`+"\n")
	p.CloseInput()
	p.Wait().Want(0, p.Out(), "")
	h.wantKeys("KEY_UP")
}

func TestPipe_ConnectsAgainForTheNextKey(t *testing.T) {
	for _, how := range []string{"hang_up", "cut"} {
		t.Run(how, func(t *testing.T) {
			h := newTV(t)
			const sent = `{"id": 1, "sent": true}` + "\n"
			p := h.piping(active + ready)
			p.Write("@1:0 key UP\n")
			h.says(p, active+ready+sent)
			h.sim.Set(to{"count_open": true, how: true})
			h.Until("the connection to be gone", func() bool { return *h.state().Open == 0 })
			p.Write("key DOWN\nkey VOLUMEDOWN\n")
			h.pressed("KEY_UP", "KEY_DOWN", "KEY_VOLDOWN") // each of them once
			h.connections(2)
			p.CloseInput()
			p.Wait().Want(0, active+ready+sent, "")
		})
	}
}

// A TV in standby takes no keys, so its connection isn't kept, even by a TV that would.
func TestPipe_HangsUpInStandby(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"holds_on": true, "count_open": true})
	p := h.piping(active + ready)
	h.sim.Set(to{"power": "standby"})
	h.says(p, active+ready+inStandby)
	h.Until("the connection to be gone", func() bool { return *h.state().Open == 0 })
	p.CloseInput()
	p.Wait().Want(0, active+ready+inStandby, "")
}

// A TV that has been quiet is asked whether it answers before a key goes (#760; the page's test has one
// that doesn't); one that never answers that isn't waited for. With debugging on, the log says which it is.
func TestPipe_ATVThatDoesntKnowPings(t *testing.T) {
	h := newTV(t).with("RIMOKON_DEBUG=1")
	for i, no := range []bool{true, false} {
		h.sim.Set(to{"no_pong": no})
		p := h.piping(active + ready)
		time.Sleep(300 * time.Millisecond)
		p.Write("key UP\n")
		h.Until("the key", func() bool { return len(h.state().Keys) == i+1 })
		p.CloseInput()
		p.Wait().Want(0, active+ready, "")
		if n := strings.Count(h.read(log), "DEBUG"); n == 0 || strings.Count(h.read(log), "samsung: the TV answers pings") != i {
			t.Errorf("no_pong %v: the log is %s", no, h.read(log))
		}
	}
}

func TestPipe_SaysStandbyAndOn(t *testing.T) {
	h := newTV(t)
	p := h.piping(active + ready)
	h.sim.Set(to{"power": "standby", "count_open": true})
	h.says(p, active+ready+inStandby)
	h.sim.Set(to{"power": "on"})
	h.says(p, active+ready+inStandby+active)
	h.Until(remoteOnce, func() bool { return *h.state().Open == 1 })
	p.Write("key UP\n")
	h.pressed("KEY_UP")
	h.connections(2)
	p.CloseInput()
	p.Wait().Want(0, active+ready+inStandby+active, "")
}

func TestPipe_OpenedInStandby(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"power": "standby", "count_open": true})
	p := h.with(noWOL).piping(inStandby + ready)
	p.Write("wake\n")
	h.sim.Set(to{"power": "on"})
	h.says(p, inStandby+ready+active)
	h.Until(remoteOnce, func() bool { return *h.state().Open == 1 })
	p.Write("key UP\n")
	h.pressed("KEY_UP")
	p.CloseInput()
	p.Wait().Want(0, inStandby+ready+active, "")
}

// Opening the remote has a TV that isn't paired ask, once; a page's or a retry's pipe doesn't.
func TestPipe_NotPaired(t *testing.T) {
	h := newUnpaired(t)
	h.with(pair.NoAsking).Beam("pipe").Want(1, "", "beam: "+pair.ErrDidntAsk.Error()+"\n")
	if n := h.state().Prompts; n != 0 {
		t.Fatalf("the TV asked %d times", n)
	}
	h.sim.Set(to{"pairing": "deny"})
	h.Beam("pipe").Want(1, "", "samsungtv: can't open the remote control of the TV at "+h.host+refuses)
	h.sim.Set(to{"pairing": "accept"})
	p := h.piping(active + ready)
	p.Write("key UP\n")
	h.pressed("KEY_UP")
	p.CloseInput()
	p.Wait().Want(0, active+ready, "")
	if n := h.state().Prompts; n != 2 {
		t.Errorf("the TV asked %d times, want 2", n)
	}
}

func TestPipe_TheTVGoesAway(t *testing.T) {
	h := newTV(t)
	h.tv(nowhere)
	h.Beam("pipe").Want(1, "", "samsungtv: TV at "+nowhere+" not reachable. Is it on? Try: rimokon on\n")
	h.tv(h.host)
	p := h.piping(active + ready)
	h.sim.Set(to{"silent": []string{"rest"}})
	p.Wait().Want(1, active+ready, "samsungtv: TV at "+h.host+" not reachable. Is it on? Try: rimokon on\n")
}

// The volume limits hold for each key of a pipe, and it goes on.
func TestPipe_VolumeLimits(t *testing.T) {
	h := newTV(t)
	h.ConfigTOML("default = 'living'\n[tv.living]\nmac = '" + mac + "'\nkind = 'samsung'\nhost = '" + h.host + `'
[volume_limits]
timezone="UTC"
[volume_limits.tv.living]
quiet_hours=[{from="00:00",to="12:00",max=16},{from="12:00",to="00:00",max=16}]
`)
	p := h.piping(active + ready)
	p.Write("key VOLUMEUP\nkey VOLUMEUP\nkey UP\n")
	h.pressed("KEY_UP") // the volume went up over DLNA, to no more than the limit
	p.CloseInput()
	r := p.Wait()
	if r.Code != 0 || r.Out != active+ready || strings.Count(r.Err, "\n") != 1 || !strings.HasPrefix(r.Err, "samsungtv pipe: key: volume limit is 16 right now") {
		t.Errorf("exit %d, said %q and %q", r.Code, r.Out, r.Err)
	}
	if v := h.state().Volume; v != 16 {
		t.Errorf("the volume is %d", v)
	}
}

// With a speaker linked, the pipe is the TV's all the same.
func TestPipe_WithASpeaker(t *testing.T) {
	h := newTV(t)
	h.speaker()
	for _, args := range [][]string{{"pipe"}, {"tv", "pipe"}} {
		h.input("key VOLUMEUP\n").Beam(args...).Want(0, active+ready, "")
	}
	if got := h.state().Keys; !slices.Equal(got, []string{"KEY_VOLUP", "KEY_VOLUP"}) {
		t.Errorf("the TV got %q", got)
	}
}

// A TV that's turned on while a remote is open asks nobody by itself whether to pair: a key that's pressed
// has it ask.
func TestPipe_NotPairedAndTurnedOn(t *testing.T) {
	h := newUnpaired(t)
	h.sim.Set(to{"power": "standby"})
	p := h.piping(inStandby + ready)
	h.sim.Set(to{"power": "on"})
	h.says(p, inStandby+ready+active)
	h.wantPrompts(0)
	p.Write("key UP\n")
	h.pressed("KEY_UP")
	h.wantPrompts(1)
	p.CloseInput()
	p.Wait().Want(0, inStandby+ready+active, "")
}

// One whose remote control isn't up yet as it starts is said to be on all the same, and soon.
func TestPipe_TurnedOnButSilent(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"power": "standby"})
	p := h.piping(inStandby + ready)
	h.sim.Set(to{"power": "on", "silent": []string{"ws"}})
	began := time.Now()
	h.says(p, inStandby+ready+active)
	if took := time.Since(began); took > 8*time.Second { // it's asked every 2 s, and given 3 s
		t.Errorf("it took %v", took)
	}
	p.CloseInput()
	p.Wait().Want(0, inStandby+ready+active, "")
}

// Each numbered press is one somebody made, however quickly they tap: the page doesn't repeat a key.
func TestPipe_QuickTaps(t *testing.T) {
	h := newTV(t)
	p := h.with("BEAM_TEST_KEY_WAIT=60").piping(active + ready)
	want, keys := active+ready, []string{}
	for i := range 12 {
		p.Write(fmt.Sprintf("@%d:0 key RIGHT\n", i+1))
		want += fmt.Sprintf(`{"id": %d, "sent": true}`+"\n", i+1)
		keys = append(keys, "KEY_RIGHT")
		time.Sleep(80 * time.Millisecond)
	}
	h.says(p, want)
	h.wantKeys(keys...)
	p.CloseInput()
	p.Wait().Want(0, want, "")
}

// Stopped while a TV that hangs is waited for, it ends at once.
func TestPipe_StoppedWhileTheTVHangs(t *testing.T) {
	h := newTV(t)
	p := h.with("BEAM_TEST_KEY_WAIT=60").piping(active + ready)
	p.Write("key UP\n")
	h.pressed("KEY_UP")
	h.sim.Set(to{"no_pong": true, "hang_up": true})
	p.Write("key DOWN\n")
	h.pressed("KEY_UP", "KEY_DOWN")
	began := time.Now()
	p.Signal(syscall.SIGTERM)
	p.Wait()
	if took := time.Since(began); took > 3*time.Second {
		t.Errorf("it took %v to end", took)
	}
}
