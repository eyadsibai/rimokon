package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// The TV's apps, inputs and keys: rimokon app, close, input and key. Like every command, each checks
// its arguments before it connects to the TV.

// gone is the exit code of a request that failed: one the TV refused or didn't answer as
// "<name> failed: ...", anything else (a lost connection) in its own words.
func (c *command) gone(name string, err error) int {
	if errors.Is(err, device.ErrRefused) || errors.Is(err, device.ErrNoAnswer) {
		return c.failed(name, err)
	}
	return c.say(err)
}

// ljust is f"{s:<n}": s padded with spaces to n characters.
func ljust(s string, n int) string {
	if k := len([]rune(s)); k < n {
		return s + strings.Repeat(" ", n-k)
	}
	return s
}

// label is how to name an app or input to the user: the driver's way, or the name the
// TV lists it under (the last with that id), or its id.
func label(s device.Session, id string, apps []device.App) string {
	if l, ok := s.(device.AppLabeler); ok {
		return textfmt.Printable(l.AppLabel(id, apps))
	}
	for i := len(apps) - 1; i >= 0; i-- {
		if apps[i].ID == id {
			if apps[i].Name != "" {
				return apps[i].Name
			}
			break
		}
	}
	return textfmt.Printable(id)
}

// listApps is rimokon app with no name: the TV's apps by name, as lgtv apps listed them.
// With guess, a TV that didn't list them lists the ones Rimokon knows instead (appsOrKnown).
func (c *command) listApps(ctx context.Context, s device.Session, name string, guess bool) int {
	var apps []device.App
	var why, err error
	if guess {
		apps, _, why, err = c.appsOrKnown(ctx, s)
	} else {
		apps, err = s.Apps(ctx)
	}
	if err != nil {
		return c.gone(name, err)
	}
	for _, a := range apps {
		fmt.Fprintf(c.stdout, "%s %s\n", ljust(a.Name, 28), textfmt.Printable(a.ID))
	}
	c.sayKnown(why)
	return 0
}

// appsOrKnown is the TV's list of apps, or when it gave none the apps that Rimokon knows for its kind
// (device.FallbackApps; listed is false). why is the reason, unless it's that such a TV never lists them.
func (c *command) appsOrKnown(ctx context.Context, s device.Session) (apps []device.App, listed bool, why, err error) {
	if apps, err = s.Apps(ctx); err == nil {
		return apps, true, nil, nil
	}
	f, ok := s.(device.FallbackApps)
	if !ok {
		return nil, false, nil, err
	}
	known, ok := f.FallbackApps(err)
	if !ok {
		return nil, false, nil, err
	}
	if _, never := unsupported(err); !never {
		why = err
	}
	return known, false, why, nil
}

// sayKnown says, under a list of the apps that Rimokon knows, why it isn't the TV's own.
func (c *command) sayKnown(why error) {
	if why != nil {
		say(c.stderr, why, c.calledIn(why))
		say(c.stderr, "these are the apps that Rimokon knows, not the TV's own list", c.called())
	}
}

// allApps says whether rimokon apps' arguments ask for every app on the TV: --all, with
// --json or not, and nothing else. The dispatcher reports invalid combinations.
func allApps(args []string) bool {
	all := false
	for _, a := range args {
		switch a {
		case "--all":
			all = true
		case "--json":
		default:
			return false
		}
	}
	return all
}

// appsAll is rimokon apps --all: every app on the TV, as rimokon app with no name lists them,
// or with --json as [{"id", "title"}], as jq prints it.
func (c *command) appsAll(ctx context.Context, asJSON bool) int {
	print := func(apps []device.App) {
		list := []any{}
		for _, a := range apps {
			list = append(list, jsonv.NewObject().Set("id", a.ID).Set("title", a.Name))
		}
		fmt.Fprint(c.stdout, jqDump(list))
	}
	if l, ok := c.drv.(device.AppLister); ok {
		return c.driverApps(ctx, l, asJSON, print)
	}
	s, code := c.connect(ctx, c.stderr)
	if code != 0 {
		return code
	}
	defer s.Close()
	if !asJSON {
		return c.listApps(ctx, s, "apps", false)
	}
	apps, err := s.Apps(ctx)
	if err != nil {
		return c.gone("apps", err)
	}
	print(apps)
	return 0
}

