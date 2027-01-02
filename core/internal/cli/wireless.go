package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/doctor"
	"github.com/eyadsibai/rimokon/core/internal/screen"
	"github.com/eyadsibai/rimokon/core/internal/screensetup"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

// rimokon screen and rimokon headless: internal/screen, with the settings, the signals and the TV's end of
// the connection.

// screenForm says whether the words are rimokon screen or rimokon headless.
func screenForm(words []string) bool {
	return len(words) > 0 && (words[0] == "screen" || words[0] == "headless")
}

// screenOn is rimokon screen <args>, or rimokon headless <args>: the settings are exported.
func (b *rimokon) screenOn(ctx context.Context, words []string, tv *config.Dict) int {
	args := words[1:]
	if len(args) == 2 && args[0] == "status" {
		switch args[1] {
		case "--active", "--active=extend", "--active=mirror":
			b.logAs = "-" // a false menu predicate is not a command failure
		}
	}
	if words[0] == "headless" {
		args = append([]string{"headless"}, args...)
	}
	return b.screen(ctx, args, tv)
}

func screenHere() bool { return runtime.GOOS == "linux" }

func (b *rimokon) screenDie(err error) int {
	b.logErr = err.Error()
	return b.die(err.Error())
}

// screen runs rimokon screen <args> with the TV.
func (b *rimokon) screen(ctx context.Context, args []string, tv *config.Dict) int {
	if (len(args) == 0 || !slices.Contains([]string{"status", "off", "stop", "help", "-h", "--help"}, args[0])) && remoteTV(tv) {
		b.logErr = route.ErrMedia.Error()
		return b.failed(route.ErrMedia, b.calledTV(tv.Value("name"), tv.Value("kind")))
	}
	if !screenHere() {
		return b.screenDie(errors.New("rimokon screen needs Linux (Hyprland, Sunshine and Moonlight)"))
	}
	dir, err := screen.RuntimeDir()
	if err != nil {
		return b.screenDie(err)
	}
	if guided(args) {
		return b.screenSetup(ctx, args[0], dir, tv)
	}
	code, sig := b.runScreen(ctx, args, dir, tv, false)
	return b.endedBy(sig, code)
}

// endedBy is code, unless it's a signal that ended the command.
func (b *rimokon) endedBy(sig syscall.Signal, code int) int {
	if sig == syscall.SIGQUIT { // (ending by it would have Go print where it was)
		b.logErr = "stopped by a signal"
		return 128 + int(sig)
	} else if sig != 0 {
		return b.stoppedBy(sig)
	}
	return code
}

// runScreen is screen for what internal/screen does, with dir its runtime folder: its exit
// code, and the signal that ended it, if one did. pairing is an on to pair the TV.
func (b *rimokon) runScreen(ctx context.Context, args []string, dir string, tv *config.Dict, pairing bool) (int, syscall.Signal) {
	s := newScreen(dir, os.Getenv)
	s.TV, s.Web, s.Pairing, s.Out, s.Err = b.screenTV(tv), screen.OpenPage, pairing, b.stdout, b.stderr
	s.InTheWay = func(ctx context.Context) (why []string) {
		for _, c := range doctor.ScreenReach(ctx, tv) {
			if c.Status == doctor.Fail {
				why = append(why, c.Detail+"  → "+c.Fix)
			}
		}
		return why
	}
	s.Pace, _ = strconv.ParseFloat(os.Getenv("RIMOKON_TEST_SCREEN_PACE"), 64) // the tests' waits are shorter
	ctx, caught := untilAnySignal(ctx, s.Nudged)
	code := s.Run(ctx, args)
	b.logErr = s.Reason
	return code, caught()
}

// newScreen is this computer's screen, with its settings as setting has them and dir its
// runtime folder: all that looking at it takes.
func newScreen(dir string, setting func(string) string) *screen.Screen {
	return &screen.Screen{
		Hypr: &screen.Hyprctl{}, Units: screen.Systemd{}, Sun: screen.SunshineUnit{}, Sound: screen.Pactl{},
		Defaults: screen.Options{
			Mode:   or(setting("RIMOKON_SCREEN_MODE"), "3840x2160@60"),
			Pos:    or(setting("RIMOKON_SCREEN_POS"), "auto-right"),
			Scale:  or(setting("RIMOKON_SCREEN_SCALE"), "2"),
			Audio:  or(setting("RIMOKON_SCREEN_AUDIO"), "tv"),
			Layout: or(setting("RIMOKON_SCREEN_LAYOUT"), "extend"),
		},
		ConfDir: filepath.Dir(config.ConfigDir()), Runtime: dir, Out: io.Discard, Err: io.Discard,
	}
}

