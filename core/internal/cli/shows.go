package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/shows"
	"github.com/eyadsibai/rimokon/core/internal/shared/term"
)

const showsUsage = "usage: rimokon shows [add NAME [--kind movie|series|episode] | remove NAME]"
const showUsage = "usage: rimokon show NAME  (see rimokon shows)"

func (b *beam) shows(args []string) int {
	if len(args) > 0 && args[0] == "add" && len(args) != 2 && !(len(args) == 4 && args[2] == "--kind") {
		return b.showMistake(showsUsage + "; paste the link when asked, never on the command line")
	}
	if err := b.localSettings(); err != nil {
		return b.failed(err)
	}
	switch {
	case len(args) == 0:
		for _, name := range config.ShowNames(b.settings) {
			s, _ := config.Show(b.settings, name)
			fmt.Fprintf(b.stdout, "%s  %s\n", name, s.Service)
		}
	case args[0] == "add":
		name, kind := args[1], ""
		if !config.ShowName(name) {
			return b.showMistake("use up to 64 lowercase or Arabic letters, digits and underscores for the button name")
		}
		if len(args) == 4 {
			kind = args[3]
			if kind != "movie" && kind != "series" && kind != "episode" {
				return b.showMistake(showsUsage)
			}
		}
		err := b.untilStopped(context.Background(), func(ctx context.Context) error { return b.addShow(ctx, name, kind) })
		var code stopped
		if errors.As(err, &code) {
			return int(code)
		}
		if err != nil {
			return b.die(err.Error())
		}
		fmt.Fprintf(b.stdout, "saved %s\n", name)
	case len(args) == 2 && args[0] == "remove":
		if err := config.RemoveShow(args[1]); err != nil {
			return b.die(err.Error())
		}
		fmt.Fprintf(b.stdout, "removed %s\n", args[1])
	default:
		return b.showMistake(showsUsage)
	}
	return 0
}

// showMistake says what's wrong with the command itself.
func (b *beam) showMistake(msg string) int {
	b.die(msg)
	return 2
}

// addShow asks for a show's link, and saves what it names.
func (b *beam) addShow(ctx context.Context, name, kind string) error {
	if err := config.ShowAddable(b.settings, name); err != nil { // before asking for anything
		return err
	}
	link, err := b.answerThat(ctx, "Paste the show's link (hidden): ", true, func(line string) string {
		if _, err := shows.Parse(line, kind); errors.Is(err, shows.ErrNoLink) {
			return "There's no link in that line. "
		}
		return ""
	})
	if err != nil {
		return errCancelled
	}
	s, err := shows.Parse(link, kind)
	if err != nil {
		return err
	}
	if _, e := term.Get(os.Stdin.Fd()); e == nil { // there's somebody to ask
		if s, err = b.askShowKind(ctx, s); err != nil {
			return err
		}
	}
	return config.AddShow(name, s)
}

// askShowKind asks what a title is, when its link doesn't say it and a TV may have to know.
func (b *beam) askShowKind(ctx context.Context, s shows.Title) (shows.Title, error) {
	kinds := s.Kinds()
	if len(kinds) == 0 {
		return s, nil
	}
	word := func(line string) string { return strings.ToLower(strings.TrimSpace(line)) }
	line, err := b.answerThat(ctx, s.Service+" kind ("+config.OneOf(kinds)+"; Enter if unsure): ", false, func(line string) string {
		if k := word(line); k != "" && !slices.Contains(kinds, k) {
			return "There's no such kind. "
		}
		return ""
	})
	switch k := word(line); {
	case err != nil:
		return s, errCancelled
	case k == "":
		return s, nil
	case slices.Contains(kinds, k):
		return s.As(k), nil
	}
	return s, errors.New("there's no such kind; nothing is saved")
}

func (b *beam) namedShow(args []string) (shows.Title, error) {
	if len(args) != 1 {
		return shows.Title{}, errors.New(showUsage)
	}
	t, ok := config.Show(b.settings, args[0])
	if !ok {
		return shows.Title{}, errors.New("no such saved show; see rimokon shows")
	}
	return t, nil
}

