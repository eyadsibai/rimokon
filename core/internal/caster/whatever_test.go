package caster

import (
	"context"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// castHere has p as the player of a service in a home of its own.
func castHere(t *testing.T, p player) *home {
	t.Helper()
	h := newHome(t)
	for _, line := range h.env {
		k, v, _ := strings.Cut(line, "=")
		t.Setenv(k, v)
	}
	if err := os.MkdirAll(h.run, 0o700); err != nil {
		t.Fatal(err)
	}
	s := newService(h.run, 0, &serviceLog{w: os.Stderr})
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.RunContext(ctx, func(*Service) player { return p }) }()
	t.Cleanup(func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	h.until("the service is ready", func() bool { return s.last.Load() != nil })
	return h
}

func castNow(t *testing.T, c *Casting) *device.Playing {
	t.Helper()
	p, err := c.Now(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// What a call pauses is whatever Rimokon casts, and only that playback goes on again.
func TestACallsPauseBelongsToOnePlayback(t *testing.T) {
	p := &pretend{state: "idle", index: -1}
	h := castHere(t, p)
	c := &Casting{}
	if p := castNow(t, c); p != nil {
		t.Fatalf("nothing is cast, and it says %+v", p)
	}
	if c.Tell(t.Context(), true) == nil {
		t.Error("it has nothing go on")
	}
	h.tell(`{"cmd":"play","args":["/a.mkv","/b.mkv"],"opts":{"tv":"den","host":"127.0.0.1"}}`)
	was := castNow(t, c)
	if was == nil || was.State != "playing" || was.ID == "" || was.Position >= 0 {
		t.Fatalf("it plays, and it says %+v", was)
	}
	if err := c.Tell(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if now := castNow(t, c); now == nil || now.State != "paused" || now.ID != was.ID {
		t.Fatalf("it's paused, and it says %+v, not %s", now, was.ID)
	}
	if err := c.Tell(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	old := *c // as it was before the person started another video, at the same place in the queue
	h.tell(`{"cmd":"play","args":["/other.mkv"],"opts":{"tv":"den","host":"127.0.0.1"}}`)
	if old.Tell(t.Context(), false) == nil {
		t.Error("the pause for one video reached another")
	}
	if now := castNow(t, c); now == nil || now.State != "playing" || now.ID == was.ID {
		t.Errorf("another video plays, and it says %+v", now)
	}
	h.tell(`{"cmd":"stop"}`)
	if now := castNow(t, c); now != nil {
		t.Errorf("it's stopped, and it says %+v", now)
	}
}

// A new route can be saved between looking at the cast and giving it a command.
func TestACallChecksAgainBeforeControllingACast(t *testing.T) {
	for _, resume := range []bool{false, true} {
		t.Run(map[bool]string{false: "pause", true: "resume"}[resume], func(t *testing.T) {
			h := castHere(t, &pretend{state: "idle", index: -1})
			save := func(away string) {
				h.write("config/rimokon/config.toml", "[tv.den]\nkind='lg'\nhost='127.0.0.1'\nremote="+away+"\n", 0o600)
			}
			save("false")
			h.tell(`{"cmd":"play","args":["/a.mkv","/b.mkv"],"opts":{"tv":"den","host":"127.0.0.1"}}`)
			c := &Casting{}
			if resume {
				castNow(t, c)
				if err := c.Tell(t.Context(), false); err != nil {
					t.Fatal(err)
				}
			}
			before := castNow(t, c)
			if before == nil || before.ID == "" {
				t.Fatal("no cast at home")
			}
			save("true")
			if err := c.Tell(t.Context(), resume); err == nil {
				t.Error("the call still controlled a cast that was now away from home")
			}
			if got := castNow(t, c); got == nil || got.State != forTheCall {
				t.Error("a fresh look did not leave the cast alone")
			}
		})
	}
}

// Whoever has it pause, go on or seek has the say from then on, with what the call was about to send on its way
// already. What doesn't touch the playback changes nothing.
func TestSomebodysCommandEndsACallsSay(t *testing.T) {
	const automation = "automation"
	for _, c := range []struct {
		name, cmd string
		ends      bool
	}{
		{"a pause", `{"cmd":"pause"}`, true}, {"play", `{"cmd":"resume"}`, true}, {"a seek", `{"cmd":"seek","args":[9]}`, true},
		{"a pause by the home's automation", automation, true}, {"one more video", `{"cmd":"add","args":["/b.mkv"]}`, false}, {"a question", `{"cmd":"status"}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := castHere(t, &quick{pretend{state: "playing", srcs: []string{"/a.mkv"}, tv: "den", host: "127.0.0.1"}})
			call := &Casting{}
			was := castNow(t, call)
			if c.cmd == automation {
				p, ok := WatchCast(t.Context(), "den", "127.0.0.1")
				if !ok || p.Control(t.Context(), "pause") != nil {
					t.Fatal("automation couldn't pause it")
				}
			} else {
				h.tell(c.cmd)
			}
			paused := h.tell(`{"cmd":"status"}`)["state"].(map[string]any)["state"] == "paused"
			if err := call.Tell(t.Context(), paused); (err != nil) != c.ends {
				t.Errorf("a call's command after that: %v", err)
			}
			if now := castNow(t, call); now == nil || (now.ID != was.ID) != c.ends {
				t.Errorf("it was %+v, and is %+v", was, now)
			}
		})
	}
}

// quick seeks at once.
type quick struct{ pretend }

func (p *quick) Do(cmd string, args []any, opts *jsonv.Object) error {
	if cmd == "seek" {
		return nil
	}
	return p.pretend.Do(cmd, args, opts)
}

func TestACastThatIsAboutToPlay(t *testing.T) {
	for _, state := range []string{"preparing", "starting"} {
		t.Run(state, func(t *testing.T) {
			castHere(t, &pretend{state: state, srcs: []string{"/a.mkv"}})
			c := &Casting{}
			if now := castNow(t, c); now == nil || now.State != "starting" || now.ID != "" {
				t.Errorf("it says %+v", now)
			}
			if c.Tell(t.Context(), false) == nil {
				t.Error("it took a pause")
			}
		})
	}
}

// A call may be heard through this computer's sound on the TV, and a presentation is shown to the others.
func TestACallLeavesItsOwnSoundAndAPresentationAlone(t *testing.T) {
	h := castHere(t, &sounding{pretend{state: "playing", srcs: []string{computerSound}, tv: "den", host: "127.0.0.1"}})
	c := &Casting{}
	if now := castNow(t, c); now == nil || now.State != forTheCall {
		t.Errorf("the computer's sound is on the TV, and it says %+v", now)
	}
	if c.Tell(t.Context(), false) == nil {
		t.Error("it took a pause")
	}
	l, err := net.Listen("unix", presentationSocket(h.run))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if now := castNow(t, c); now == nil || now.State != forTheCall {
		t.Errorf("a presentation is on the TV, and it says %+v", now)
	}
}

// A presentation that was killed leaves its socket behind, and nobody presents any more.
func TestACallAfterAPresentationThatWasKilled(t *testing.T) {
	h := castHere(t, &pretend{state: "playing", srcs: []string{"/a.mkv"}, tv: "den", host: "127.0.0.1"})
	l, err := net.Listen("unix", presentationSocket(h.run))
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	l.Close()
	if now := castNow(t, &Casting{}); now == nil || now.State != "playing" {
		t.Errorf("a film is cast, and it says %+v", now)
	}
}

// sounding plays what this computer does.
type sounding struct{ pretend }

func (p *sounding) Status() status {
	st := p.pretend.Status()
	st.State.Set("kind", computerSound)
	return st
}

// groupOf plays on several TVs: each broadcast is another one, whatever it plays.
type groupOf struct {
	pretend
	on *broadcast
}

func (p *groupOf) Status() status {
	st := p.pretend.Status()
	st.group = p.on
	st.State.Set("group", []any{jsonv.NewObject().Set("name", "den"), jsonv.NewObject().Set("name", "kitchen")})
	return st
}

func (p *groupOf) Do(cmd string, args []any, opts *jsonv.Object) error {
	if cmd == "play" {
		p.on = &broadcast{}
	}
	return p.pretend.Do(cmd, args, opts)
}

func TestACallPausesAGroup(t *testing.T) {
	h := castHere(t, &groupOf{pretend: pretend{state: "idle", index: -1}})
	const play = `{"cmd":"play","args":["/a.mkv"],"opts":{"tv":"den","host":"127.0.0.1"}}`
	h.tell(play)
	c := &Casting{}
	was := castNow(t, c)
	if was == nil || was.State != "playing" || was.ID == "" {
		t.Fatalf("a group plays, and it says %+v", was)
	}
	if _, ok := WatchCast(t.Context(), "den", "127.0.0.1"); ok {
		t.Error("automation is offered a group")
	}
	if err := c.Tell(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if now := castNow(t, c); now == nil || now.State != "paused" || now.ID != was.ID {
		t.Fatalf("the group is paused, and it says %+v", now)
	}
	h.tell(play)
	if now := castNow(t, c); now == nil || now.ID == was.ID {
		t.Errorf("the same file was sent again, and it's still %+v", now)
	}
}

// slowTV takes longer for a pause than the time in which one has to begin.
type slowTV struct{ pretend }

func (p *slowTV) Do(cmd string, args []any, opts *jsonv.Object) error {
	if cmd == "pause" {
		time.Sleep(1500 * time.Millisecond)
	}
	return p.pretend.Do(cmd, args, opts)
}

func TestATVThatTakesAPauseLate(t *testing.T) {
	castHere(t, &slowTV{pretend{state: "playing", srcs: []string{"/a.mkv"}, tv: "den", host: "127.0.0.1"}})
	c := &Casting{}
	castNow(t, c)
	if err := c.Tell(t.Context(), false); err != nil {
		t.Fatal("it took the pause, and that's said to have failed: ", err)
	}
	if now := castNow(t, c); now == nil || now.State != "paused" {
		t.Errorf("it's paused, and it says %+v", now)
	}
}

// Asking what's cast starts no service, and with one that doesn't answer it's an error, not "nothing".
func TestAskingWhatIsCastStartsNothing(t *testing.T) {
	h := newHome(t)
	for _, line := range h.env {
		k, v, _ := strings.Cut(line, "=")
		t.Setenv(k, v)
	}
	c := &Casting{}
	if now := castNow(t, c); now != nil {
		t.Errorf("with no service, it says %+v", now)
	}
	if _, err := os.Stat(socketIn(h.run)); !os.IsNotExist(err) {
		t.Error("it started a service")
	}
	if err := os.MkdirAll(h.run, 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", socketIn(h.run)) // a service that takes the question, and hangs
	if err != nil {
		t.Fatal(err)
	}
	if now, err := c.Now(t.Context()); err == nil {
		t.Errorf("nobody answers, and it says %+v", now)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	l.Close() // and one that's gone, and has left its socket
	if now := castNow(t, c); now != nil {
		t.Errorf("the service is gone, and it says %+v", now)
	}
}