// guided says whether it's the guided setup, or pairing from the terminal (and not Sunshine's
// own page: pair --web).
func guided(args []string) bool {
	return len(args) == 1 && (args[0] == "setup" || args[0] == "pair") || len(args) > 1 && args[0] == "pair" && args[1] == ""
}

// screenTarget returns the resolved name, even for a prefix or positional
// selector. Without a selector screen uses the default TV.
func (b *rimokon) screenTarget(name string) string {
	if b.wantTV != "" {
		return name
	}
	return ""
}

// screenSetup is rimokon screen setup, or rimokon screen pair (internal/screensetup).
func (b *rimokon) screenSetup(ctx context.Context, what, dir string, tv *config.Dict) int {
	if what == "pair" {
		if why := b.cantPair(tv); why != "" {
			b.logErr = why
			say(b.stderr, why)
			return 1
		}
	}
	ctx, caught := untilAnySignal(ctx, func() {})
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var inner syscall.Signal // one that ended rimokon screen on or off
	s := &screensetup.Setup{
		TV: tv, Sunshine: filepath.Join(filepath.Dir(config.ConfigDir()), "sunshine"),
		Units: filepath.Join(filepath.Dir(b.rimokonPath()), "..", "..", "examples", "systemd"), // in a checkout
		In:    os.Stdin, Out: b.stdout, DevMode: b.devModeStatus, Apps: b.appIDs, AskedWho: askedWho,
		Screen: func(ctx context.Context, word string) bool {
			if word == "off" {
				ctx = context.WithoutCancel(ctx)
			}
			pairing := word == screensetup.ToPair
			if pairing {
				word = "on"
			}
			code, sig := b.runScreen(ctx, []string{word}, dir, tv, pairing)
			if sig != 0 {
				inner = sig
				stop()
			}
			return code == 0
		},
	}
	// An unsupported TV needs a different selection on the next try.
	if b.cantPair(tv) == "" {
		s.Target = b.screenTarget(tv.Value("name"))
	}
	do := s.Guide
	if what == "pair" {
		do = s.Pair
	}
	ok, err := do(ctx)
	sig := caught()
	if sig == 0 {
		sig = inner
	}
	if sig != 0 {
		fmt.Fprintln(b.stderr)
		return b.endedBy(sig, 1)
	}
	switch {
	case errors.Is(err, screensetup.ErrNoAnswer):
		fmt.Fprintln(b.stderr)
		return 130
	case err != nil:
		say(b.stderr, err)
		b.logErr = screensetup.Logged(err)
		return 1
	case !ok:
		return 1
	}
	return 0
}

// cantPair is why this TV can't be paired, "" when it can.
func (b *rimokon) cantPair(tv *config.Dict) string {
	if tv == nil {
		return "no TV set up yet; run: rimokon setup"
	}
	if kind := tv.Value("kind"); device.About(kind).Moonlight == "" {
		return tv.Value("name") + " is a " + kind + " TV; the wireless screen needs an LG or Android TV " +
			"(pick one: rimokon -t <tv> screen pair)"
	}
	return ""
}

// appIDs are the ids of the TV's apps (rimokon tv apps --json), or what that said when it failed.
func (b *rimokon) appIDs(ctx context.Context, tv *config.Dict) (ids []string, said string, ok bool) {
	said, ok = b.tvSays(ctx, tv, func(c *command) int { return c.tvApps(ctx, []string{"--json"}) })
	var apps []struct{ ID string }
	for _, line := range strings.Split(said, "\n") { // (what it has to say of the TV is in there too)
		if ok && strings.HasPrefix(line, "[") && json.Unmarshal([]byte(line), &apps) == nil {
			for _, a := range apps {
				ids = append(ids, a.ID)
			}
			return ids, said, true
		}
	}
	return nil, said, false
}

// screenTV is the TV's end of it, nil for a TV Rimokon can't wake or open Moonlight on. (None
// set up is an LG TV, as it is for every command.)
func (b *rimokon) screenTV(tv *config.Dict) screen.TV {
	cfg := device.Config{Kind: config.DefaultKind}
	if tv != nil {
		cfg = device.Config{Name: tv.Value("name"), Kind: tv.Value("kind"), Host: tv.Value("host"), Fields: map[string]string{}}
		for _, k := range tv.Keys() {
			cfg.Fields[k] = tv.Value(k)
		}
	}
	if _, err := device.Open(cfg); err != nil {
		return nil
	}
	quiet := *b // what it has to say of the TV, rimokon screen says its own way
	quiet.stdout, quiet.stderr = io.Discard, io.Discard
	tvScreen := drivenTV{quiet, cfg}
	switch cfg.Kind {
	case "lg":
		return lgScreen{tvScreen}
	case "androidtv":
		return androidScreen{tvScreen, new(atomic.Bool), b.stderr}
	}
	return nil
}