// whyOnlyApp says why a show's app opens and not the show itself. Nobody knows that an app can't: only
// that Rimokon doesn't know how. Empty means that there's a way to ask this TV for the title, not that the
// TV will honour it.
func whyOnlyApp(s shows.Title, kind string) string {
	about := device.About(kind)
	asks := func(s shows.Title) bool { return about.TitleLink != nil && about.TitleLink(s) }
	if s.Clip() && about.YouTube || asks(s) {
		return ""
	}
	var missing []string // what the owner may have been unsure of
	for _, k := range s.Kinds() {
		if asks(s.As(k)) {
			missing = append(missing, k)
		}
	}
	why := "Rimokon doesn't know a way yet to open it directly on this TV."
	if kind := config.OneOf(missing); kind != "" {
		why = "If it's a " + kind + ", save it again with --kind " + kind + ", and Rimokon asks this TV for it."
	}
	return "Opening " + s.Service + ". Choose the title there. " + why
}

func (c *command) show(ctx context.Context, args []string) int {
	s, err := c.namedShow(args)
	if err != nil {
		return c.die(err.Error())
	}
	a := apps.Find(s.Service)
	if a == nil || !device.About(c.kind).OpensApps || (len(a.IDs(c.kind)) == 0 && !device.About(c.kind).ListsApps) {
		return c.die("this TV has no known app for " + s.Service)
	}
	if notice := whyOnlyApp(s, c.kind); notice != "" {
		if _, ok := c.drv.(device.AppOpener); ok { // it opens the package Beam knows, and no other
			return c.launchApp(ctx, []string{s.Service}, notice)
		}
		return c.openService(ctx, a, notice)
	}
	if w, ok := c.drv.(device.Prompter); ok {
		w.PromptTo(c.stderr)
	}
	if opener, ok := c.drv.(device.PreparedShowOpener); ok {
		err = opener.OpenShowPrepared(ctx, s, c.appWithStartupVolume)
	} else if p, ok := c.drv.(device.YouTubePlayer); ok && s.Service == "YouTube" {
		if code := c.wakeForApp(ctx); code != 0 {
			return code
		}
		// Not through beam youtube, which has no startup volume, and takes an ID like -abc for an option
		if err := c.appWithStartupVolume(ctx, nil, device.App{ID: a.IDs(c.kind)[0], Name: s.Service}, func(ctx context.Context) error {
			return p.PlayYouTube(ctx, s.ID, func(line string) { fmt.Fprintln(c.stdout, line) })
		}); err != nil {
			return c.say(err)
		}
		return 0
	} else {
		tv, code := c.connect(ctx, c.stderr)
		if code != 0 {
			return code
		}
		defer tv.Close()
		opener, ok := tv.(device.ShowOpener)
		if !ok {
			return c.cantDo("open a saved show")
		}
		app := device.App{ID: a.IDs(c.kind)[0], Name: s.Service}
		err = c.appWithStartupVolume(ctx, tv, app, func(ctx context.Context) error {
			return opener.OpenShow(ctx, s)
		})
	}
	if err != nil {
		return c.gone("show", err)
	}
	fmt.Fprintf(c.stdout, "Asked %s to open it.\n", s.Service)
	return 0
}

// openService opens a saved show's app, and no other: beam app also takes an app with the words in its
// name, and a button mustn't open "Shahid Extras" when Shahid isn't there.
func (c *command) openService(ctx context.Context, a *apps.App, notice string) int {
	tv, code := c.connect(ctx, c.stderr)
	if code != 0 {
		return code
	}
	defer tv.Close()
	if code := c.wakeForApp(ctx); code != 0 {
		return code
	}
	ids := a.IDs(c.kind)
	var found []device.App
	var err error
	if r, ok := tv.(device.AppResolver); ok && len(ids) > 0 { // some of these TVs don't list their apps
		found = make([]device.App, 1)
		found[0], err = r.Resolve(ctx, []string{a.Label})
	} else {
		found, err = tv.Apps(ctx)
	}
	if err != nil {
		return c.gone("app", err)
	}
	for _, app := range found {
		if app.ID != "" && (slices.Contains(ids, app.ID) || serviceName(a, app.Name)) {
			return c.startApp(ctx, tv, app, nil, notice)
		}
	}
	return c.die("this TV didn't list " + a.Label)
}

func serviceName(a *apps.App, label string) bool {
	for _, name := range a.Names() {
		if strings.EqualFold(name, label) {
			return true
		}
	}
	return false
}
