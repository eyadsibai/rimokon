package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
)

// holdTV is a pollTV whose keys can be held down: it notes when one goes down and up, among its keys.
type holdTV struct {
	*pollTV
	lost  chan struct{}
	upErr error
}

func (h *holdTV) LongPressKeys() []device.Key { return []device.Key{"UP", "HOME"} }

func (h *holdTV) KeyDown(ctx context.Context, k device.Key) (device.Held, error) {
	h.Key(ctx, "+"+k)
	return device.Held{Up: func() error { h.Key(ctx, "-"+k); return h.upErr }, Lost: h.lost}, nil
}

func (h *holdTV) seen() (keys string, polls int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(keyStrings(h.keys), " "), h.polls
}

// wants waits for the TV to have had these.
func (h *holdTV) wants(t *testing.T, want string) {
	t.Helper()
	got := ""
	for end := time.Now().Add(5 * time.Second); got != want && time.Now().Before(end); time.Sleep(time.Millisecond) {
		got, _ = h.seen()
	}
	if got != want {
		t.Fatalf("the TV got %q, want %q", got, want)
	}
}

type runningPipe struct {
	io.WriteCloser
	out, errOut lockedBuffer
	done        chan error
	stop        context.CancelFunc
}

func (h *holdTV) pipe(t *testing.T) *runningPipe {
	in, w := io.Pipe()
	p := &runningPipe{WriteCloser: w, done: make(chan error, 1)}
	var ctx context.Context
	ctx, p.stop = context.WithCancel(t.Context())
	go func() {
		p.done <- pipeCommand("samsung", &p.out, &p.errOut).sessionPipe(ctx, h, h, linesOf(t, in), &p.out)
	}()
	return p
}

func TestSessionPipeHold(t *testing.T) {
	tv := &holdTV{pollTV: &pollTV{answers: []error{nil}, every: time.Hour}}
	p := tv.pipe(t)
	io.WriteString(p, "hold UP\nrelease HOME\nrelease\nrelease up\n")
	tv.wants(t, "+UP -UP") // however it's written
	io.WriteString(p, "release up\nhold HOME\nhold UP\nkey BACK\nhold UP\nbogus\nhold HOME\n")
	p.Close()
	if err := <-p.done; err != nil || p.errOut.String() != "" {
		t.Errorf("ended with %v, said %q", err, p.errOut.String())
	}
	tv.wants(t, "+UP -UP +HOME -HOME +UP -UP BACK +UP -UP +HOME -HOME")
	if want := `{"power": "Active"}` + "\n" + `{"ready": true, "keyboard": false, "hold_keys": ["UP", "HOME"]}` + "\n"; p.out.String() != want {
		t.Errorf("out %q, want %q", p.out.String(), want)
	}
}

// A release that never comes doesn't leave the key down.
func TestSessionPipeHoldEndsByItself(t *testing.T) {
	old := holdLimit
	t.Cleanup(func() { holdLimit = old })
	holdLimit = 50 * time.Millisecond
	tv := &holdTV{pollTV: &pollTV{answers: []error{nil}, every: time.Hour}}
	p := tv.pipe(t)
	io.WriteString(p, "hold UP\n")
	tv.wants(t, "+UP -UP")
	io.WriteString(p, "release UP\nkey HOME\n")
	p.Close()
	if err := <-p.done; err != nil {
		t.Error(err)
	}
	tv.wants(t, "+UP -UP HOME")
}

// The power isn't asked meanwhile: a TV that takes its time with that would have the release wait.
func TestSessionPipeHoldPutsOffThePolls(t *testing.T) {
	tv := &holdTV{pollTV: &pollTV{answers: []error{nil}, every: time.Millisecond}}
	p := tv.pipe(t)
	io.WriteString(p, "hold UP\n")
	tv.wants(t, "+UP")
	_, before := tv.seen()
	time.Sleep(100 * time.Millisecond)
	if _, now := tv.seen(); now != before {
		t.Errorf("asked %d times during the hold", now-before)
	}
	io.WriteString(p, "release UP\n")
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, now := tv.seen(); now > before+1 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the power isn't asked any more")
		}
	}
	p.Close()
	<-p.done
}

// The connection ends during a hold: the key is let go at once, and whether the TV is still on is asked then.
func TestSessionPipeHoldLost(t *testing.T) {
	tv := &holdTV{pollTV: &pollTV{answers: []error{nil, errOff}, every: time.Hour}, lost: make(chan struct{})}
	p := tv.pipe(t)
	io.WriteString(p, "hold UP\n")
	tv.wants(t, "+UP")
	close(tv.lost)
	tv.wants(t, "+UP -UP")
	for end := time.Now().Add(5 * time.Second); !strings.Contains(p.out.String(), "Standby"); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("it only said %q", p.out.String())
		}
	}
	p.Close()
	if err := <-p.done; err != nil {
		t.Error(err)
	}
	tv.wants(t, "+UP -UP")
}

