//go:build linux || darwin

package adb

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/sim/firetv"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// Making a key takes a while, so that the tests share two.
var (
	ours    = sync.OnceValue(mustKey)
	another = sync.OnceValue(mustKey)
)

func mustKey() *Key {
	k, err := NewKey()
	if err != nil {
		panic(err)
	}
	return k
}

func start(t *testing.T, as map[string]any) *firetv.Sim {
	t.Helper()
	tv, err := firetv.Start(firetv.Options{Port: firetv.FreePort, DIALPort: firetv.FreePort, SSDPPort: firetv.FreePort, TV: as})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tv.Close() })
	return tv
}

func change(t *testing.T, tv *firetv.Sim, to map[string]any) {
	t.Helper()
	if err := tv.Set(to); err != nil {
		t.Fatal(err)
	}
}

// patient is how the tests connect where nothing is meant to take its time.
func patient(k *Key) Options {
	return Options{Key: k, Timeout: 20 * time.Second, Wait: 20 * time.Second}
}

// asking is patient, with somebody who is asked at the TV.
func asking(k *Key) Options {
	o := patient(k)
	o.Ask = func() error { return nil }
	return o
}

func connected(t *testing.T, tv *firetv.Sim) *Conn {
	t.Helper()
	change(t, tv, map[string]any{"prompt": firetv.Allowed})
	c, err := Dial(t.Context(), tv.Addr(), asking(ours()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestKeyInItsFile(t *testing.T) {
	text, err := ours().PEM()
	if err != nil {
		t.Fatal(err)
	}
	k, err := ParseKey(strings.TrimSpace(text))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(k.announced(), ours().announced()) {
		t.Error("the key that was read is another one")
	}
	for _, bad := range []string{"", "a key", strings.Replace(text, "PRIVATE", "PUBLIC", 2), text[:len(text)/2], strings.Replace(text, "MII", "MIJ", 1)} {
		if _, err := ParseKey(bad); err == nil || len(err.Error()) > 40 {
			t.Errorf("reading %d bytes that are no key: %v", len(bad), err)
		}
	}
	for _, how := range []string{"%v", "%+v", "%#v", "%s"} {
		if got := fmt.Sprintf(how, k); got != "an ADB key" {
			t.Errorf("%s prints %q", how, got)
		}
	}
}

// What a TV does with a key that it doesn't know depends on who answers its prompt.
func TestWhoIsLetIn(t *testing.T) {
	for _, c := range []struct {
		name          string
		as            map[string]any
		err           error
		prompts       int
		asked, stored bool // the prompt was announced; the next connection gets in without one
	}{
		{"allowed", map[string]any{"prompt": firetv.Allowed}, nil, 1, true, true},
		{"allowed for once", map[string]any{"prompt": firetv.AllowedOnce}, nil, 1, true, false},
		{"allowed, and only another connection is told", map[string]any{"prompt": firetv.AllowedMute}, nil, 1, true, true},
		{"nobody answers", map[string]any{"prompt": firetv.Ignored}, ErrUnanswered, 1, true, false},
		{"the TV hangs up", map[string]any{"prompt": firetv.HungUp}, ErrHungUp, 1, true, false},
		{"another token first", map[string]any{"prompt": firetv.Allowed, "second_token": true}, nil, 1, true, true},
		{"anybody gets in", map[string]any{"no_prompt": true}, nil, 0, false, true},
		{"wireless debugging", map[string]any{"tls": true}, ErrWireless, 0, false, false},
		{"debugging is off", map[string]any{"debugging": false}, ErrOff, 0, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			tv := start(t, c.as)
			asked := 0
			o := patient(ours())
			if c.err == ErrUnanswered || c.as["prompt"] == firetv.AllowedMute {
				o.Wait = 50 * time.Millisecond
			}
			o.Ask = func() error { asked++; return nil }
			conn, err := Dial(t.Context(), tv.Addr(), o)
			if !errors.Is(err, c.err) {
				t.Fatalf("connecting: %v, want %v", err, c.err)
			}
			if conn != nil {
				if conn.Model != "AFTSSS" {
					t.Errorf("the model is %q", conn.Model)
				}
				conn.Close()
			}
			if got := tv.State().Prompts; got != c.prompts || (asked == 1) != c.asked || asked > 1 {
				t.Errorf("the TV asked %d times, and that was announced %d times", got, asked)
			}
			next, err := Dial(t.Context(), tv.Addr(), patient(ours()))
			if (err == nil) != c.stored {
				t.Errorf("the next connection: %v", err)
			}
			if next != nil {
				next.Close()
			}
			if got := tv.State().Prompts; got != c.prompts {
				t.Errorf("the next connection had the TV ask again, %d times", got)
			}
		})
	}
}

func TestNoPromptUnasked(t *testing.T) {
	tv := start(t, map[string]any{"prompt": firetv.Allowed})
	connected(t, tv)
	change(t, tv, map[string]any{"clear": true})
	no := errors.New("not now")
	refusing := patient(another())
	refusing.Ask = func() error { return no }
	for _, c := range []struct {
		name string
		o    Options
		err  error
	}{
		{"another computer's key", patient(another()), ErrNotAllowed},
		{"no key at all", patient(nil), ErrNotAllowed},
		{"whoever asks says no", refusing, no},
	} {
		if _, err := Dial(t.Context(), tv.Addr(), c.o); !errors.Is(err, c.err) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if got := tv.State().Prompts; got != 0 {
		t.Errorf("the TV asked %d times", got)
	}
}

// A TV with Android before 11 tells only one connection that its question was answered. The others get in all the
// same, and soon.
func TestTwoCommandsAskAtOnce(t *testing.T) {
	was := again
	again = 10 * time.Millisecond
	t.Cleanup(func() { again = was })
	tv := start(t, map[string]any{"prompt": firetv.Ignored})
	o := asking(ours())
	o.Wait = time.Minute
	in := make(chan error, 2)
	began := time.Now()
	for range 2 {
		go func() {
			c, err := Dial(t.Context(), tv.Addr(), o)
			if err == nil {
				_, err = c.Shell(t.Context(), "echo in")
				c.Close()
			}
			in <- err
		}()
	}
	for tv.State().Prompts < 2 {
		time.Sleep(5 * time.Millisecond)
	}
	change(t, tv, map[string]any{"prompt": firetv.AllowedMute}) // somebody says OK, and neither hears of it
	for range 2 {
		if err := <-in; err != nil {
			t.Error(err)
		}
	}
	if took := time.Since(began); took > 30*time.Second {
		t.Errorf("that took %v", took)
	}
}

// Somebody gives up while the TV asks: that's over at once.
func TestGivingUpWhileTheTVAsks(t *testing.T) {
	tv := start(t, nil)
	ctx, cancel := context.WithCancelCause(t.Context())
	why := errors.New("Ctrl+C")
	o := asking(ours())
	o.Ask = func() error { time.AfterFunc(20*time.Millisecond, func() { cancel(why) }); return nil }
	began := time.Now()
	if _, err := Dial(ctx, tv.Addr(), o); !errors.Is(err, why) || time.Since(began) > 10*time.Second {
		t.Errorf("after %v: %v", time.Since(began), err)
	}
}

// Every Fire OS runs a line and says what it wrote and how it ended, each in its own way.
func TestShell(t *testing.T) {
	for _, version := range []int{5, 6, 7, 8, 14} {
		c := connected(t, start(t, map[string]any{"fire_os": version}))
		for line, want := range map[string]Reply{
			"echo one; echo two":              {Out: []byte("one\ntwo\n")},
			"echo one; exit 7":                {Out: []byte("one\n"), Code: 7},
			"getprop ro.product.manufacturer": {Out: []byte("Amazon\n")},
			"echo one | grep -q two":          {Code: 1},
		} {
			got, err := c.Shell(t.Context(), line)
			if version == 5 && want.Code == 7 { // it has no status of its own, and "exit" leaves before ours is said
				if !errors.Is(err, ErrCut) {
					t.Errorf("Fire OS 5, %s: %v", line, err)
				}
				continue
			}
			if err != nil || !bytes.Equal(got.Out, want.Out) || got.Code != want.Code || len(got.Err) != 0 {
				t.Errorf("Fire OS %d, %s: %q, %q, %d, %v", version, line, got.Out, got.Err, got.Code, err)
			}
		}
		got, err := c.Shell(t.Context(), "nothing")
		if said := string(got.Out) + string(got.Err); err != nil || got.Code != 127 || !strings.HasSuffix(said, "nothing: not found\n") {
			t.Errorf("Fire OS %d, a command that isn't there: %q, %d, %v", version, said, got.Code, err)
		}
		if version > 5 && len(got.Out) != 0 {
			t.Errorf("Fire OS %d mixes its errors with the rest: %q", version, got.Out)
		}
	}
}

func TestExec(t *testing.T) {
	for _, version := range []int{5, 7} {
		c := connected(t, start(t, map[string]any{"fire_os": version}))
		b, err := c.Exec(t.Context(), "screencap -p", 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := png.Decode(bytes.NewReader(b)); err != nil {
			t.Errorf("Fire OS %d: %d bytes that are no picture: %v", version, len(b), err)
		}
		if b, err := c.Exec(t.Context(), "screencap -p", 5000); !errors.Is(err, ErrTooMuch) || b != nil {
			t.Errorf("more than what was asked for: %d bytes, %v", len(b), err)
		}
		if got, err := c.Shell(t.Context(), "echo still here"); err != nil || string(got.Out) != "still here\n" {
			t.Errorf("after that: %q, %v", got.Out, err)
		}
	}
}

func TestManyCommandsAtOnce(t *testing.T) {
	c := connected(t, start(t, nil))
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 5 {
				want := fmt.Sprintf("%d.%d\n", i, j)
				if got, err := c.Shell(t.Context(), "echo "+strings.TrimSpace(want)); err != nil || string(got.Out) != want {
					t.Errorf("%q, %v, want %q", got.Out, err, want)
				}
			}
		}()
	}
	wg.Wait()
}

// An answer that stops in the middle is only its command's, which its caller's time ends. The TV goes on.
func TestHalfAnAnswer(t *testing.T) {
	tv := start(t, nil)
	c := connected(t, tv)
	change(t, tv, map[string]any{"breaks": "half"})
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := c.Shell(ctx, "getprop ro.product.manufacturer"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("half an answer: %v", err)
	}
	if got, err := c.Shell(t.Context(), "echo next"); err != nil || string(got.Out) != "next\n" {
		t.Errorf("the next one: %q, %v", got.Out, err)
	}
}

// A connection that ends in the middle ends whatever runs, and says so to whoever comes after.
func TestTheTVLeaves(t *testing.T) {
	tv := start(t, nil)
	c := connected(t, tv)
	if c.Err() != nil {
		t.Errorf("it ended already: %v", c.Err())
	}
	change(t, tv, map[string]any{"breaks": "gone"})
	if _, err := c.Shell(t.Context(), "getprop ro.product.manufacturer"); !errors.Is(err, ErrClosed) {
		t.Errorf("as it leaves: %v", err)
	}
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("nobody was told")
	}
	if _, err := c.Shell(t.Context(), "echo secret words"); !errors.Is(err, ErrClosed) || !errors.Is(c.Err(), ErrClosed) || strings.Contains(err.Error(), "secret") {
		t.Errorf("afterwards: %v, %v", err, c.Err())
	}
	if err := c.Close(); err != nil {
		t.Errorf("closing it: %v", err)
	}
}

// An answer that's complete counts, also when the connection ends right after it: a TV that was put to sleep may do so.
func TestTheTVLeavesAfterItsAnswer(t *testing.T) {
	addr := fake(t, func(c net.Conn) {
		readMessage(c)
		c.Write(message{cnxn, version, oldMaxData, []byte("device::features=shell_v2")}.bytes())
		m, err := readMessage(c)
		if err != nil {
			return
		}
		for _, answer := range []message{{okay, 1, m.a, nil}, {wrte, 1, m.a, []byte("\x01\x03\x00\x00\x00yes\x03\x01\x00\x00\x00\x00")}, {clse, 1, m.a, nil}} {
			c.Write(answer.bytes())
		}
		readMessage(c) // (what the computer says to the answer)
		readMessage(c)
	})
	c, err := Dial(t.Context(), addr, patient(ours()))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	b, err := c.run(t.Context(), "shell,v2,raw:echo yes", maxReply, func(_ context.Context, write func() error) error {
		err := write()
		<-c.Done() // whoever waits for the answer may be this slow to look at it
		return err
	})
	if got, cut := readFrames(b); err != nil || cut != nil || string(got.Out) != "yes" {
		t.Errorf("%q, %v, %v", got.Out, cut, err)
	}
}

// A press goes with the line that Shell runs, and isn't late any more however long that takes. What Ask asks for it
// isn't its key yet: once it's too late, the question is given up, and Shell doesn't run its line any more.
func TestThePressOfAKey(t *testing.T) {
	gate := simkit.NewGate()
	tv, err := firetv.Start(firetv.Options{Port: firetv.FreePort, DIALPort: firetv.FreePort, SSDPPort: firetv.FreePort, Gate: gate})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tv.Close() })
	c := connected(t, tv)
	said := make(chan string, 9)
	presses := keypress.New(func(what string) { said <- what })
	defer presses.End()

	change(t, tv, map[string]any{"slow_ms": 1500})
	press := presses.At("one that takes long", time.Now())
	if _, err := c.Shell(press.In(t.Context()), "input keyevent 19"); err != nil && !press.Late() { // (a slow computer's is late)
		t.Errorf("while the TV takes long: %v", err)
	}
	press.Done()

	change(t, tv, map[string]any{"slow_ms": 0, "clear": true, "hold": "answers"})
	press = presses.At("one that waits", time.Now())
	defer press.Done()
	if _, err := c.Ask(press.In(t.Context()), "echo how loud"); !errors.Is(err, keypress.ErrLate) || !press.Late() {
		t.Errorf("a question that nobody answers: %v, late: %t", err, press.Late())
	}
	for what := ""; what != "one that waits"; {
		select {
		case what = <-said:
		case <-time.After(10 * time.Second):
			t.Fatal("nobody was told")
		}
	}
	if _, err := c.Ask(press.In(t.Context()), "echo again"); !errors.Is(err, keypress.ErrLate) {
		t.Errorf("a question for a late press: %v", err)
	}
	if _, err := c.Shell(press.In(t.Context()), "input keyevent 24"); !errors.Is(err, keypress.ErrLate) {
		t.Errorf("its key: %v", err)
	}
	change(t, tv, map[string]any{"hold": ""})
	if got, err := c.Ask(t.Context(), "echo next"); err != nil || string(got.Out) != "next\n" {
		t.Errorf("afterwards: %q, %v", got.Out, err)
	}
	if s := tv.State(); len(s.Keys) != 0 || slices.Contains(s.Lines, "echo again") {
		t.Errorf("the TV was asked %q and pressed %v", s.Lines, s.Keys)
	}
}

