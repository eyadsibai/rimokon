package firetv

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/adb"
	"github.com/eyadsibai/rimokon/core/internal/shared/androidshell"
	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
	"github.com/eyadsibai/rimokon/core/internal/shared/image"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

// known are the names of the apps that Rimokon knows, by package.
var known = sync.OnceValue(func() map[string]string {
	names := map[string]string{}
	for _, a := range apps.Known(kind) {
		for _, pkg := range a.FireTV {
			names[pkg] = a.Label
		}
	}
	return names
})

// entries are where an app can be in the launcher. A Fire TV shows apps made for phones too, and some of its own are
// only there as such. https://developer.amazon.com/docs/fire-tv/differences-from-android-tv-development.html
var entries = []string{androidshell.Leanback, androidshell.Launcher}

// Apps are those in the TV's launcher.
func (s *session) Apps(ctx context.Context) ([]device.App, error) {
	list, err := androidshell.Apps(ctx, s.tv(), known(), entries...)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(list, func(a device.App) bool { return a.ID == home }), nil
}

// NoLaunchParams: an app is opened as the launcher opens it (device.NoLaunchParams).
func (s *session) NoLaunchParams() {}

// Resolve is the app that somebody's words mean (device.AppResolver): one that Rimokon knows, by any of its packages
// that the TV has, else the one on the TV that's called so. A package's own name is that package.
func (s *session) Resolve(ctx context.Context, words []string) (device.App, error) {
	name := strings.TrimSpace(strings.Join(words, " "))
	list, err := s.Apps(ctx)
	if err != nil {
		return device.App{}, err
	}
	wanted := []string{}
	if a := apps.Find(name); a != nil {
		wanted = a.FireTV
	}
	for _, pkg := range wanted {
		if slices.ContainsFunc(list, func(a device.App) bool { return a.ID == pkg }) {
			return s.app(pkg), nil
		}
	}
	// An app of the system's isn't among those of an older Android (androidshell.Launchable)
	if androidshell.Package.MatchString(name) && !slices.Contains(wanted, name) {
		wanted = append(slices.Clone(wanted), name)
	}
	for _, pkg := range wanted {
		there, err := androidshell.Installed(ctx, s.tv(), pkg)
		if err != nil {
			return device.App{}, err
		}
		if there {
			return s.app(pkg), nil
		}
	}
	pkg, err := androidshell.Find(name, list, s.d.run("apps --all"))
	return s.app(pkg), err
}

func (s *session) app(pkg string) device.App {
	return device.App{ID: pkg, Name: androidshell.Label(pkg, known())}
}

// Launch opens an app, and turns on a TV that's off first.
func (s *session) Launch(ctx context.Context, app device.App, _ device.Params) error {
	if _, err := s.wake(ctx); err != nil {
		return err
	}
	if err := keypress.Go(ctx); err != nil {
		return err
	}
	tv := &doTV{shellTV: s.tv()}
	for _, entry := range entries {
		opened, err := androidshell.Open(ctx, tv, app.ID, entry, "--pct-syskeys", "0") // a Fire TV has none of those keys
		switch {
		case err != nil:
			return err
		case opened:
			return tv.done("open " + app.ID)
		}
	}
	there, err := androidshell.Installed(ctx, s.tv(), app.ID)
	switch {
	case err != nil:
		return err
	case !there:
		return device.Errorf(device.ErrCantDo, textfmt.Printable(app.ID)+" isn't installed on the Fire TV")
	}
	return device.Errorf(device.ErrCantDo, textfmt.Printable(app.ID)+" can't be opened: it isn't in the TV's launcher")
}

// Quit closes an app.
func (s *session) Quit(ctx context.Context, app device.App) error {
	tv := &doTV{shellTV: s.tv()}
	if err := androidshell.Stop(ctx, tv, app.ID); err != nil {
		return err
	}
	return tv.done("close " + app.ID)
}

// doTV is the TV's shell for a line that does something. It keeps how the last one ended.
type doTV struct {
	shellTV
	last adb.Reply
}

func (t *doTV) Shell(ctx context.Context, line string) (out, errs string, err error) {
	t.last, err = t.s.ask(ctx, line, t.wait)
	return textfmt.DecodeReplace(t.last.Out), textfmt.DecodeReplace(t.last.Err), err
}

func (t *doTV) Private(ctx context.Context, line string) (out, errs string, err error) {
	t.last, err = t.s.do(ctx, line, t.wait)
	return textfmt.DecodeReplace(t.last.Out), textfmt.DecodeReplace(t.last.Err), err
}

