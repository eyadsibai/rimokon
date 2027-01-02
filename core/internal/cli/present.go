package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/eyadsibai/rimokon/core/internal/caster"
	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
)

// present intentionally takes the full saved TV names in its own arguments.
// No default, prefix, environment address, or locating driver selects a TV.
func (b *beam) present(ctx context.Context, args []string, settings *config.Dict) (code int) {
	defer func() {
		if code != 0 {
			b.logErr = "presentation failed"
		}
	}()
	if word, asJSON := presentWord(args); word != "" && !b.explicitTVSet {
		return b.presentTurn(ctx, word, asJSON)
	}
	if b.explicitTVSet || len(args) != 2 || args[0] == "" || strings.HasPrefix(args[0], "-") || args[1] == "" {
		fmt.Fprintf(b.stderr, "%s: usage: rimokon present <exact TV name>[,<another>...] <folder of photos, PDF or slides>\n"+
			"       rimokon present next|prev|<page number>|stop|status [--json]\n", naming.Command())
		return 2
	}
	var tvs []caster.PresentationTV
	var confs []device.Config
	for _, name := range strings.Split(args[0], ",") {
		tv, err := config.ResolveTV("="+name, settings)
		if err != nil {
			fmt.Fprintf(b.stderr, "%s: %v\n", naming.Command(), err)
			return 2
		}
		if tv == nil || tv.Value("name") != name {
			return b.die("select a saved TV by its full name")
		}
		if slices.ContainsFunc(tvs, func(t caster.PresentationTV) bool { return t.Name == name }) {
			return b.die("name each TV once")
		}
		host, kind := tv.Value("host"), cmp.Or(tv.Value("kind"), config.DefaultKind)
		c := &command{beam: b, tv: name, kind: kind}
		if !device.Has(kind) || !device.About(kind).Casts() {
			return c.usage("this TV cannot receive a presentation over DLNA or Cast")
		}
		if host == "" {
			return c.die("the selected TV needs a configured host")
		}
		useCast := device.UsesGoogleCast(kind, tv.Value("cast"))
		tvs = append(tvs, caster.PresentationTV{Name: name, Host: host, Cast: useCast, Late: !useCast && device.About(kind).LatePlayer})
		if !useCast { // a Cast device comes on for what it gets
			confs = append(confs, tvConfig(name, tv))
		}
	}
	return b.stoppablyThen(ctx, holdForCleanUp, func(ctx context.Context) int {
		err := allOn(ctx, confs)
		if err == nil {
			err = caster.Present(ctx, tvs, args[1], os.Stdin, b.stdout)
		}
		if err != nil && ctx.Err() == nil {
			return b.die(err.Error())
		}
		if err != nil && !errors.Is(err, ctx.Err()) {
			return b.die(err.Error())
		}
		return 0
	})
}

// allOn is the error of the first of these TVs that says it's off: a page would go by unseen on it.
func allOn(ctx context.Context, confs []device.Config) error {
	off := make([]error, len(confs))
	var asked sync.WaitGroup
	for i, conf := range confs {
		asked.Add(1)
		go func() {
			defer asked.Done()
			if drv, err := device.Open(conf); err == nil {
				off[i] = device.PagePower(conf.Name, powerNow(ctx, drv, conf))
			}
		}()
	}
	asked.Wait()
	return cmp.Or(off...)
}

// presentWord is what's asked of the presentation that runs already, or "".
func presentWord(args []string) (word string, asJSON bool) {
	if len(args) == 2 && args[0] == "status" && args[1] == "--json" {
		return "status", true
	}
	if len(args) != 1 {
		return "", false
	}
	if _, err := strconv.Atoi(args[0]); err == nil || slices.Contains([]string{"next", "prev", "stop", "status"}, args[0]) {
		return args[0], false
	}
	return "", false
}

// presentationNow is the presentation there is, with no pages when there's none.
func presentationNow(ctx context.Context) (caster.PresentationState, error) {
	state, err := caster.ControlPresentation(ctx, "status")
	if errors.Is(err, caster.ErrNoPresentation) {
		err = nil
	}
	return state, err
}

func (b *beam) presentTurn(ctx context.Context, word string, asJSON bool) int {
	ask := func(ctx context.Context) (caster.PresentationState, error) {
		return caster.ControlPresentation(ctx, word)
	}
	if word == "status" {
		ask = presentationNow
	}
	state, err := ask(ctx)
	if err != nil {
		return b.die(err.Error())
	}
	switch {
	case asJSON:
		text, err := json.Marshal(state)
		if err != nil {
			return b.die(err.Error())
		}
		fmt.Fprintln(b.stdout, string(text))
	case word == "stop":
	case state.Pages == 0:
		fmt.Fprintln(b.stdout, caster.ErrNoPresentation)
	case state.Said != "":
		fmt.Fprintln(b.stdout, state.Said)
	default:
		fmt.Fprintf(b.stdout, "Page %d/%d\n", state.Page, state.Pages)
	}
	return 0
}
