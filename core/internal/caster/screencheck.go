package caster

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/castv2"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/runtime"
	"github.com/eyadsibai/rimokon/core/internal/shared/still"
)

type screenPattern struct {
	title, file, source string
	moving              bool
}

var screenPatterns = []screenPattern{
	{"White", "white.mp4", "color=c=white", false},
	{"Grey 50%", "grey50.mp4", "color=c=0x808080", false},
	{"Grey 25%", "grey25.mp4", "color=c=0x404040", false},
	{"Grey 5%", "grey5.mp4", "color=c=0x0d0d0d", false},
	{"Red", "red.mp4", "color=c=red", false},
	{"Green", "green.mp4", "color=c=lime", false},
	{"Blue", "blue.mp4", "color=c=blue", false},
	{"Black", "black.mp4", "color=c=black", false},
	{"Moving gradient (30 seconds)", "gradient.mp4", "gradients=c0=red:c1=blue:speed=0.01", true},
}

// makeScreenPattern generates only Rimokon's fixed local patterns.
func makeScreenPattern(ctx context.Context, dir string, p screenPattern) (string, error) {
	path := filepath.Join(dir, p.file)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var err error
	if p.moving {
		cmd := exec.CommandContext(ctx, "ffmpeg", slices.Concat([]string{"-nostdin", "-v", "error", "-filter_threads", "2",
			"-f", "lavfi", "-i", p.source + ":s=1920x1080:r=12:d=30"}, still.Silence, []string{"-t", "30"}, still.SilenceCodec,
			[]string{"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-threads", "2", "-movflags", "+faststart", path})...)
		cmd.WaitDelay = time.Second
		err = cmd.Run()
	} else {
		err = still.Clip{FFmpeg: "ffmpeg", Dir: dir, File: p.file, Lasts: time.Hour,
			Input: []string{"-f", "lavfi", "-i", p.source + ":s=1920x1080:r=2"}}.Make(ctx)
	}
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("couldn't generate the screen pattern with FFmpeg; check that ffmpeg and libx264 are installed")
	}
	return path, nil
}

// screenCheckReceiver is a short foreground media session. It uses the same
// DLNA and Cast clients as the queued caster, but exposes errors from stop
// because this command must be able to report failed cleanup.
type screenCheckReceiver struct {
	standby func(context.Context) (bool, error) // whether the TV is off, where the receiver can say so (Cast), else nil

	load  func(context.Context, string, string) error
	again func(context.Context) (bool, error) // gives the TV the clip once more, if its start hangs
	told  func() string                       // what it answered to Play, to end "it didn't start" with
	state func(context.Context) (string, float64, bool)
	owns  func(context.Context) (bool, error)
	stop  func(context.Context) error
	close func()
}