// findApp is the app best matching the words: an id or name exactly (any case),
// then a name containing the words, then a single dotted id (which the list
// may omit), then an id containing the words. apps is the list if asked already. code is
// the exit code when there's none (said already).
func (c *command) findApp(ctx context.Context, s device.Session, name string, words []string, apps []device.App) (app device.App, code int) {
	literal := strings.Join(words, " ")
	q := textfmt.Lower(literal)
	if textfmt.Strip(q) == "" {
		return app, c.usage("no app named; see: " + tvCommand + " apps")
	}
	if screens, ok := s.(device.SystemScreens); ok {
		if a, found := screens.SystemScreen(literal); found {
			return a, 0
		}
	}
	if apps == nil {
		var err error
		if apps, err = s.Apps(ctx); err != nil {
			return app, c.gone(name, err)
		}
	}
	for _, a := range apps {
		if textfmt.Lower(a.ID) == q || textfmt.Lower(a.Name) == q {
			return a, 0
		}
	}
	for _, a := range apps {
		if strings.Contains(textfmt.Lower(a.Name), q) {
			return a, 0
		}
	}
	if strings.Contains(literal, ".") && !strings.Contains(literal, " ") {
		return device.App{ID: literal, Name: label(s, literal, apps)}, 0
	}
	for _, a := range apps {
		if strings.Contains(textfmt.Lower(a.ID), q) {
			return a, 0
		}
	}
	return app, c.die(fmt.Sprintf("no app matching %s; see: %s apps", textfmt.Repr(q), tvCommand))
}

// appParams takes --params JSON out of args: the object to open the app with (nil when
// it's empty), and ok false when it isn't JSON. lgtv sent any JSON that wasn't empty; an
// app takes an object, so rimokon refuses anything else, with lgtv's own words for it.
func appParams(args []string) (rest []string, params device.Params, ok bool) {
	for i, a := range args {
		if a != "--params" {
			continue
		}
		if i+1 >= len(args) {
			return nil, nil, false
		}
		v, err := jsonv.Load([]byte(args[i+1]))
		if err != nil {
			return nil, nil, false
		}
		rest = append(append([]string(nil), args[:i]...), args[i+2:]...)
		if !jsonv.Truthy(v) {
			return rest, nil, true
		}
		o, isObject := v.(*jsonv.Object)
		if !isObject {
			return nil, nil, false
		}
		params = device.Params{}
		for _, k := range o.Keys {
			params[k] = json.RawMessage(jsonv.Dumps(o.Vals[k], true)) // as written: 1.0 stays 1.0
		}
		return rest, params, true
	}
	return args, nil, true
}

// app is rimokon app <name|id> [--params JSON]: open an app (with no name, list them).
func (c *command) app(ctx context.Context, args []string) int {
	return c.launchApp(ctx, args, "")
}

// A saved show gives a single, more specific explanation on an app-only TV.
func (c *command) launchApp(ctx context.Context, args []string, notice string) int {
	if o, ok := c.drv.(device.AppOpener); ok {
		code := c.openApp(ctx, o, args)
		if code == 0 && notice != "" {
			fmt.Fprintln(c.stdout, notice)
		}
		return code
	}
	list := len(args) == 0
	args, params, ok := appParams(args)
	if !ok {
		return c.usage(`--params needs a JSON object, e.g. --params '{"key": 1}'`)
	}
	if len(args) == 0 && !list { // an empty name would match the first app installed
		return c.usage(c.wording().usage("app"))
	}
	s, code := c.connect(ctx, c.stderr)
	if code != 0 {
		return code
	}
	defer s.Close()
	if list {
		return c.listApps(ctx, s, "app", true)
	}
	if _, no := s.(device.NoLaunchParams); no && params != nil { // said before anything asks the TV
		return c.say(device.Unsupported("open an app with --params"))
	}
	var a device.App
	if r, ok := s.(device.AppResolver); ok { // the driver's own way of finding it
		if textfmt.Strip(strings.Join(args, " ")) == "" { // as findApp says it
			return c.usage("no app named; see: " + tvCommand + " apps")
		}
		if code := c.wakeForApp(ctx); code != 0 {
			return code
		}
		var err error
		if a, err = r.Resolve(ctx, args); err != nil {
			return c.gone("app", err)
		}
	} else {
		var code int
		if a, code = c.findApp(ctx, s, "app", args, nil); code != 0 {
			return code
		}
	}
	return c.startApp(ctx, s, a, params, notice)
}