// A press waits until a TV that has been quiet answers again, or until that's too late. However many wait, it's asked
// once. Nothing but a press waits, nor one just after the TV said something.
func TestAPressWaitsForATVThatAnswers(t *testing.T) {
	for version, empty := range map[int]string{5: "exit\necho \"" + mark + "$?\"", 7: "exit"} { // without the newer shell, and with it
		gate := simkit.NewGate()
		tv, err := firetv.Start(firetv.Options{Port: firetv.FreePort, DIALPort: firetv.FreePort, SSDPPort: firetv.FreePort, Gate: gate,
			TV: map[string]any{"fire_os": version}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { tv.Close() })
		c := connected(t, tv)
		heard := func(when time.Time) { c.mu.Lock(); defer c.mu.Unlock(); c.heard = when }
		presses := keypress.New(func(string) {})
		defer presses.End()
		press := func() (*keypress.Press, <-chan error) {
			p, ended := presses.At("UP", time.Now()), make(chan error, 1)
			go func() { defer p.Done(); ended <- c.Answers(p.In(t.Context())) }()
			return p, ended
		}

		gate.Hold(simkit.Both)
		heard(time.Now().Add(time.Hour)) // just now, however slow this computer is
		if _, ended := press(); <-ended != nil {
			t.Errorf("Fire OS %d: a press waited just after the TV said something", version)
		}
		heard(time.Time{}) // long ago
		if err := c.Answers(t.Context()); err != nil {
			t.Errorf("Fire OS %d, for what isn't a press: %v", version, err)
		}
		_, one := press()
		_, two := press()
		for _, ended := range []<-chan error{one, two} {
			if err := <-ended; !errors.Is(err, keypress.ErrLate) {
				t.Errorf("Fire OS %d, while it's frozen: %v", version, err)
			}
		}
		p, ended := press()
		gate.Release()
		if err := <-ended; err != nil && !p.Late() { // (a slow computer's is late)
			t.Errorf("Fire OS %d, once it goes on: %v", version, err)
		}
		if _, err := c.Ask(t.Context(), "echo fine"); err != nil {
			t.Fatal(err)
		}
		if s := tv.State(); len(s.Lines) != 2 || s.Lines[0] != empty || len(s.Unknown) > 0 {
			t.Errorf("Fire OS %d was asked %q (and doesn't know %q), want one empty command and the echo", version, s.Lines, s.Unknown)
		}

		gate.Hold(simkit.Both)
		heard(time.Time{})
		p, ended = press()
		gate.Drop()
		if err := <-ended; !errors.Is(err, ErrClosed) && !p.Late() {
			t.Errorf("Fire OS %d, when the connection ends: %v", version, err)
		}
		<-c.Done()
		if _, ended := press(); !errors.Is(<-ended, ErrClosed) {
			t.Errorf("Fire OS %d: a press waited after the connection's end", version)
		}
	}
}

// While one stream is answering the TV, a press on another can run out of time
// between its first check and its turn to write.
func TestAKeyThatWaitedForAWrite(t *testing.T) {
	tv := start(t, map[string]any{"prompt": firetv.Allowed})
	c := connected(t, tv)
	t.Setenv("RIMOKON_TEST_KEY_WAIT", "1")
	presses := keypress.New(func(string) {})
	defer presses.End()
	press := presses.At("up", time.Now())
	defer press.Done()

	c.writing.Lock()
	done := make(chan error, 1)
	go func() {
		_, err := c.Shell(press.In(t.Context()), "input keyevent 19")
		done <- err
	}()
	time.Sleep(keypress.Longest() + 50*time.Millisecond)
	c.writing.Unlock()
	if err := <-done; !errors.Is(err, keypress.ErrLate) || !press.Late() {
		t.Errorf("after waiting for the write: %v, late: %t", err, press.Late())
	}
	if len(tv.State().Keys) != 0 {
		t.Error("the TV took the late key")
	}
}

func TestACommandThatCantBeSent(t *testing.T) {
	c := connected(t, start(t, nil))
	for _, line := range []string{"echo a\x00b", "echo " + strings.Repeat("x", 4096)} {
		if _, err := c.Shell(t.Context(), line); !errors.Is(err, ErrTooMuch) || strings.Contains(err.Error(), "xxx") {
			t.Errorf("%d bytes: %v", len(line), err)
		}
	}
	if got, err := c.Shell(t.Context(), "echo fine"); err != nil || string(got.Out) != "fine\n" {
		t.Errorf("after them: %q, %v", got.Out, err)
	}
}

func TestGreet(t *testing.T) {
	for _, c := range []struct {
		name string
		as   map[string]any
		want Greeting
		err  error
	}{
		{"a Fire TV", nil, Greeting{}, nil},
		{"one that lets anybody in", map[string]any{"no_prompt": true}, Greeting{Model: "AFTSSS"}, nil},
		{"wireless debugging", map[string]any{"tls": true}, Greeting{Wireless: true}, nil},
		{"debugging is off", map[string]any{"debugging": false}, Greeting{}, ErrOff},
	} {
		tv := start(t, c.as)
		if got, err := Greet(t.Context(), tv.Addr(), 20*time.Second); got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s: %+v, %v", c.name, got, err)
		}
		if got := tv.State().Prompts; got != 0 {
			t.Errorf("%s asked %d times", c.name, got)
		}
	}
}