// checkReceiver finds what plays videos on a TV. on, if any, asks the TV itself whether it's on, before one that hangs
// over a clip is given it once more: an error ends that, as it could turn the TV on again.
func checkReceiver(ctx context.Context, host string, useCast bool, port int, on func(context.Context) error) (screenCheckReceiver, error) {
	if useCast {
		receiver, err := device.GoogleCast()
		if err != nil {
			return screenCheckReceiver{}, err
		}
		s, _, err := receiver.Connect(ctx, host)
		if err != nil {
			return screenCheckReceiver{}, err
		}
		ask := func(ctx context.Context, req *jsonv.Object) (*jsonv.Object, error) {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			wait := 45 * time.Second
			if end, ok := ctx.Deadline(); ok {
				wait = min(wait, time.Until(end))
			}
			return s.Do(wait, req)
		}
		var owned device.OwnedVideo
		ours := func(ctx context.Context) (bool, error) {
			if owned == nil {
				return false, errScreenUncertain
			}
			err := owned.Check(ctx)
			if errors.Is(err, castv2.ErrOwnedMediaReplaced) {
				return false, nil
			}
			if errors.Is(err, castv2.ErrOwnedMediaFinished) {
				return false, errScreenFinished
			}
			if err != nil {
				return false, errScreenUncertain
			}
			return true, nil
		}
		return screenCheckReceiver{
			standby: func(ctx context.Context) (bool, error) {
				st, err := ask(ctx, jsonv.NewObject().Set("cmd", "standby"))
				return jsonv.Truthy(st.Get("standby")), err
			},
			load: func(ctx context.Context, title, url string) error {
				asked := time.Now()
				var err error
				owned, err = s.LoadScreenVideo(ctx, url, title)
				logLoad(asked, err)
				if owned != nil { // it has the video, though the command may have been ended meanwhile
					return nil
				}
				if errors.Is(err, castv2.ErrOwnedMediaUnconfirmed) {
					return errScreenUncertain
				}
				if errors.Is(err, castv2.ErrOwnedMediaReplaced) {
					return errScreenSuperseded
				}
				return err
			},
			again: func(context.Context) (bool, error) { return false, nil },
			told:  func() string { return "" },
			state: func(ctx context.Context) (string, float64, bool) {
				st, err := ask(ctx, jsonv.NewObject().Set("cmd", "status"))
				if err != nil {
					return "?", 0, false
				}
				return text(st.Get("state")), number(st.Get("position")), st.Has("position")
			},
			owns: ours,
			stop: func(ctx context.Context) error {
				if owned == nil {
					return errScreenUncertain
				}
				err := owned.Control(ctx, "stop")
				switch {
				case errors.Is(err, castv2.ErrOwnedMediaReplaced):
					return errScreenSuperseded
				case errors.Is(err, castv2.ErrOwnedMediaUnconfirmed):
					return errScreenUncertain
				case errors.Is(err, castv2.ErrOwnedMediaFinished):
					return errScreenFinished
				default:
					return err
				}
			},
			close: s.Close,
		}, nil
	}
	p, err := dlna.FindPlayer(ctx, host, port)
	if err != nil {
		return screenCheckReceiver{}, err
	}
	var expected string
	ours := func(ctx context.Context) (bool, error) {
		uri, err := p.MediaURI(ctx)
		if err != nil {
			return false, errScreenUncertain
		}
		mine := given{of: []gave{{expected, fileToken(expected)}}}
		return mine.ours(uri), nil
	}
	var start *clipStart
	var video dlna.Video
	give := func(ctx context.Context) error {
		p.Stop(ctx)
		if err := giveClip(ctx, func(ctx context.Context) error { return p.LoadIdle(ctx, video) }, func(ctx context.Context) error {
			switch state := p.State(ctx); {
			case idleDLNA(state):
				return nil
			case state == "?":
				return errScreenUncertain
			}
			return errScreenSuperseded
		}); err != nil {
			return err
		}
		start.play(ctx, p)
		return nil
	}
	return screenCheckReceiver{
		load: func(ctx context.Context, title, url string) error {
			was := expected
			expected, start = url, &clipStart{}
			video = dlna.Video{Title: title, URL: url, MIME: "video/mp4", Seekable: true}
			err := give(ctx)
			if refusedWith(err) != "" {
				expected = was // it still has the one before, stopped
			}
			return err
		},
		again: func(ctx context.Context) (bool, error) {
			if !start.hangs() {
				return false, nil
			}
			if ok, err := ours(ctx); err != nil || !ok {
				return false, nil
			}
			if on != nil {
				if err := on(ctx); err != nil {
					return false, err
				}
			}
			return start.onceMore(ctx, give)
		},
		told: func() string { return start.told() },
		state: func(ctx context.Context) (string, float64, bool) {
			state := p.State(ctx)
			at, known, _ := p.Position(ctx)
			return state, float64(at), known
		},
		owns: ours,
		stop: func(ctx context.Context) error {
			ok, err := ours(ctx)
			if err != nil {
				return err
			}
			if !ok {
				return errScreenSuperseded
			}
			return p.Stop(ctx)
		},
		close: func() {},
	}, nil
}

// patternWait is how long a TV may take to show a pattern; the tests are in more of a hurry.
var patternWait = 45 * time.Second

func waitPattern(ctx context.Context, r screenCheckReceiver, lg bool) error {
	ctx, cancel := context.WithTimeout(ctx, patternWait)
	defer cancel()
	err := untilPlays(ctx, lg, func(ctx context.Context) (photoState, error) {
		state, at, known := r.state(ctx)
		return photoState{state, at, known}, nil
	}, r.again)
	switch {
	case err == nil:
		return nil
	case errors.Is(ctx.Err(), context.Canceled):
		return ctx.Err()
	}
	return errors.New("the TV didn't start showing the screen pattern" + r.told())
}

// LockScreenCheck reserves the caster's session lock without starting or
// replacing a caster. It is also held while opening the TV's settings.
func LockScreenCheck() (string, func(), error) {
	return lockForeground("the screen check")
}

func lockForeground(activity string) (string, func(), error) {
	dir, err := runtime.Dir("cast")
	if err != nil {
		return "", nil, err
	}
	unlock, err := (&Service{dir: dir}).claim(0)
	if errors.Is(err, errAnother) || errors.Is(err, errSilent) {
		if presenting(dir) {
			return "", nil, errPresenting
		}
		return "", nil, errors.New("a caster session is running; finish playback and run rimokon cast quit before " + activity)
	}
	if err != nil {
		return "", nil, err
	}
	noteForeground(dir)
	return dir, unlock, nil
}