// done is an error when the last line failed: the TV didn't do what it was for.
func (t *doTV) done(what string) error {
	if t.last.Code == 0 {
		return nil
	}
	why := "the Fire TV didn't " + textfmt.Printable(what)
	if said := androidshell.LastLine(textfmt.DecodeReplace(slices.Concat(t.last.Out, []byte("\n"), t.last.Err))); said != "" {
		why += ": " + said
	}
	return device.Errorf(device.ErrRefused, why)
}

// Foreground is the app on the TV's screen: none while it's off.
func (s *session) Foreground(ctx context.Context) (device.App, error) {
	out, _, err := s.tv().Shell(ctx, appLine)
	if pkg := appFrom(out); err == nil && pkg != "" {
		return s.app(pkg), nil
	}
	return device.App{}, err
}

// Inputs and SetInput: a stick has no inputs, and a set has no command for its own.
func (s *session) Inputs(context.Context) ([]device.Input, error) {
	return nil, device.Unsupported("list its inputs")
}

func (s *session) SetInput(context.Context, device.Input) error {
	return device.Unsupported("switch inputs")
}

// PlayYouTube opens a video in the TV's YouTube app (device.YouTubePlayer). What's wrong with a link is said without it.
func (d *Driver) PlayYouTube(ctx context.Context, arg string, _ func(string)) error {
	start := youtube.Start(arg)
	id, err := youtube.ParseID(arg)
	if err != nil {
		return device.Errorf(device.ErrCantDo, err.Error())
	}
	link := "https://www.youtube.com/watch?v=" + id
	if start > 0 {
		link += fmt.Sprintf("&t=%ds", start)
	}
	return d.with(ctx, func(s *session) error {
		if _, err := s.wake(ctx); err != nil {
			return err
		}
		app, tv := apps.Find("YouTube").FireTV[0], &doTV{shellTV: s.tv()}
		opened, err := androidshell.View(ctx, tv, link, app)
		if err != nil || opened && tv.last.Code == 0 {
			return err
		}
		there, err := androidshell.Installed(ctx, s.tv(), app)
		switch {
		case err != nil:
			return err
		case !there:
			return device.Errorf(device.ErrCantDo, "the YouTube app isn't installed on the Fire TV")
		}
		return device.Errorf(device.ErrRefused, "the Fire TV couldn't open the link in YouTube")
	})
}

// with does something over a connection of its own.
func (d *Driver) with(ctx context.Context, do func(*session) error) error {
	s, err := d.Connect(ctx, device.PairIfNeeded)
	if err != nil {
		return err
	}
	defer s.Close()
	return do(s.(*session))
}

// TypeText types into the field with focus (device.TextTyper). The TV's own keyboard has no other way, so asKeys
// changes nothing.
func (d *Driver) TypeText(ctx context.Context, text string, enter, _ bool) error {
	if text != "" && !androidshell.Typeable(text) { // before the TV is asked anything
		return device.Errorf(device.ErrCantDo, androidshell.ASCIIOnly)
	}
	return d.with(ctx, func(s *session) error {
		if err := s.typed(ctx, text); err != nil || !enter {
			return err
		}
		return s.send(ctx, enterKey)
	})
}

// mostTyped is how much text goes in one line: a field that's slow to take each letter mustn't make the whole late.
const mostTyped = 100

// typeTV has a text that the TV didn't take be an error, as a key is. The text may be in what the TV says then.
type typeTV struct{ shellTV }

func (t typeTV) Private(ctx context.Context, line string) (out, errs string, err error) {
	r, err := t.s.do(ctx, line, t.wait)
	if err == nil && r.Code != 0 {
		err = device.Errorf(device.ErrRefused, "the Fire TV didn't take the text")
	}
	return "", "", err
}

// typed types text: all of it, or nothing of what can't be typed.
func (s *session) typed(ctx context.Context, text string) error {
	if text != "" && !androidshell.Typeable(text) {
		return device.Errorf(device.ErrCantDo, androidshell.ASCIIOnly)
	}
	for text != "" {
		n := min(mostTyped, len(text))
		if err := androidshell.Type(ctx, typeTV{s.tv()}, text[:n]); err != nil {
			return err
		}
		text = text[n:]
	}
	return nil
}

// Shot is the picture on the TV's screen (device.Screenshotter). Protected video is black in it.
func (d *Driver) Shot(ctx context.Context) (*image.Shot, error) {
	var shot *image.Shot
	err := d.with(ctx, func(s *session) error {
		b, err := androidshell.Screencap(ctx, s.tv())
		shot = &image.Shot{Data: b}
		return err
	})
	if err != nil {
		return nil, err
	}
	return shot, nil
}

// CheckPeek is a connection: a TV that asks whether to allow this computer does so before a window opens
// (device.PeekChecker).
func (d *Driver) CheckPeek(ctx context.Context) error {
	return d.with(ctx, func(*session) error { return nil })
}