// A key that can't be let go is said, and what comes next goes all the same; at the pipe's end, it's why.
func TestSessionPipeHoldStaysDown(t *testing.T) {
	still := errors.New("the key is still down")
	tv := &holdTV{pollTV: &pollTV{answers: []error{nil}, every: time.Hour}, upErr: still}
	p := tv.pipe(t)
	io.WriteString(p, "hold UP\nkey BACK\nhold UP\nrelease UP\nhold HOME\n")
	tv.wants(t, "+UP -UP BACK +UP -UP +HOME")
	p.Close()
	if err := <-p.done; err != still {
		t.Errorf("ended with %v", err)
	}
	if want := strings.Repeat("rimokon: pipe: release: the key is still down\n", 2); p.errOut.String() != want {
		t.Errorf("said %q, want %q", p.errOut.String(), want)
	}
	tv.wants(t, "+UP -UP BACK +UP -UP +HOME -HOME")
}

// slowUp takes a moment to let go of its key, as it does over the network. It says so a moment later: whatever the
// first signal does is done by then.
type slowUp struct{ *holdTV }

func (slowUp) KeyDown(context.Context, device.Key) (device.Held, error) {
	fmt.Println("held")
	return device.Held{Up: func() error {
		time.Sleep(100 * time.Millisecond)
		fmt.Println("letting go")
		time.Sleep(300 * time.Millisecond)
		fmt.Println("let go")
		return nil
	}}, nil
}

// One signal can come twice: a window or the phone page's server that is stopped together with its pipe stops the
// pipe as well, and the Mac app sends it to the pipe and to its group.
func TestPipeLetsGoThoughTwoSignalsCome(t *testing.T) {
	if os.Getenv("RIMOKON_TEST_SIGNAL_CHILD") == "1" {
		in, w, _ := os.Pipe()
		io.WriteString(w, "hold UP\n")
		os.Stdin = in
		tv := slowUp{&holdTV{pollTV: &pollTV{answers: []error{nil}, every: time.Hour}}}
		c := &command{rimokon: &rimokon{stdout: os.Stdout, stderr: os.Stderr}, kind: "samsung", drv: fakeDriver{s: tv}}
		code := c.signalled(context.Background(), func(ctx context.Context) int { return c.pipe(ctx, nil) })
		fmt.Printf("code %d, to end by %v\n", code, c.endBy)
		os.Exit(0)
	}
	next, send, exited := signalChild(t)
	next("held")
	send(syscall.SIGTERM)
	next("letting go")
	send(syscall.SIGTERM)
	next("let go")
	next(fmt.Sprintf("code 143, to end by %v", syscall.SIGTERM))
	if err := <-exited(); err != nil {
		t.Errorf("exit: %v", err)
	}
}

func TestSessionPipeHoldStopped(t *testing.T) {
	tv := &holdTV{pollTV: &pollTV{answers: []error{nil}, every: time.Hour}}
	p := tv.pipe(t)
	defer p.Close()
	io.WriteString(p, "hold UP\n")
	tv.wants(t, "+UP")
	p.stop()
	if err := <-p.done; !errors.Is(err, context.Canceled) {
		t.Errorf("ended with %v", err)
	}
	tv.wants(t, "+UP -UP")
}

// A TV whose driver can't hold a key says so to whoever numbers the line, and its first line names no keys.
func TestSessionPipeCantHold(t *testing.T) {
	var out, errOut bytes.Buffer
	tv := &pollTV{answers: []error{nil}, every: time.Hour}
	presses := keypress.New(func(string) {})
	presses.AnswerTo(&out)
	lines, stop := presses.Lines(strings.NewReader("hold UP\n@1:0 hold UP\n@2:0 release UP\nkey UP\n"))
	defer stop()
	if err := pipeCommand("cec", &out, &errOut).sessionPipe(presses.In(t.Context()), tv, tv, lines, &out); err != nil {
		t.Fatal(err)
	}
	want := `{"power": "Active"}` + "\n" + `{"ready": true, "keyboard": false, "info": false}` + "\n" +
		`{"id": 1, "sent": false, "why": "can't hold that remote key"}` + "\n" + `{"id": 2, "sent": true}` + "\n"
	if out.String() != want || errOut.Len() != 0 || !slices.Equal(tv.keys, []device.Key{"UP"}) {
		t.Errorf("out %q, want %q; said %q; keys %q", out.String(), want, errOut.String(), tv.keys)
	}
}