var (
	errScreenSuperseded = errors.New("another video or app replaced the pattern")
	errScreenUncertain  = errors.New("couldn't confirm the TV's current video")
	errScreenFinished   = errors.New("the screen pattern finished")
)

// ScreenForeground lets the caller supply a previous app or input and read
// the foreground again after the receiver loads a pattern. A zero value is a
// TV that cannot report a previous app reliably.
type ScreenForeground struct {
	App     string   // that one, as Current says it
	Players []string // the TV's own that show what's cast, as Current says them
	Current func(context.Context) (string, error)
	Restore func(context.Context) error
}

// patternApps are the apps that may be on the TV as a pattern is.
type patternApps struct {
	ids []string
	// loading: the pattern hasn't been seen to play, so its app isn't known yet. It may still be the
	// one from before, or the one the last pattern showed in. Any other may be the TV's player, or
	// one the user has opened: the pattern is stopped, as it may still come on, and that app stays.
	loading bool
}

// confirmScreen distinguishes a replacement from an unavailable identity. If
// only the media URI is confirmed, stopping our media is safe but reopening
// the previous app is not.
func confirmScreen(ctx context.Context, receiver screenCheckReceiver, foreground ScreenForeground, apps patternApps) (own, restore bool, err error) {
	own, err = receiver.owns(ctx)
	finished := errors.Is(err, errScreenFinished)
	if !finished && (err != nil || !own) {
		return own, false, err
	}
	if foreground.Current == nil {
		return own, false, err
	}
	if len(apps.ids) == 0 {
		return own, false, errors.New("couldn't confirm the current foreground app or input")
	}
	current, err := foreground.Current(ctx)
	if err != nil || current == "" {
		return own, false, errors.New("couldn't confirm the current foreground app or input")
	}
	if !slices.Contains(apps.ids, current) {
		return own && apps.loading, false, nil
	}
	if finished {
		return false, false, errScreenFinished
	}
	return true, foreground.Restore != nil, nil
}