// fake is something else on the port, or a TV that does what the simulator never does.
func fake(t *testing.T, serve func(net.Conn)) (addr string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	t.Cleanup(func() { l.Close(); wg.Wait() })
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() { defer wg.Done(); defer c.Close(); serve(c) }()
		}
	}()
	return l.Addr().String()
}

// says sends its bytes once it has the computer's first message, and then waits for the computer to leave.
func says(b []byte) func(net.Conn) {
	return func(c net.Conn) {
		readMessage(c)
		c.Write(b)
		io.Copy(io.Discard, c)
	}
}

func TestWhatIsNoTV(t *testing.T) {
	broken := message{cnxn, version, maxData, []byte("device::")}.bytes()
	broken[20] ^= 1
	huge := message{cnxn, version, maxData, nil}.bytes()
	huge[14] = 0xff
	token := func(n int) []byte { return message{auth, authToken, 0, make([]byte, n)}.bytes() }
	for name, c := range map[string]struct {
		serve func(net.Conn)
		err   error
	}{
		"a web server":              {says([]byte("HTTP/1.1 400 Bad Request\r\nConnection: close\r\n\r\n")), ErrNotADB},
		"something that says hello": {says([]byte("hi\n")), ErrSilent},
		"something that leaves":     {func(c net.Conn) { readMessage(c) }, ErrClosed},
		"half a message":            {func(c net.Conn) { readMessage(c); c.Write(token(20)[:10]) }, ErrNotADB},
		"half its data":             {func(c net.Conn) { readMessage(c); c.Write(token(20)[:30]) }, ErrClosed},
		"silence":                   {says(nil), ErrSilent},
		"a header that's wrong":     {says(broken), ErrNotADB},
		"a length that's too much":  {says(huge), ErrNotADB},
		"a token that's none":       {says(token(3)), ErrNotADB},
		"another message":           {says(message{okay, 1, 1, nil}.bytes()), ErrNotADB},
		"a key of its own":          {says(message{auth, authPublicKey, 0, make([]byte, 20)}.bytes()), ErrNotADB},
		"tokens without end": {func(c net.Conn) {
			for {
				if _, err := readMessage(c); err != nil {
					return
				}
				c.Write(token(20))
			}
		}, ErrNotADB},
	} {
		t.Run(name, func(t *testing.T) {
			o := asking(ours())
			if c.err == ErrSilent {
				o.Timeout = 100 * time.Millisecond
			}
			if _, err := Dial(t.Context(), fake(t, c.serve), o); !errors.Is(err, c.err) {
				t.Errorf("%v, want %v", err, c.err)
			}
		})
	}
}

