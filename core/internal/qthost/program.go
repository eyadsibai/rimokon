package qthost

import (
	"errors"
	"io"
	"os/exec"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

// program is one that the window has running.
type program struct {
	cmd   *exec.Cmd
	input *input
	ended chan struct{}
}

// lastWords is how long what a program wrote may take to come once it has ended: something it left running can hold its
// output open.
const lastWords = 500 * time.Millisecond

// patience is how long a program has to end by itself when it's asked to, before it's made to. One that reads is asked by
// the end of its input first, and has lastInput for that.
const patience, lastInput = 2 * time.Second, 300 * time.Millisecond

// start runs a program. say gets what it writes, in order, and once start has returned; over how it ended.
func start(cmd *exec.Cmd, writes bool, say func(stream, text string), over func(code int, killed bool)) (*program, error) {
	p := &program{cmd: cmd, ended: make(chan struct{})}
	if writes {
		in, err := cmd.StdinPipe()
		if err != nil {
			return nil, err
		}
		p.input = newInput(in)
	}
	out, errs := &outlet{say: say, stream: "out"}, &outlet{say: say, stream: "err"}
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = out, errs, lastWords
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	if p.input != nil {
		go p.input.write()
	}
	go func() {
		defer close(p.ended)
		cmd.Wait()
		if p.input != nil {
			p.input.close()
		}
		out.flush()
		errs.flush()
		if status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			over(int(status.Signal()), true)
			return
		}
		over(cmd.ProcessState.ExitCode(), false)
	}()
	return p, nil
}

// stop asks the program to end.
func (p *program) stop() { _ = p.cmd.Process.Signal(syscall.SIGTERM) } // one that has ended already needs nothing

// end is for a program that nobody hears any more. It makes it end, once it has had its time.
func (p *program) end() {
	if p.input != nil {
		p.input.close()
		if p.hasEnded(lastInput) {
			return
		}
	}
	p.stop()
	if !p.hasEnded(patience) {
		_ = p.cmd.Process.Kill() // as in stop
		<-p.ended
	}
}

func (p *program) hasEnded(within time.Duration) bool {
	select {
	case <-p.ended:
		return true
	case <-time.After(within):
		return false
	}
}

// outlet passes on what a program writes, without splitting a character.
type outlet struct {
	say    func(stream, text string)
	stream string
	held   []byte
}

func (o *outlet) Write(p []byte) (int, error) {
	text := append(o.held, p...)
	whole := len(text)
	for i := 1; i <= min(utf8.UTFMax, len(text)); i++ {
		if last := text[len(text)-i:]; utf8.RuneStart(last[0]) {
			if !utf8.FullRune(last) {
				whole -= i
			}
			break
		}
	}
	if whole > 0 {
		o.say(o.stream, string(text[:whole]))
	}
	o.held = append([]byte(nil), text[whole:]...)
	return len(p), nil
}

func (o *outlet) flush() {
	if len(o.held) > 0 {
		o.say(o.stream, string(o.held))
	}
}

// input is what a program has still to read. Giving it more never waits: a program that reads nothing holds up nobody
// else.
type input struct {
	to     io.WriteCloser
	mu     sync.Mutex
	more   *sync.Cond
	texts  []string
	size   int
	closed bool
}

// maxInput is how much waits for a program that doesn't read.
const maxInput = 8 << 20

var errFull = errors.New("the program reads nothing")

func newInput(to io.WriteCloser) *input {
	in := &input{to: to}
	in.more = sync.NewCond(&in.mu)
	return in
}

func (in *input) add(text string) error {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.closed {
		return nil
	}
	if in.size+len(text) > maxInput {
		return errFull
	}
	in.texts, in.size = append(in.texts, text), in.size+len(text)
	in.more.Signal()
	return nil
}

// close ends it after what's in it.
func (in *input) close() {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.closed = true
	in.more.Signal()
}

func (in *input) write() {
	defer in.to.Close()
	for {
		in.mu.Lock()
		for len(in.texts) == 0 && !in.closed {
			in.more.Wait()
		}
		if len(in.texts) == 0 {
			in.mu.Unlock()
			return
		}
		text := in.texts[0]
		in.texts = in.texts[1:]
		in.mu.Unlock()
		if _, err := io.WriteString(in.to, text); err != nil {
			return // it has ended, or reads no more
		}
		in.mu.Lock()
		in.size -= len(text)
		in.mu.Unlock()
	}
}
