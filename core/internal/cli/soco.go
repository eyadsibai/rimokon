package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// inForeground is foreground (a var for tests).
var inForeground = foreground

// soco is rimokon sonos <command> for a command that isn't Rimokon's own: soco-cli's sonos, when
// it's installed, for the Sonos at host. Its stdin is rimokon's, and its exit code becomes
// rimokon's, unless a signal stopped rimokon: then rimokon waits for soco-cli to end and ends by that
// signal (Main), whatever soco-cli made of it (its own Ctrl-C exits 0), so that a script or
// a loop running rimokon stops too. Its output and errors come through as it writes them, without control characters:
// they carry what the speaker says, which mustn't reach the terminal as escapes.
func (b *rimokon) soco(host string, args []string) int {
	path, err := exec.LookPath("sonos")
	if err != nil {
		return b.die(fmt.Sprintf("rimokon sonos knows volume, relative_volume, mute, playback, state, play, pause, stop and track; for '%s', install soco-cli", args[0]))
	}
	cmd := exec.Command(path, append([]string{host}, args...)...)
	cmd.Args[0] = "sonos"
	// Unbuffered, so a command that keeps printing (track_follow) shows each line as it comes
	cmd.Env = append(os.Environ(), "PYTHONUNBUFFERED=1")
	out, errs := &withoutControls{w: b.stdout}, &withoutControls{w: b.stderr}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, out, errs
	// What it says is the speaker's: never in the log
	b.logErr = "soco-cli's sonos failed (its message is on stderr)"
	sig, started, err := runStoppable(cmd)
	out.flush()
	errs.flush()
	if sig != 0 {
		return b.stoppedBy(sig)
	}
	if !started {
		why := err.Error()
		if s, ok := textfmt.OSError(err); ok {
			why = s
		}
		b.logErr = ""
		return b.die("can't run soco-cli's sonos: " + why)
	}
	if err == nil {
		b.logErr = ""
	}
	return codeOf(err)
}

// runStoppable starts cmd and waits for its end. A TERM or a HUP for rimokon goes on to it, and a
// SIGINT too, but for a Ctrl-C at the terminal, which reached it already: twice would cut its
// own clean-up short. (A SIGINT for rimokon alone looks the same, so it waits for its end.) sig is
// the first signal rimokon got, 0 for none; started is false when cmd couldn't start (err why).
func runStoppable(cmd *exec.Cmd) (sig syscall.Signal, started bool, err error) {
	sigs := make(chan os.Signal, 4)
	notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	// caught is every signal rimokon got that hasn't been read yet, once there will be no more
	caught := func() {
		signal.Stop(sigs)
		close(sigs)
	}
	if err := cmd.Start(); err != nil {
		caught()
		sig, _ := (<-sigs).(syscall.Signal)
		return sig, false, err
	}
	first := make(chan os.Signal, 1) // the signal that stopped rimokon; nil when none did
	go func() {
		var sig os.Signal
		for s := range sigs {
			if sig == nil {
				sig = s
			}
			if s != os.Interrupt || !inForeground() {
				cmd.Process.Signal(s)
			}
		}
		first <- sig
	}()
	err = cmd.Wait()
	caught()
	sig, _ = (<-first).(syscall.Signal)
	return sig, true, err
}

// notify is signal.Notify for those of sigs that aren't ignored: one ignored since rimokon
// started (nohup's SIGHUP, the SIGINT of a script's background command) stays ignored, for
// rimokon and what it runs, where Notify would have turned it on again.
func notify(ch chan<- os.Signal, sigs ...os.Signal) {
	for _, sig := range sigs {
		if !signal.Ignored(sig) {
			signal.Notify(ch, sig)
		}
	}
}

// stoppedBy says rimokon is to end by sig, once its log line is written (Main): the exit code
// that line has.
func (b *rimokon) stoppedBy(sig syscall.Signal) int {
	b.endBy, b.logErr = sig, "stopped by a signal"
	return 128 + int(sig)
}

// endBySignal ends this process by sig, as if it had never caught it: whoever runs it sees
// that, which an exit code of 130 doesn't say.
func endBySignal(sig syscall.Signal) {
	signal.Reset(sig)
	syscall.Kill(os.Getpid(), sig)
	time.Sleep(time.Second)
}

// withoutControls writes to w without the control characters but tab and newline. It goes by
// characters, not bytes: one that a Write cuts waits for the next (or flush), and a byte that's
// no part of one becomes U+FFFD, so nothing taken out can leave a control behind.
type withoutControls struct {
	w   io.Writer
	cut []byte // the start of a character whose end hasn't been written yet
}

func (f *withoutControls) Write(p []byte) (int, error) {
	in := append(f.cut, p...)
	var kept []byte
	for len(in) > 0 && utf8.FullRune(in) {
		r, size := utf8.DecodeRune(in)
		in = in[size:]
		if r == '\t' || r == '\n' || !unicode.IsControl(r) {
			kept = utf8.AppendRune(kept, r)
		}
	}
	f.cut = bytes.Clone(in)
	if len(kept) == 0 {
		return len(p), nil
	}
	if _, err := f.w.Write(kept); err != nil {
		return 0, err
	}
	return len(p), nil
}

// flush is for the end: a character still cut is none.
func (f *withoutControls) flush() error {
	if len(f.cut) == 0 {
		return nil
	}
	_, err := io.WriteString(f.w, strings.Repeat(string(utf8.RuneError), len(f.cut)))
	f.cut = nil
	return err
}

// foreground says whether this process is in the foreground of its terminal, so that a
// Ctrl-C there reaches it and the programs it runs alike.
func foreground() bool {
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return false
	}
	defer tty.Close()
	var pgrp int32
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, tty.Fd(), syscall.TIOCGPGRP, uintptr(unsafe.Pointer(&pgrp)))
	return errno == 0 && int(pgrp) == syscall.Getpgrp()
}
