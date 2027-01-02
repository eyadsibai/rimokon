// Package microphone records what's said to this computer, for a TV that listens (device.Talker). It uses pw-record
// (PipeWire), or else arecord (ALSA).
//
// The sound is in memory, and on its way to the TV, and nowhere else: it's never in a file, a log or an error.
package microphone

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

var (
	tap        = 400 * time.Millisecond // a key that's let go of within this was only tapped
	lastWords  = 250 * time.Millisecond // it goes on for this long once the person is done: their last word is still on its way
	firstSound = 5 * time.Second        // for the first sound: a Bluetooth headset takes a few seconds to switch over
	longest    = 30 * time.Second       // nobody says that much at once: a key may be stuck
	endWait    = time.Second            // for a recorder to end, once it's asked to
)

const helpWait = 3 * time.Second // for pw-record to say what it can

var (
	// ErrTap is a recording that was over before anything could be said.
	ErrTap = errors.New("nothing was said")

	errNoSound = errors.New("no sound came from the microphone. Is one connected?")
	errSilent  = errors.New("only silence came from the microphone. Is it muted?")
)

// Talk has talker's TV listen to what's said to this computer until done is closed, or for half a minute. listening is
// called once the TV listens: what was said since Talk began isn't lost.
func Talk(ctx context.Context, talker device.Talker, done <-chan struct{}, listening func()) error {
	r, err := Record()
	if err != nil {
		nothing := make(chan []byte)
		close(nothing)
		// A recorder wouldn't help with a TV that can't listen, so that comes first
		if cant := talker.Talk(ctx, nothing, func() {}); errors.Is(cant, device.ErrUnsupported) {
			return cant
		}
		return err
	}
	defer r.Stop()
	go func() {
		select {
		case <-done:
			r.Finish()
		case <-r.over:
		}
	}()
	if err := talker.Talk(ctx, r.Sound(), listening); err != nil {
		return err
	}
	r.Stop() // the TV may have heard enough
	return r.Err()
}

// Recording is what's being said.
type Recording struct {
	began time.Time
	sound chan []byte

	done, unwanted chan struct{} // closed by Finish and by Stop
	finish, stop   sync.Once
	over           chan struct{} // closed once the recorder is gone
	err            error         // why it's over (Err)
}

// recorders are those there are here, by their paths.
func recorders() (found []string) {
	for _, name := range []string{"pw-record", "arecord"} {
		if path, err := exec.LookPath(name); err == nil {
			found = append(found, path)
		}
	}
	return found
}

// Here says whether it can be recorded here, or could be once a recorder is installed.
func Here() bool { return runtime.GOOS != "darwin" || recorders() != nil }

// Record starts to record, with the first recorder there is that works.
func Record() (*Recording, error) {
	found := recorders()
	if found == nil {
		return nil, missing(runtime.GOOS)
	}
	r := &Recording{began: time.Now(), sound: make(chan []byte), done: make(chan struct{}), unwanted: make(chan struct{}), over: make(chan struct{})}
	go r.run(found)
	return r, nil
}

// missing says what to install. A Mac has neither recorder, and there's none to install there.
func missing(goos string) error {
	if goos == "darwin" {
		return errors.New("recording what you say needs pw-record or arecord, which a Mac doesn't have. It works on Linux")
	}
	return errors.New("recording what you say needs pw-record (PipeWire) or arecord (ALSA). Install one: " + installhint.Recorder.Hint())
}

// Sound is what's recorded, as it comes: 16-bit samples, the low byte first, of one channel, device.VoiceRate a second.
// It's closed after the last of it. None of it is lost while nobody takes it.
func (r *Recording) Sound() <-chan []byte { return r.sound }

// Finish is the person being done. What they said last still comes.
func (r *Recording) Finish() { r.finish.Do(func() { close(r.done) }) }

// Stop ends it at once, and returns when the recorder is gone.
func (r *Recording) Stop() {
	r.stop.Do(func() { close(r.unwanted) })
	<-r.over
}

// Err is why it's over, once Sound is closed: nil when the person was done, or nobody wanted it any more.
func (r *Recording) Err() error { return r.err }

func (r *Recording) run(found []string) {
	defer close(r.over)
	defer close(r.sound)
	for _, path := range found {
		var next bool
		if next, r.err = r.record(path); !next {
			return
		}
	}
	if len(found) == 1 && filepath.Base(found[0]) == "pw-record" {
		r.err = fmt.Errorf("%w. arecord (ALSA) may do it: %s", r.err, installhint.Recorder.Hint())
	}
}