// drivenTV is what rimokon screen asks of an LG and an Android TV alike, through its driver.
// Each thing asked is a connection of its own: there may be a minute between two, and the TV
// may have been off.
type drivenTV struct {
	b   rimokon
	cfg device.Config
}

// App is Moonlight's ID on the TV.
func (t drivenTV) App() string { return device.About(t.cfg.Kind).Moonlight }

// asked has the TV do or say something, and stops waiting for it as ctx ends: connecting to
// an LG TV that doesn't answer takes 14 s whatever ctx says.
func asked[T any](ctx context.Context, t drivenTV, ask func(c *command) T) (answer T) {
	drv, err := device.Open(t.cfg)
	if err != nil {
		return answer
	}
	if p, ok := drv.(device.Prompter); ok {
		p.PromptTo(io.Discard)
	}
	c := &command{rimokon: &t.b, drv: drv, tv: t.cfg.Name, kind: t.cfg.Kind} // (its own: one let be may still be at it)
	done := make(chan T, 1)
	go func() { done <- ask(c) }()
	select {
	case answer = <-done:
	case <-ctx.Done():
	}
	return answer
}

// done is asked for what the TV says it did: no answer too when it's let be, and when it
// can't be asked.
func (t drivenTV) done(ctx context.Context, do func(c *command) error) error {
	type said struct {
		any bool
		err error
	}
	if r := asked(ctx, t, func(c *command) said { return said{true, do(c)} }); r.any {
		return r.err
	}
	return device.ErrNoAnswer
}

func (t drivenTV) with(ctx context.Context, do func(s device.Session) error) error {
	return t.done(ctx, func(c *command) error {
		s, err := c.drv.Connect(ctx, device.PairIfNeeded)
		if err != nil { // whatever it is, it isn't about what's asked
			return fmt.Errorf("%w: %v", device.ErrNoAnswer, err)
		}
		defer s.Close()
		if ctx.Err() != nil { // not once it's let be
			return ctx.Err()
		}
		return do(s)
	})
}

func (t drivenTV) On(ctx context.Context) bool {
	return asked(ctx, t, func(c *command) bool {
		var lines strings.Builder
		c.tvStatus(ctx, &lines, io.Discard)
		return screen.SaysOn(lines.String())
	})
}

func (t drivenTV) Wake(ctx context.Context) { asked(ctx, t, func(c *command) int { return c.on(ctx) }) }

func (t drivenTV) Foreground(ctx context.Context) string {
	return asked(ctx, t, func(c *command) string {
		s, code := c.connect(ctx, io.Discard)
		if code != 0 {
			return ""
		}
		defer s.Close()
		a, _ := s.Foreground(ctx)
		return a.ID
	})
}

// lgScreen is an LG TV, with Moonlight's webOS port.
type lgScreen struct{ drivenTV }

func (lgScreen) AtHome(app string) bool { return app == "com.webos.app.home" }

func (t lgScreen) Close(ctx context.Context) error {
	a := device.App{ID: t.App(), Name: "Moonlight"}
	return t.with(ctx, func(s device.Session) error {
		err := s.Quit(ctx, a)
		if r, ok := s.(device.Recaller); ok {
			r.Recall(a) // what it was opened over, rimokon screen keeps itself
		}
		return err
	})
}

func (t lgScreen) Launch(ctx context.Context, app string) error {
	return t.with(ctx, func(s device.Session) error { return s.Launch(ctx, device.App{ID: app}, nil) })
}

func (lgScreen) Home(context.Context) error { return nil } // where the TV goes by itself as an app closes

func (lgScreen) OpensAfresh() bool { return false }

func (t lgScreen) Open(ctx context.Context, host string, app int) (open, into bool, lines []string) {
	var params device.Params
	if host != "" {
		params = device.Params{"host_uuid": host, "host_app_id": app}
	}
	err := t.with(ctx, func(s device.Session) error {
		return s.Launch(ctx, device.App{ID: t.App(), Name: "Moonlight"}, params)
	})
	if err != nil {
		target := t.b.screenTarget(t.cfg.Name)
		return false, false, []string{"Install Moonlight on the TV with '" + screensetup.Command(target, "devmode install moonlight") +
			"', then pair once: " + screensetup.Command(target, "screen pair") + " (" + screensetup.Command(target, "screen setup") + " checks it all)"}
	}
	return true, true, nil
}

