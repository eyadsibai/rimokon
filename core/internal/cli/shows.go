package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/schedule"
	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/exitcode"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
	"github.com/eyadsibai/rimokon/core/internal/shared/shows"
	"github.com/eyadsibai/rimokon/core/internal/shared/term"
)

const showsUsage = "usage: rimokon shows [add NAME [--kind movie|series|episode] | remove NAME]"
const showUsage = "usage: rimokon show NAME  (see rimokon shows)"

func (b *rimokon) shows(args []string) int {
	if len(args) > 0 && args[0] == "add" && len(args) != 2 && !(len(args) == 4 && args[2] == "--kind") {
		return b.usage(showsUsage + "; paste the link when asked, never on the command line")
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
			return b.usage("use up to 64 lowercase or Arabic letters, digits and underscores for the button name")
		}
		if len(args) == 4 {
			kind = args[3]
			if kind != "movie" && kind != "series" && kind != "episode" {
				return b.usage(showsUsage)
			}
		}
		if err := b.untilStopped(context.Background(), func(ctx context.Context) error { return b.addShow(ctx, name, kind) }); err != nil {
			return b.failed(err)
		}
		fmt.Fprintf(b.stdout, "saved %s\n", name)
	case len(args) == 2 && args[0] == "remove":
		if err := config.RemoveShow(args[1]); err != nil {
			return b.failed(err)
		}
		fmt.Fprintf(b.stdout, "removed %s\n", args[1])
	default:
		return b.usage(showsUsage)
	}
	return 0
}