// record uses one recorder until it's over. next is whether another one may do better.
func (r *Recording) record(path string) (next bool, err error) {
	name := filepath.Base(path)
	args, err := arguments(path)
	if err != nil {
		return true, err
	}
	var says bytes.Buffer
	cmd := exec.Command(path, args...) // (in Rimokon's process group: a Ctrl-Z stops it too)
	cmd.SysProcAttr = endsWithParent
	cmd.Stderr, cmd.WaitDelay = &says, endWait
	out, err := cmd.StdoutPipe()
	if err != nil {
		return true, fmt.Errorf("%s: %w", name, err)
	}
	if err := cmd.Start(); err != nil {
		return true, fmt.Errorf("%s: %w", name, err)
	}
	send := func(s syscall.Signal) { cmd.Process.Signal(s) } // (it may be gone already)
	var (
		pieces  = pieces(out) // nil once it has ended
		waiting []byte        // recorded, and not taken yet
		total   int
		loud    bool // there was more than silence
		asked   bool // it was asked to end
		early   bool // it ended by itself: what was said last is lost

		held   = time.After(time.Until(r.began.Add(tap))) // nil once it's more than a tap
		done   = r.done                                   // nil once the person is done
		last   <-chan time.Time                           // when their last word has come
		first  = time.After(firstSound)
		long   = time.After(longest)
		killed <-chan time.Time // when it has had its time to end
	)
	end := func() {
		if !asked {
			asked, killed = true, time.After(endWait)
			send(syscall.SIGTERM)
		}
	}
	abandon := func() {
		send(syscall.SIGKILL)
		out.Close()
		if pieces != nil {
			for range pieces {
			}
		}
		cmd.Wait()
	}
	for pieces != nil || len(waiting) > 0 {
		var to chan<- []byte
		if held == nil && len(waiting) > 0 {
			to = r.sound
		}
		select {
		case to <- waiting:
			waiting = nil
		case piece, more := <-pieces:
			if !more {
				early = !asked
				pieces, last, first, long, killed = nil, nil, nil, nil, nil
			}
			waiting, total, loud = append(waiting, piece...), total+len(piece), loud || !silence(piece)
		case <-held:
			held = nil
			select {
			case <-done: // it's up again already, as the recorder was slow to begin
				abandon()
				return false, ErrTap
			default:
			}
		case <-done:
			if held != nil {
				abandon()
				return false, ErrTap
			}
			done, last = nil, time.After(lastWords)
		case <-last:
			end()
		case <-long:
			end()
		case <-first:
			if total == 0 {
				abandon()
				return false, errNoSound
			}
		case <-killed:
			send(syscall.SIGKILL)
		case <-r.unwanted:
			abandon()
			return false, nil
		}
	}
	err = cmd.Wait()
	switch {
	case early && total == 0:
		return done != nil, failed(name, says.Bytes(), err)
	case early:
		return false, fmt.Errorf("the recording ended early: %w", failed(name, says.Bytes(), err))
	case total == 0:
		return false, errNoSound
	case !loud && total >= 2*device.VoiceRate:
		return false, errSilent
	}
	return false, nil
}

// arguments have the recorder at path write plain samples to its stdout, and nothing to a file.
func arguments(path string) ([]string, error) {
	rate := strconv.Itoa(device.VoiceRate)
	if filepath.Base(path) == "arecord" {
		return []string{"-q", "-t", "raw", "-f", "S16_LE", "-r", rate, "-c", "1"}, nil
	}
	// What - is differs by pw-record's version: plain samples before 1.4, where --raw came, and a file with a header from
	// then on. Before 0.3.56 it isn't taken at all.
	ctx, cancel := context.WithTimeout(context.Background(), helpWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--help")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	help, err := cmd.CombinedOutput()
	args := []string{"--rate", rate, "--channels", "1", "--format", "s16"}
	switch {
	case err != nil:
		return nil, failed("pw-record", help, err)
	case !bytes.Contains(help, []byte("|-]")):
		return nil, errors.New("this pw-record is too old, as it can only record to a file")
	case bytes.Contains(help, []byte("--raw")):
		args = append(args, "--raw")
	}
	return append(args, "-"), nil
}

// pieces has what comes from out, until it ends.
func pieces(out io.Reader) <-chan []byte {
	c := make(chan []byte)
	go func() {
		defer close(c)
		for {
			b := make([]byte, 4096)
			n, err := out.Read(b)
			if n > 0 {
				c <- b[:n]
			}
			if err != nil {
				return
			}
		}
	}()
	return c
}

func silence(b []byte) bool { return len(bytes.Trim(b, "\x00")) == 0 }

// failed is a recorder that ended by itself, in its own last words.
func failed(name string, says []byte, err error) error {
	why := ""
	for line := range strings.SplitSeq(string(says), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			why = strings.TrimPrefix(textfmt.Printable(line), name+": ")
		}
	}
	if why == "" && err != nil {
		why = err.Error()
	}
	if why == "" {
		why = "it recorded nothing"
	}
	return fmt.Errorf("%s failed: %s", name, why)
}
