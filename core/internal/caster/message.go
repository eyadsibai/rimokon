package caster

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/shared/runtime"
)

// ErrMessageUnreachable means the connection failed before the receiver
// could have seen a load. Never return it for a lost reply to the load.
var ErrMessageUnreachable = errors.New("couldn't connect to the TV's media player")

// ErrMessageStandby is a TV that's off, as the Cast device it's reached through
// says. Launching an app there, or loading a video, turns the TV on.
var ErrMessageStandby = errors.New("the TV is in standby")

// MessageTarget is one selected receiver, for a message or for the screen check's
// patterns. The previous app can only be restored if Remember can verify the
// foreground again before returning.
type MessageTarget struct {
	Name, Host string
	Cast, LG   bool
	Remember   func(context.Context) ScreenForeground
	// Check asks the TV itself, where it can be asked, whether it's on and may
	// have a message. It never wakes it (nil: it isn't asked).
	Check func(context.Context) error
}

// check is an error for a TV that's off or can't be reached, or that mustn't have
// a message. A Cast device is asked too, whatever kind of TV has it: it may be all
// that says so, as for an Android TV that isn't paired.
func (t MessageTarget) check(ctx context.Context) error {
	if t.Check != nil {
		if err := t.Check(ctx); err != nil {
			return err
		}
	}
	if !t.Cast {
		return nil
	}
	receiver, err := device.GoogleCast()
	if err != nil {
		return err
	}
	off, err := receiver.InStandby(ctx, t.Host)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		return ErrMessageUnreachable
	case off:
		return ErrMessageStandby
	}
	return nil
}

// isOff is an error if the TV, or its picture, is known to be off by now. r is what
// has the message.
func (t MessageTarget) isOff(ctx context.Context, r screenCheckReceiver) error {
	if r.standby != nil {
		if off, err := r.standby(ctx); err == nil && off {
			return ErrMessageStandby
		}
	}
	if t.Check != nil {
		if err := t.Check(ctx); errors.Is(err, device.ErrOff) {
			return err
		}
	}
	return nil
}

func messageSocket(dir, name string) string {
	sum := sha256.Sum256([]byte(name))
	return filepath.Join(dir, fmt.Sprintf("m-%x", sum[:8]))
}

// messageCleanUp is the most that taking a message off may take, on a TV that doesn't answer.
const messageCleanUp = 20 * time.Second

// leftOver is what a message that has ended may have left on its TV, as the one that showed it says.
type leftOver string

func (l leftOver) Error() string { return string(l) }

// ClearMessage ends the message on this TV, and waits until it has ended: with
// a leftOver it has too. It never connects to a receiver or addresses a process
// by PID: only a foreground message on this TV listens on this private socket.
func ClearMessage(ctx context.Context, name string) error {
	dir, err := runtime.Find("cast")
	if err != nil || dir == "" {
		return err
	}
	conn, err := net.DialTimeout("unix", messageSocket(dir, name), time.Second)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
		return nil
	}
	if err != nil {
		return errors.New("couldn't reach the local message")
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(messageCleanUp + 5*time.Second))
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	// The caster may need the same port for the next film. Wait for
	// the old server to close before letting that load go ahead.
	left, err := io.ReadAll(conn)
	if errors.Is(ctx.Err(), context.Canceled) {
		return ctx.Err()
	}
	if err != nil {
		return errors.New("couldn't confirm that the message ended; try again in a few seconds")
	}
	if len(left) > 0 {
		return leftOver(left)
	}
	return nil
}