// wakeForApp turns on a TV that's off, if its driver does that before an app (Samsung).
func (c *command) wakeForApp(ctx context.Context) int {
	prep, ok := c.drv.(device.AppLaunchPreparer)
	if !ok {
		return 0
	}
	waking, catching := untilSignal(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer catching.stop()
	err := prep.PrepareAppLaunch(waking, func(line string) { fmt.Fprintln(c.stdout, line) })
	catching.last()
	if waking.Err() != nil {
		return c.stopped(waking)
	}
	if err != nil {
		return c.gone("app", err)
	}
	return 0
}

func (c *command) startApp(ctx context.Context, s device.Session, a device.App, params device.Params, notice string) int {
	if err := c.appWithStartupVolume(ctx, s, a, func(ctx context.Context) error {
		return s.Launch(ctx, a, params)
	}); err != nil {
		return c.gone("app", err)
	}
	if notice != "" {
		fmt.Fprintln(c.stdout, notice)
	} else {
		fmt.Fprintf(c.stdout, "launched %s\n", a.Name)
	}
	return 0
}

// openApp is rimokon app <name|package|link> on a TV whose driver finds the app and opens it
// itself (device.AppOpener, Android TV). --params is refused before anything else (none of
// these TVs opens an app with parameters). Nothing is printed once it opens.
func (c *command) openApp(ctx context.Context, o device.AppOpener, args []string) int {
	args, params, ok := appParams(args)
	if !ok {
		return c.usage(`--params needs a JSON object, e.g. --params '{"key": 1}'`)
	}
	if params != nil {
		return c.say(device.Unsupported("open an app with --params"))
	}
	if len(args) == 0 {
		return c.usage(c.wording().usage("app"))
	}
	if w, ok := c.drv.(device.Prompter); ok {
		w.PromptTo(c.stderr)
	}
	var err error
	if p, ok := o.(device.PreparedAppOpener); ok {
		err = p.OpenAppPrepared(ctx, args, c.appWithStartupVolume)
	} else {
		err = o.OpenApp(ctx, args)
	}
	if err != nil {
		return c.say(err)
	}
	return 0
}

// onScreen is the app on the screen of the TV at host, or "" when it won't say or doesn't answer
// within 2 s: close asks it on the side, and mustn't stall or fail over it.
func onScreen(ctx context.Context, host string, s device.Session) (string, error) {
	ctx, cancel := route.WithTimeout(ctx, host, 2*time.Second)
	defer cancel()
	a, err := s.Foreground(ctx)
	if errors.Is(err, device.ErrRefused) || errors.Is(err, device.ErrNoAnswer) {
		return "", nil
	}
	return a.ID, err
}

// closeApp is rimokon close [--home] <name|id>: close an app, and when it was on screen, go
// back to what was on before rimokon opened it (--home: stay on the Home screen).
func (c *command) closeApp(ctx context.Context, args []string) int {
	home := false
	words := slices.DeleteFunc(slices.Clone(args), func(a string) bool {
		home = home || a == "--home"
		return a == "--home"
	})
	if len(words) == 0 || slices.ContainsFunc(words, isOption) {
		return c.usage(c.wording().usage("close"))
	}
	if a, ok := c.drv.(device.AppCloser); ok {
		closed, err := a.CloseApp(ctx, args)
		if err != nil {
			return c.say(err)
		}
		fmt.Fprintf(c.stdout, "closed %s\n", closed)
		return 0
	}
	s, code := c.connect(ctx, c.stderr)
	if code != 0 {
		return code
	}
	defer s.Close()
	if screens, ok := s.(device.SystemScreens); ok {
		if a, found := screens.SystemScreen(strings.Join(words, " ")); found {
			msg, err := screens.LeaveScreen(ctx, a, home)
			if err != nil {
				return c.gone("close", err)
			}
			fmt.Fprintln(c.stdout, msg)
			return 0
		}
	}
	apps, err := s.Apps(ctx)
	if err != nil {
		return c.gone("close", err)
	}
	if apps == nil {
		apps = []device.App{}
	}
	a, code := c.findApp(ctx, s, "close", words, apps)
	if code != 0 {
		return code
	}
	was, err := onScreen(ctx, c.drv.Info().Host, s)
	if err != nil {
		return c.gone("close", err)
	}
	if err := s.Quit(ctx, a); err != nil {
		return c.gone("close", err)
	}
	fmt.Fprintf(c.stdout, "closed %s\n", a.Name)
	r, ok := s.(device.Recaller)
	if !ok {
		return 0
	}
	prev := r.Recall(a)
	// The TV shows its Home screen when the app on screen closes; one closed in the
	// background changes nothing
	if home || was != a.ID || prev == "" || prev == a.ID {
		return 0
	}
	name := label(s, prev, apps)
	goBack := func() error {
		for i := 0; i < 12; i++ { // let the close land first (about 2 s at most)
			fg, err := onScreen(ctx, c.drv.Info().Host, s)
			if err != nil {
				return err
			}
			if fg != a.ID {
				break
			}
			time.Sleep(150 * time.Millisecond)
		}
		return r.Reopen(ctx, prev)
	}
	if err := goBack(); err != nil { // the close worked; going back is a bonus
		why := err.Error()
		if errors.Is(err, device.ErrNoAnswer) {
			why = "TimeoutError" // what lgtv said
		} else if why == "" {
			why = "RuntimeError"
		}
		say(c.stderr, fmt.Sprintf("couldn't go back to %s (%s); the TV stays where it went", name, why), c.called())
		return 0
	}
	fmt.Fprintf(c.stdout, "back to %s\n", name)
	return 0
}

// isOption says whether a word is written as an option: no app or input has a name like that.
func isOption(word string) bool { return strings.HasPrefix(word, "--") }

// input is rimokon input [<n|name>]: list the inputs, or switch to one (a number is HDMI n).
// A TV that can only be switched to this computer (device.ActiveSourcer) is switched to it.
func (c *command) input(ctx context.Context, args []string) int {
	listJSON := len(args) == 1 && args[0] == "--json"
	exact := len(args) == 2 && args[0] == "--exact"
	if !listJSON && !exact && len(args) > 0 {
		if slices.ContainsFunc(args, isOption) {
			return c.usage(c.wording().usage("input"))
		}
		args = []string{strings.Join(args, " ")} // a name may be given as it's read: HDMI 2, Living Room
		if n, ok := textfmt.Int(args[0]); ok && textfmt.IsDigits(args[0]) {
			args[0] = n.String() // 04 and ٤ are 4
		}
	}
	if tvKind(c.kind).InputNumbers {
		if listJSON || exact {
			return c.cantDo("list and select inputs by ID")
		}
		if len(args) > 0 && !textfmt.IsDigits(args[0]) {
			return c.usage(c.wording().usage("input"))
		}
	}
	if a, ok := c.drv.(device.ActiveSourcer); ok {
		if listJSON || exact {
			return c.cantDo("list and select inputs by ID")
		}
		msg, err := a.ActiveSource(ctx, args)
		if err != nil {
			return c.failed("input", err)
		}
		fmt.Fprintln(c.stdout, msg)
		return 0
	}
	s, code := c.connect(ctx, c.stderr)
	if code != 0 {
		return code
	}
	defer s.Close()
	inputs, err := s.Inputs(ctx)
	if _, cant := unsupported(err); cant {
		if listJSON || exact {
			return c.cantDo("list and select inputs by ID")
		}
		return c.inputUnlisted(ctx, s, args, err)
	}
	if err != nil {
		return c.gone("input", err)
	}
	if listJSON {
		rows := []any{}
		for _, in := range inputs {
			rows = append(rows, jsonv.NewObject().Set("id", in.ID).Set("label", in.Label).Set("connected", in.Connected))
		}
		fmt.Fprint(c.stdout, jqDump(rows))
		return 0
	}
	if len(args) == 0 {
		for _, in := range inputs {
			mark := ""
			if !in.Connected {
				mark = "   (nothing connected)"
			}
			fmt.Fprintf(c.stdout, "%s %s%s\n", ljust(textfmt.Printable(in.ID), 12), in.Label, mark)
		}
		return 0
	}
	q := args[0]
	if exact {
		q = args[1]
	}
	want := q
	if !exact && textfmt.IsDigits(q) {
		want = "HDMI_" + q
	}
	// An exact input ID wins even if an earlier input's label contains the query.
	index := slices.IndexFunc(inputs, func(in device.Input) bool {
		if exact {
			return in.ID == want
		}
		return textfmt.Lower(in.ID) == textfmt.Lower(want)
	})
	if index < 0 && !exact {
		index = slices.IndexFunc(inputs, func(in device.Input) bool { return strings.Contains(textfmt.Lower(in.Label), textfmt.Lower(q)) })
	}
	if index < 0 {
		return c.die(fmt.Sprintf("no input matching %s; see: %s input", textfmt.Repr(q), tvCommand))
	}
	in := inputs[index]
	if err := s.SetInput(ctx, in); err != nil {
		return c.gone("input", err)
	}
	fmt.Fprintf(c.stdout, "switched to %s (%s)\n", textfmt.Printable(in.ID), in.Label)
	return 0
}

// inputUnlisted is rimokon input on a TV that can't list its inputs (cant says so): with no
// argument, its own menu of them, if it has one (device.InputMenu); with a number, HDMI
// that number, quietly, as samsungtv input did; anything else is the usage.
func (c *command) inputUnlisted(ctx context.Context, s device.Session, args []string, cant error) int {
	if len(args) == 0 {
		m, ok := s.(device.InputMenu)
		if !ok {
			return c.say(cant)
		}
		if err := m.InputMenu(ctx); err != nil {
			return c.gone("input", err)
		}
		return 0
	}
	if !textfmt.IsDigits(args[0]) {
		return c.usage(c.wording().usage("input"))
	}
	if err := s.SetInput(ctx, device.Input{ID: "HDMI_" + args[0], Label: "HDMI " + args[0]}); err != nil {
		return c.gone("input", err)
	}
	return 0
}

// key is rimokon key <name>...: press remote keys, a moment apart. A driver that can
// (device.KeyChecker) checks every name before any is sent.
func (c *command) key(ctx context.Context, args []string) int {
	if len(args) != 0 && args[0] == "--hold" {
		return c.holdKey(ctx, args[1:])
	}
	if len(args) == 0 {
		return c.usage(c.wording().usage("key"))
	}
	if slices.ContainsFunc(args, isOption) { // --hold goes first
		return c.usage(c.wording().usage("key --hold"))
	}
	if k, ok := c.drv.(device.KeyChecker); ok {
		keys := make([]device.Key, len(args))
		for i, a := range args {
			keys[i] = device.Key(a)
		}
		if err := k.CheckKeys(keys); err != nil {
			return c.usage(err.Error())
		}
	}
	c.pressed(args...)
	s, code := c.connect(ctx, c.stderr)
	if code != 0 {
		return code
	}
	defer s.Close()
	_, paced := s.(device.KeyPacer)
	for _, k := range args {
		if err := s.Key(ctx, device.Key(k)); err != nil {
			return c.gone("key", err)
		}
		if !paced { // lgtv waited 0.15 s after each key, the last too
			time.Sleep(150 * time.Millisecond)
		}
	}
	return 0
}

func (c *command) holdKey(ctx context.Context, args []string) int {
	usage := c.wording().usage("key --hold")
	if len(args) != 2 || strings.TrimSpace(args[1]) == "" {
		return c.usage(usage)
	}
	duration, err := time.ParseDuration(args[0])
	if err != nil || duration <= 0 || duration > 30*time.Second {
		return c.usage(usage)
	}
	holder, ok := c.drv.(device.KeyHolder)
	if !ok {
		return c.say(device.Unsupported("hold a remote key"))
	}
	if k, ok := c.drv.(device.KeyChecker); ok { // as rimokon key: a key the TV hasn't is never pressed
		if err := k.CheckKeys([]device.Key{device.Key(args[1])}); err != nil {
			return c.usage(err.Error())
		}
	}
	// The first signal ends the hold, and the next ones wait until the key is up: a key left
	// pressed keeps repeating on the TV. One Ctrl-C can come twice (from the terminal's process
	// group and from a parent that passes it on), and the second, at SIGINT's default, used to
	// end rimokon before the release (#413). The release is a message or two, each with its own limit,
	// and closing waits a second at most; rimokon still ends by the signal then.
	ctx, catching := untilSignalWithCleanUp(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer catching.stop()
	err = holder.HoldKey(ctx, device.Key(args[1]), duration)
	catching.last()
	if ctx.Err() != nil {
		if errors.Is(err, device.ErrStillHeld) { // that's to be known all the same
			c.gone("key", err)
		}
		return c.stopped(ctx)
	}
	if err != nil {
		return c.gone("key", err)
	}
	return 0
}