// androidScreen is an Android TV, with Moonlight from Google Play. With network debugging
// Rimokon can close Moonlight and open it straight into the stream; without, it opens, and the
// user picks the computer.
type androidScreen struct {
	drivenTV
	said *atomic.Bool // why network debugging didn't work: told once a command
	err  io.Writer
}

// AtHome goes by the name: each maker may have its own (com.google.android.tvlauncher,
// com.google.android.apps.tv.launcherx).
func (androidScreen) AtHome(app string) bool { return strings.Contains(app, "launcher") }

// BackgroundCloseTarget identifies the TV whose configured ADB close may need a retry.
// An explicit host override pointing elsewhere has no claim on this saved TV's notes.
func (t androidScreen) BackgroundCloseTarget() (string, bool) {
	if other := config.OtherAddress(t.cfg.Kind); t.cfg.Host == "" || other != "" && other != t.cfg.Host {
		return "", false
	}
	return t.cfg.Name + "\x00" + t.cfg.Host, config.FlagOn(t.cfg.Field("adb"))
}

// Close needs network debugging. Without it Moonlight stays, behind the app or the Home
// screen that's opened next. With it, report the actual close result: screen persists the
// independent retry even when the foreground can be restored using the remote.
func (t androidScreen) Close(ctx context.Context) error {
	err := t.done(ctx, func(c *command) error {
		a, adb := c.drv.(interface{ UsesADB() bool })
		if !adb || !a.UsesADB() {
			return nil
		}
		_, err := c.drv.(device.AppCloser).CloseApp(ctx, []string{t.App()})
		return err
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	t.adbFailed(err)
	return err
}

func (t androidScreen) adbFailed(err error) {
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) && !t.said.Swap(true) {
		say(t.err, fmt.Sprintf("couldn't reach Moonlight over the TV's network debugging: %v", err), t.b.calledTV(t.cfg.Name, t.cfg.Kind))
	}
}

func (t androidScreen) Launch(ctx context.Context, app string) error {
	return t.done(ctx, func(c *command) error { return c.drv.(device.AppOpener).OpenApp(ctx, []string{app}) })
}

func (t androidScreen) Home(ctx context.Context) error {
	return t.with(ctx, func(s device.Session) error { return s.Key(ctx, "HOME") })
}

func (androidScreen) OpensAfresh() bool { return true }

func (t androidScreen) Open(ctx context.Context, host string, app int) (open, into bool, lines []string) {
	var at []string
	if host != "" {
		at = []string{host, strconv.Itoa(app)}
	}
	type opened struct {
		into  bool
		noAdb error
		why   string
		away  bool // it's the TV that doesn't answer, or doesn't know this computer
	}
	r := asked(ctx, t.drivenTV, func(c *command) (r opened) {
		m, ok := c.drv.(interface {
			OpenMoonlight(ctx context.Context, host ...string) (into bool, noAdb, err error)
		})
		if !ok {
			return r
		}
		var err error
		if r.into, r.noAdb, err = m.OpenMoonlight(ctx, at...); err != nil {
			var why strings.Builder
			c.report(&why, "", err, false)
			r.into, r.why = false, or(strings.TrimSpace(why.String()), err.Error())
			r.away = errors.Is(err, device.ErrUnreachable) || errors.Is(err, device.ErrNotPaired)
		}
		return r
	})
	if ctx.Err() != nil {
		r = opened{why: "the TV didn't answer in time", away: true}
	}
	t.adbFailed(r.noAdb)
	target := t.b.screenTarget(t.cfg.Name)
	pair := screensetup.Command(target, "screen pair")
	switch {
	case r.away:
		return false, false, []string{r.why[strings.LastIndexByte(r.why, '\n')+1:]}
	case r.why != "":
		return false, false, []string{r.why[strings.LastIndexByte(r.why, '\n')+1:],
			"Install Moonlight on the TV from Google Play (Moonlight Game Streaming), then pair once: " + pair}
	case r.into:
		return true, true, nil
	}
	lines = []string{"Moonlight opened on the TV: pick this computer, then Desktop (the first time: " + pair + ")."}
	if r.noAdb == nil {
		lines = append(lines, "With network debugging ("+screensetup.Command(target, "tv adb setup")+") it goes straight into the stream.")
	}
	return true, false, lines
}