// A TV that mixes up its messages ends its connection or has them ignored. It never mixes up two commands.
func TestStrayMessages(t *testing.T) {
	addr := fake(t, func(c net.Conn) {
		readMessage(c)
		c.Write(message{cnxn, version, oldMaxData, []byte("device::features=shell_v2")}.bytes())
		m, err := readMessage(c)
		if err != nil {
			return
		}
		for _, stray := range []message{
			{okay, 9, m.a + 1, nil}, {wrte, 9, m.a + 1, []byte("for nobody")}, {clse, 9, m.a + 1, nil}, // another stream's
			{cnxn, version, oldMaxData, nil}, // out of turn
			{okay, 1, m.a, nil},
			{wrte, 1, m.a, []byte("\x01\x03\x00\x00\x00yes\x03\x01\x00\x00\x00\x00")},
			{clse, 1, m.a, nil},
			{wrte, 1, m.a, []byte("too late")},
		} {
			c.Write(stray.bytes())
		}
		io.Copy(io.Discard, c)
	})
	c, err := Dial(t.Context(), addr, patient(ours()))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got, err := c.Shell(t.Context(), "echo yes"); err != nil || string(got.Out) != "yes" || got.Code != 0 {
		t.Errorf("%q, %d, %v", got.Out, got.Code, err)
	}
}