// ScreenCheck serves a temporary set of local patterns to a single receiver.
// It takes the caster's service lock for its entire foreground session: it
// never replaces a queue, kills a daemon, or starts a background caster.
// t.Remember is called before the first load and may provide a foreground
// reader and a restoration function for the previous app or input. A TV
// that's off stays off, as for a message: it's asked before the first pattern
// is made, before each goes out, and before what was on comes back.
func ScreenCheck(ctx context.Context, t MessageTarget, in io.Reader, out io.Writer) (err error) {
	dir, unlock, err := LockScreenCheck()
	if err != nil {
		return err
	}
	defer unlock()
	if err := t.check(ctx); err != nil {
		return err
	}
	port, err := port()
	if err != nil {
		return err
	}
	facing, err := dlna.Facing(ctx, t.Host)
	if err != nil {
		return err
	}
	server := &Server{Port: port}
	base, release, err := server.openFor("", t.Host, facing, dlna.Addresses(ctx, t.Host))
	if err != nil {
		return err
	}
	defer release()
	receiver, err := checkReceiver(ctx, t.Host, t.Cast, server.port(), t.Check)
	if err != nil {
		return err
	}
	defer receiver.close()
	scratch, err := os.MkdirTemp(dir, "screencheck-")
	if err != nil {
		return err
	}
	defer func() {
		if removeErr := os.RemoveAll(scratch); removeErr != nil {
			err = errors.Join(err, errors.New("couldn't remove the generated screen patterns"))
		}
	}()
	var sent *Sent
	var touched bool
	var apps patternApps
	foreground := t.Remember(ctx)
	superseded := func() {
		fmt.Fprintln(out, "Another video or app replaced the pattern; ending the check.")
	}
	defer func() {
		if sent != nil {
			defer sent.Back()
		}
		if !touched {
			return
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		// Turned off meanwhile: the app from before would turn it on again.
		off := t.isOff(cleanup, receiver)
		if off != nil {
			foreground = ScreenForeground{}
			if err != nil && ctx.Err() == nil {
				err = off // rather than what failed because of it
			}
		}
		own, restore, ownershipErr := confirmScreen(cleanup, receiver, foreground, apps)
		if errors.Is(ownershipErr, errScreenFinished) || off != nil && !own { // it has gone with the picture
			return
		}
		if ownershipErr != nil {
			err = errors.Join(err, ownershipErr)
		}
		if !own {
			if ownershipErr == nil {
				superseded()
			}
			return
		}
		if stopErr := receiver.stop(cleanup); stopErr != nil {
			if errors.Is(stopErr, errScreenFinished) {
				return
			}
			if errors.Is(stopErr, errScreenSuperseded) {
				superseded()
				return
			}
			if errors.Is(stopErr, errScreenUncertain) {
				err = errors.Join(err, stopErr)
			} else {
				err = errors.Join(err, errors.New("couldn't stop the screen pattern on the TV"))
			}
			return
		}
		if restore {
			if restoreErr := foreground.Restore(cleanup); restoreErr != nil {
				err = errors.Join(err, errors.New("couldn't restore the previous app or input"))
			}
		} else if ownershipErr == nil && foreground.Restore != nil {
			fmt.Fprintln(out, "The TV shows another app now, so the one before wasn't put back.")
		}
	}()

	fmt.Fprintln(out, "This helps you look for burn-in, image retention and dead or stuck pixels. It doesn't diagnose or repair them.")
	fmt.Fprintln(out, "Type next (n), prev (p), or stop (q), then Enter. Ctrl-C also stops the check.")
	if foreground.Restore == nil {
		fmt.Fprintln(out, "This TV's previous app or input isn't known; select it again on the TV when finished.")
	}
	inputCtx, endInput := context.WithCancel(ctx)
	defer endInput()
	input := screenCheckInput(inputCtx, in)
	index := 0
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		p := screenPatterns[index]
		file, err := makeScreenPattern(ctx, scratch, p)
		if err != nil {
			return err
		}
		own := true
		var unsure error
		if touched {
			own, _, unsure = confirmScreen(ctx, receiver, foreground, apps)
		}
		// Asked last, right before the load, as somebody may have turned the TV off. That's
		// also why the pattern before can't be confirmed then.
		if err := t.check(ctx); err != nil {
			return err
		}
		switch {
		case errors.Is(unsure, errScreenFinished):
			// The preceding pattern ended on the receiver. The user's
			// next/prev explicitly chooses a new one; no STOP is needed.
			touched = false
		case unsure != nil:
			return unsure
		case !own:
			touched = false
			superseded()
			return nil
		}
		if sent != nil {
			sent.Back()
		}
		sent = &Sent{File: file, Cast: t.Cast}
		server.Send(sent)
		shown := touched
		touched = true
		if apps.loading = true; foreground.App != "" {
			apps.ids = append(apps.ids, foreground.App)
		}
		if err := receiver.load(ctx, p.title, base+sent.FilePath()); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, errScreenSuperseded) {
				touched = false
				superseded()
				return nil
			}
			if errors.Is(err, errScreenUncertain) {
				touched = false
				return err
			}
			why := refusedWith(err)
			touched = shown || why == ""
			return errors.New("the TV refused the screen pattern" + why)
		}
		if err := waitPattern(ctx, receiver, t.LG); err != nil {
			return err
		}
		if foreground.Current != nil { // the clean-up goes by it
			if app, err := foreground.Current(ctx); err == nil && app != "" {
				apps = patternApps{ids: []string{app}}
			} else if ctx.Err() == nil { // else it goes by what it knew as the pattern loaded
				apps = patternApps{}
			}
		}
		fmt.Fprintf(out, "%d/%d: %s\n", index+1, len(screenPatterns), p.title)
		for {
			var line screenInput
			var ok bool
			select {
			case <-ctx.Done():
				return ctx.Err()
			case line, ok = <-input:
				if !ok {
					return nil
				}
				if line.err != nil {
					return line.err
				}
			}
			switch strings.ToLower(strings.TrimSpace(line.text)) {
			case "stop", "q":
				return nil
			case "next", "n":
				index = (index + 1) % len(screenPatterns)
			case "prev", "p":
				index = (index + len(screenPatterns) - 1) % len(screenPatterns)
			default:
				fmt.Fprintln(out, "Type next, prev, or stop.")
				continue
			}
			break
		}
	}
}

type screenInput struct {
	text string
	err  error
}

// The CLI owns stdin for its lifetime. Read in a goroutine so cancellation
// also works when the terminal is blocked in a read waiting for Enter.
func screenCheckInput(ctx context.Context, in io.Reader) <-chan screenInput {
	lines := make(chan screenInput)
	go func() {
		defer close(lines)
		scan := bufio.NewScanner(in)
		for scan.Scan() {
			select {
			case lines <- screenInput{text: scan.Text()}:
			case <-ctx.Done():
				return
			}
		}
		if err := scan.Err(); err != nil {
			select {
			case lines <- screenInput{err: err}:
			case <-ctx.Done():
			}
		}
	}()
	return lines
}