// addShow asks for a show's link, and saves what it names.
func (b *rimokon) addShow(ctx context.Context, name, kind string) error {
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
func (b *rimokon) askShowKind(ctx context.Context, s shows.Title) (shows.Title, error) {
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
	return s, exitcode.Wrong("there's no such kind; nothing is saved")
}

func (b *rimokon) namedShow(args []string) (shows.Title, error) {
	if len(args) != 1 {
		return shows.Title{}, errors.New(showUsage)
	}
	t, ok := config.Show(b.settings, args[0])
	if !ok {
		return shows.Title{}, exitcode.Wrong("no such saved show; see rimokon shows")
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
		why = "If it's a " + kind + ", remove the button and save it again with --kind " + kind + ", and Rimokon asks this TV for it."
	}
	return "Opening " + s.Service + ". Choose the title there. " + why
}

func (c *command) show(ctx context.Context, args []string) int {
	s, err := c.namedShow(args)
	if err != nil {
		return c.say(err)
	}
	return c.openShow(ctx, s)
}

// openBound opens the app or the saved show of a reviewed plan on exactly this saved TV, as its button does.
// Nobody is at a terminal: it says nothing, but to warn that a startup volume couldn't be set, and the TV never
// asks whether to let Rimokon in. settings has the apps' startup volumes (nil: none is set).
func openBound(ctx context.Context, settings, tv *config.Dict, a schedule.Action, warn io.Writer) error {
	cfg := tvConfig(tv.Value("name"), tv)
	drv, err := boundTV(cfg)
	if err != nil {
		return err
	}
	c := &command{rimokon: &rimokon{settings: settings, stdout: io.Discard, stderr: io.Discard, warn: warn, logAs: "-"}, drv: drv, tv: cfg.Name, kind: cfg.Kind}
	ctx = pair.ByItself(ctx)
	code := 0
	if a.Command == "show" {
		code = c.openShow(ctx, shows.Title{Service: a.App, ID: a.Text})
	} else {
		code = c.openOnly(ctx, apps.Find(a.App), "")
	}
	switch {
	case c.endBy != 0: // as it waited for the TV to turn on
		return gotSignal{c.endBy}
	case code != 0:
		return errors.New("the app didn't open")
	}
	return nil
}

// bindShow is a saved show in a reviewed plan. It has the title too: another one that's saved under the same
// name later isn't what was reviewed.
func bindShow(s *config.Dict, to schedule.Selection, name string) (schedule.Action, error) {
	title, ok := config.Show(s, name)
	if !ok {
		return schedule.Action{}, errors.New("choose an exact saved show name")
	}
	d, err := exactDevice(s, to)
	if err != nil {
		return schedule.Action{}, err
	}
	if to.Type != "tv" || !opensService(d.Value("kind"), apps.Find(title.Service)) {
		return schedule.Action{}, errors.New("the TV has no known app for the saved show")
	}
	return schedule.Action{Target: targetOf(d, to), Command: "show", App: title.Service, Text: title.ID}, nil
}

// opensService says whether this kind of TV may have the service's app: by an ID that Rimokon knows, or by
// its name in the TV's own list.
func opensService(kind string, a *apps.App) bool {
	about := device.About(kind)
	return a != nil && about.OpensApps && (len(a.IDs(kind)) > 0 || about.ListsApps)
}

// connectOn is connect to a TV that's on, for a saved show: one that's off is turned on first, as for a YouTube video.
func (c *command) connectOn(ctx context.Context) (device.Session, int) {
	drv, ok := c.drv.(device.OnConnector)
	if !ok {
		return c.connect(ctx, c.stderr)
	}
	tv, err := c.openBy(ctx, c.stderr, func(ctx context.Context) (device.Session, error) {
		return drv.ConnectOn(ctx, device.PairIfNeeded, c.turningOn)
	})
	if err != nil {
		return nil, c.say(err)
	}
	return tv, 0
}

// turningOn says that the TV is being turned on. Once: one that was off can answer in standby first, and is woken from
// that too.
func (c *command) turningOn(line string) {
	if !c.woke {
		fmt.Fprintln(c.stdout, line)
	}
	c.woke = true
}

func (c *command) openShow(ctx context.Context, s shows.Title) int {
	a := apps.Find(s.Service)
	if !opensService(c.kind, a) {
		return c.usage("this TV has no known app for " + s.Service)
	}
	if notice := whyOnlyApp(s, c.kind); notice != "" {
		return c.openOnly(ctx, a, notice)
	}
	if w, ok := c.drv.(device.Prompter); ok {
		w.PromptTo(c.stderr)
	}
	var err error
	if opener, ok := c.drv.(device.PreparedShowOpener); ok {
		err = opener.OpenShowPrepared(ctx, s, c.appWithStartupVolume)
	} else if p, ok := c.drv.(device.YouTubePlayer); ok && s.Clip() {
		if code := c.wakeForApp(ctx); code != 0 {
			return code
		}
		// Not through rimokon youtube, which has no startup volume, and takes an ID like -abc for an option
		said := false
		if err := c.appWithStartupVolume(ctx, nil, device.App{ID: a.IDs(c.kind)[0], Name: s.Service}, func(ctx context.Context) error {
			return p.PlayYouTube(ctx, s.ID, func(line string) { said = true; fmt.Fprintln(c.stdout, line) })
		}); err != nil {
			return c.say(err)
		}
		if said {
			return 0
		}
	} else {
		tv, code := c.connectOn(ctx)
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

// openOnly opens this app, and no other: rimokon app also takes an app with the words in its name, and a button
// mustn't open "Shahid Extras" when Shahid isn't there. It says notice, which a saved show has.
func (c *command) openOnly(ctx context.Context, a *apps.App, notice string) int {
	if _, ok := c.drv.(device.AppOpener); ok { // it opens the package Rimokon knows, and no other
		return c.launchApp(ctx, []string{a.Label}, notice)
	}
	connect := c.connectOn
	if notice == "" {
		connect = func(ctx context.Context) (device.Session, int) { return c.connect(ctx, c.stderr) }
	}
	tv, code := connect(ctx)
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
	if _, never := unsupported(err); never {
		return c.usage("this TV can't list its apps, so Rimokon can't find " + a.Label + " on it; open it with the TV's own remote")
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