// listenForClear has ClearMessage end ctx. Whoever calls end says what's left on the TV, if anything: each that
// cleared the message is told so too.
func listenForClear(ctx context.Context, dir, name string) (_ context.Context, end func(left error), _ error) {
	path, lock := messageSocket(dir, name), filepath.Join(dir, "show.lock")
	unlock, err := runtime.Lock(lock, 0)
	if err != nil {
		if on, _ := os.ReadFile(lock); len(on) > 0 {
			return nil, nil, fmt.Errorf("a message is already on the %s TV. To end it: rimokon -t %[1]s message --clear", on)
		}
		return nil, nil, errors.New("a message is already being shown. Try again when it has ended")
	}
	os.WriteFile(lock, []byte(name), 0o600) // for who is refused meanwhile: without it, that isn't told which TV
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSocket != 0 {
		os.Remove(path)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		unlock()
		return nil, nil, errors.New("couldn't listen for rimokon message --clear")
	}
	ctx, cancel := context.WithCancel(ctx)
	ended, told := make(chan error, 1), make(chan struct{})
	go func() {
		defer close(told)
		var clearing []net.Conn
		for c, err := l.Accept(); err == nil; c, err = l.Accept() {
			cancel()
			clearing = append(clearing, c)
		}
		left := <-ended
		for _, c := range clearing {
			if left != nil {
				io.WriteString(c, left.Error())
			}
			c.Close()
		}
	}()
	var once sync.Once
	return ctx, func(left error) {
		once.Do(func() { l.Close(); cancel(); ended <- left; <-told; unlock() })
	}, nil
}

// notOn is why the message isn't on the TV: somebody else's video came instead, or what else is known.
func notOn(err error, why string) error {
	if errors.Is(err, errScreenSuperseded) {
		why = "another video came on before the message appeared"
	}
	return errors.New(why)
}