func TestReadFrames(t *testing.T) {
	status := "\x03\x01\x00\x00\x00\x05"
	for in, want := range map[string]Reply{
		status: {Code: 5},
		"\x01\x02\x00\x00\x00hi\x02\x02\x00\x00\x00no\x01\x01\x00\x00\x00!" + status: {Out: []byte("hi!"), Err: []byte("no"), Code: 5},
		"\x07\x02\x00\x00\x00??" + status:                                            {Code: 5}, // one that nobody knows
	} {
		if got, err := readFrames([]byte(in)); err != nil || !bytes.Equal(got.Out, want.Out) || !bytes.Equal(got.Err, want.Err) || got.Code != want.Code {
			t.Errorf("%q: %+v, %v", in, got, err)
		}
	}
	for _, cut := range []string{"", "\x01", "\x01\x02\x00\x00\x00hi", "\x01\x09\x00\x00\x00hi", "\x01\xff\xff\xff\xffhi", "\x03\x00\x00\x00\x00", status[:5]} {
		if got, err := readFrames([]byte(cut)); !errors.Is(err, ErrCut) || got.Out != nil {
			t.Errorf("%q: %+v, %v", cut, got, err)
		}
	}
}

func TestReadMarked(t *testing.T) {
	for in, want := range map[string]Reply{
		"one\r\ntwo\r\n~rimokon 0\r\n": {Out: []byte("one\ntwo\n")},
		"no end of line~rimokon 12\n":  {Out: []byte("no end of line"), Code: 12},
		"~rimokon 0\n":                 {},
		"~rimokon 3\n~rimokon 4\r\n":   {Out: []byte("~rimokon 3\n"), Code: 4},
	} {
		if got, err := readMarked([]byte(in)); err != nil || !bytes.Equal(got.Out, want.Out) || got.Code != want.Code {
			t.Errorf("%q: %+v, %v", in, got, err)
		}
	}
	for _, cut := range []string{"", "one\r\n", "one\r\n~rimokon ", "one\r\n~rimokon 1", "~rimokon x\n"} {
		if got, err := readMarked([]byte(cut)); !errors.Is(err, ErrCut) || got.Out != nil {
			t.Errorf("%q: %+v, %v", cut, got, err)
		}
	}
}

func TestReadBanner(t *testing.T) {
	for in, want := range map[string]struct {
		model string
		v2    bool
	}{
		"device::ro.product.name=mantis;ro.product.model=AFTMM;ro.product.device=mantis;features=cmd,stat_v2,shell_v2\x00": {"AFTMM", true},
		"device::ro.product.name=sloane;ro.product.model=AFTS;ro.product.device=sloane;\x00":                               {"AFTS", false},
		"device::features=shell_v2x": {},
		"device":                     {},
		"":                           {},
	} {
		if model, v2 := readBanner([]byte(in)); model != want.model || v2 != want.v2 {
			t.Errorf("%q: %q, %v", in, model, v2)
		}
	}
}

// What the TV shows while it asks, as Android works it out: two different keys never look the same.
func TestFingerprint(t *testing.T) {
	a, b := ours().Fingerprint(), another().Fingerprint()
	if parts := strings.Split(a, ":"); len(parts) != 16 || a == b || slices.ContainsFunc(parts, func(p string) bool { return len(p) != 2 }) {
		t.Errorf("%s, %s", a, b)
	}
}