// ShowMessage borrows the pattern receiver and the caster's restricted file
// server. Rendering finishes before a playing movie is paused. The temporary
// URL and listener both go away before the film can reclaim its port. A TV
// that's off stays off: it's asked before the rendering, after it, and before
// what was on comes back.
func ShowMessage(ctx context.Context, t MessageTarget, over bool, duration time.Duration, out io.Writer, render func(context.Context, string) (string, error)) (err error) {
	if err := notServed(ctx, t.Host); err != nil {
		return err
	}
	dir, err := runtime.Dir("cast")
	if err != nil {
		return err
	}
	show, end, err := listenForClear(ctx, dir, t.Name)
	if err != nil {
		return err
	}
	var left error
	defer func() { end(left) }()
	defer func() {
		if ctx.Err() == nil && errors.Is(err, context.Canceled) {
			err = nil
		}
	}()
	hold, unlock, err := reserveMessage(dir, t, over)
	if err != nil {
		return err
	}
	defer unlock()
	scratch, err := os.MkdirTemp(dir, "message-")
	if err != nil {
		return errors.New("couldn't prepare a private message directory")
	}
	defer func() {
		if os.RemoveAll(scratch) != nil {
			err = errors.Join(err, errors.New("couldn't remove the temporary message"))
		}
	}()
	if err := t.check(show); err != nil {
		return err
	}
	file, err := render(show, scratch)
	if err != nil {
		return err
	}
	// Someone may have turned the TV off while FFmpeg was busy.
	if err := t.check(show); err != nil {
		return err
	}
	port, err := port()
	if err != nil {
		return err
	}
	facing, err := dlna.Facing(show, t.Host)
	if err != nil {
		if show.Err() != nil {
			return show.Err()
		}
		return ErrMessageUnreachable
	}
	addrs := dlna.Addresses(show, t.Host)
	// The app to bring back is the one on screen just before the load.
	// It may have changed while FFmpeg was rendering.
	foreground := t.Remember(show)
	if show.Err() != nil {
		return show.Err()
	}
	if err := hold.begin(); err != nil {
		return err
	}
	resume, off := true, false
	defer func() {
		end(left)
		if e := hold.finish(resume, off); e != nil && !errors.Is(err, ErrMessageStandby) && !errors.Is(err, device.ErrOff) {
			err = e
		}
	}()
	server := &Server{Port: port}
	base, release, err := server.openFor("", t.Host, facing, addrs)
	if err != nil {
		return err
	}
	defer release()
	connect, stop := context.WithTimeout(show, 10*time.Second)
	r, err := checkReceiver(connect, t.Host, t.Cast, server.port(), t.Check)
	if err == nil {
		defer r.close()
		if r.standby != nil { // once more, on the connection that the load goes out on
			off, err = r.standby(connect)
		}
	}
	stop()
	switch {
	case show.Err() != nil:
		return show.Err()
	case err != nil:
		return ErrMessageUnreachable
	case off:
		return ErrMessageStandby
	}
	sent := &Sent{File: file, Cast: t.Cast}
	server.Send(sent)
	defer sent.Back()
	if show.Err() != nil {
		return show.Err()
	}
	apps := patternApps{loading: true, ids: []string{foreground.App}}
	if hold.film {
		foreground.Restore = nil
	}
	never := false // the TV hasn't had the message: it refused it, or the command was ended first
	shown := false
	fails := func(why error) { err, left = why, why }
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(show), messageCleanUp)
		defer cancel()
		// Turned off meanwhile: the app from before would turn it on again, and so would the film.
		if is := t.isOff(cleanup, r); is != nil {
			off, foreground = true, ScreenForeground{}
			if !shown && show.Err() == nil {
				err = is // rather than that it didn't start
			}
		}
		own, restore, check := confirmScreen(cleanup, r, foreground, apps)
		// Nothing to clear. The film's return looks by itself for a video that somebody else has started.
		if !own && (never || off && errors.Is(check, errScreenUncertain)) {
			return
		}
		if !own || check != nil {
			resume = false
			if errors.Is(check, errScreenUncertain) {
				fails(hold.unsure())
			} else if check != nil && !errors.Is(check, errScreenFinished) {
				fails(check)
			}
		}
		if !own {
			return
		}
		if stop := r.stop(cleanup); stop != nil {
			resume = false
			switch {
			case errors.Is(stop, errScreenSuperseded), errors.Is(stop, errScreenFinished):
			case errors.Is(stop, errScreenUncertain):
				fails(hold.unsure())
			default:
				fails(hold.stays("couldn't stop the message on the TV", "End it with the TV's remote"))
			}
			return
		}
		if restore && foreground.Restore(cleanup) != nil {
			fails(errors.New("couldn't restore the previous app or input"))
		}
	}()
	load, cancel := context.WithTimeout(show, loadWait)
	defer cancel()
	hold.url = base + sent.FilePath()
	if err := r.load(load, "Rimokon", hold.url); err != nil {
		never = !errors.Is(err, errScreenUncertain) && !errors.Is(err, errScreenSuperseded)
		if show.Err() != nil {
			return show.Err()
		}
		return notOn(err, "the TV didn't accept the message"+refusedWith(err))
	}
	if err := waitPattern(show, r, t.LG); err != nil {
		if show.Err() != nil {
			return show.Err()
		}
		return errors.New("the TV didn't start showing the message" + r.told())
	}
	if foreground.Current != nil {
		app, err := foreground.Current(show)
		if err != nil || app == "" {
			if show.Err() != nil {
				return show.Err()
			}
			return errors.New("couldn't confirm which app is showing the message")
		}
		// A change during loading can be the TV player, or someone
		// switching to a different app. Never reclaim the latter.
		if app != foreground.App && !slices.Contains(foreground.Players, app) {
			resume = false
			return errors.New("another app opened before the message appeared")
		}
		apps = patternApps{ids: []string{app}}
	}
	if own, err := r.owns(show); err == nil && !own {
		return notOn(errScreenSuperseded, "")
	}
	shown = true
	fmt.Fprintf(out, "Showing message for %s. Press Ctrl-C to clear it.\n", duration)
	return messageStays(show, r, duration, out)
}

// messageLooks is how often a TV is asked whether the message is still on it.
const messageLooks = 2 * time.Second

// messageStays waits for as long as a message that's on the TV lasts: for less than it was to if something else
// has taken its place there, or somebody has ended it. Nothing is held for it then that another message, or a
// film, may want.
func messageStays(ctx context.Context, r screenCheckReceiver, lasts time.Duration, out io.Writer) error {
	lasting, cancel := context.WithTimeout(ctx, lasts) // for the questions too: a slow answer doesn't make it longer
	defer cancel()
	look := time.NewTicker(messageLooks)
	defer look.Stop()
	for {
		select {
		case <-lasting.Done():
			return ctx.Err()
		case <-look.C:
		}
		switch own, err := r.owns(lasting); {
		case errors.Is(err, errScreenFinished):
			fmt.Fprintln(out, "The message was ended at the TV.")
			return nil
		case err == nil && !own:
			fmt.Fprintln(out, "Another video or app has taken the message's place on the TV.")
			return nil
		}
	}
}
