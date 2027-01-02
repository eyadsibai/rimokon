package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/py"
	"github.com/eyadsibai/rimokon/core/internal/schedule"
	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

const paletteUsage = "usage: rimokon palette [--json | --run ID [--confirm]]"

// Only these fields cross the window boundary. Keep addresses, app IDs and
// scene text in this process. The search field never supplies command words.
type paletteRow struct {
	ID           string   `json:"id"`
	Kind         string   `json:"kind"`
	Name         string   `json:"name"`
	Targets      []string `json:"targets"`
	Devices      []string `json:"devices"`
	Capabilities []string `json:"capabilities"`
	Revision     string   `json:"revision"`
	State        string   `json:"state,omitempty"`
	Service      string   `json:"service,omitempty"`  // a saved show's
	AppOnly      bool     `json:"app_only,omitempty"` // and whether only that opens
	Confirm      bool     `json:"confirm"`
	plan         schedule.Plan
}

func (b *beam) palette(ctx context.Context, args []string) int {
	if b.explicitTVSet || b.explicitSpSet {
		fmt.Fprintln(b.stderr, paletteUsage)
		return 2
	}
	if len(args) == 0 {
		return b.openWindow(ctx, "palette", nil)
	}
	listing := len(args) == 1 && args[0] == "--json"
	run := (len(args) == 2 || len(args) == 3 && args[2] == "--confirm") && args[0] == "--run"
	if !listing && !run {
		fmt.Fprintln(b.stderr, paletteUsage)
		return 2
	}
	settings, err := config.Settings()
	if err != nil {
		return b.failed(err)
	}
	rows := paletteRows(settings)
	if listing {
		if err := json.NewEncoder(b.stdout).Encode(rows); err != nil {
			return b.failed(err)
		}
		return 0
	}
	for _, row := range rows {
		if row.ID != args[1] {
			continue
		}
		if row.Confirm && len(args) != 3 {
			return b.die("confirm the scene for " + strings.Join(row.Targets, ", "))
		}
		if row.Kind == "room" {
			b.wantTV, b.windowKind = row.Name, scheduleDevice(settings, row.plan.Root).Value("kind")
			return b.openWindow(ctx, "remote", nil)
		}
		err := runPalettePlan(ctx, settings, row.plan)
		var stop gotSignal
		switch {
		case errors.As(err, &stop): // nothing is wrong with the TV then
			return b.stoppedBy(stop.sig)
		case err != nil:
			return b.die("couldn't run that action; check the selected devices and try again")
		}
		return 0
	}
	return b.die("the selection changed; reopen the palette and choose again")
}

// runPalettePlan runs a plan that was just made from these settings and the scenes as they are. The ID that
// was chosen says that it's the plan the person saw.
func runPalettePlan(ctx context.Context, s *config.Dict, plan schedule.Plan) error {
	if _, err := os.Stat(config.ConfigFile()); err != nil { // the rest is what Rimokon learned, not all there is
		return schedule.ErrUnavailable
	}
	return applyReviewed(ctx, s, plan, time.Now().Round(0).Add(2*time.Minute), time.Now, func(ctx context.Context, d *config.Dict, a schedule.Action) error {
		if a.Target.Type != "tv" {
			return runScheduleAction(ctx, d, a)
		}
		restore, err := chosenTVEnv(s, d)
		if err != nil {
			return err
		}
		defer restore()
		if a.Command == "app" || a.Command == "show" {
			return openBound(ctx, s, d, a)
		}
		return runBoundAction(ctx, d, a)
	})
}

// chosenTVEnv is onlyScheduledEnv for a TV and somebody who is there: what turns a TV on first does so here
// too. A timer's environment also holds back a wake packet, which goes to the whole network. Here that's as the
// person has it for every command: in the environment, or else in the settings s (exportEnvironment). The TV is
// pinned, so it isn't looked for either way.
func chosenTVEnv(s, d *config.Dict) (func(), error) {
	own := os.Getenv("BEAM_NO_DISCOVERY")
	if saved := s.Value("BEAM_NO_DISCOVERY"); saved != "" && (own == "" || own == "0") {
		own = saved
	}
	restore, err := onlyScheduledEnv(d, "tv")
	if err != nil {
		return nil, err
	}
	if err := os.Setenv("BEAM_NO_DISCOVERY", own); err != nil {
		restore()
		return nil, err
	}
	return restore, nil
}

// bindPaletteAction takes what a timer may do, and a saved show: here somebody has just chosen it.
func bindPaletteAction(s *config.Dict, to schedule.Selection, words []string) (schedule.Action, error) {
	if len(words) == 2 && words[0] == "show" {
		return bindShow(s, to, words[1])
	}
	return bindScheduleAction(s, to, words)
}

// The schedule compiler already binds exact names, expands nested scenes,
// and rejects arbitrary commands, links, cycles and unavailable capabilities.
// Never fall back to running a scene by name if that binding fails.
func paletteRows(s *config.Dict) []paletteRow {
	rows := []paletteRow{}
	names, tvs := config.TVs(s)
	speakers, byName := config.Speakers(s)
	scenes, _ := os.ReadDir(scenesDir())
	compile := func(root schedule.Selection, words ...string) (schedule.Plan, error) {
		return compileActions(s, root, words, bindPaletteAction)
	}
	add := func(r paletteRow, plan schedule.Plan, binding string) {
		r.plan = plan
		// Include the device's saved ports, identity and options as well as
		// the plan. Changing the default alone must not redirect a choice.
		hash := sha256.New()
		enc := json.NewEncoder(hash)
		_ = enc.Encode(plan)
		_ = enc.Encode(binding)
		targets := map[schedule.Selection]bool{}
		include := func(sel schedule.Selection) {
			if targets[sel] {
				return
			}
			targets[sel] = true
			r.Targets = append(r.Targets, sel.Name)
			r.Devices = append(r.Devices, sel.Type)
			d := tvs[sel.Name]
			if sel.Type == "speaker" {
				d = byName[sel.Name]
			}
			for _, key := range d.Keys() {
				_ = enc.Encode([2]string{key, d.Value(key)})
			}
		}
		if r.Kind == "room" {
			include(plan.Root)
			r.Capabilities = []string{"remote"}
		}
		for _, a := range plan.Actions {
			if !slices.Contains(r.Capabilities, a.Command) {
				r.Capabilities = append(r.Capabilities, a.Command)
			}
			include(schedule.Selection{Type: a.Target.Type, Name: a.Target.Name})
		}
		r.Confirm = len(targets) > 1
		r.Revision = fmt.Sprintf("%x", hash.Sum(nil))
		_ = enc.Encode(r)
		r.ID = fmt.Sprintf("%x", hash.Sum(nil))
		rows = append(rows, r)
	}
	for _, name := range names {
		tv := tvs[name]
		sel := schedule.Selection{Type: "tv", Name: name}
		if tv.Value("host") == "" || !device.Has(tv.Value("kind")) {
			continue
		}
		if device.About(tv.Value("kind")).Remote {
			add(paletteRow{Kind: "room", Name: name}, schedule.Plan{Root: sel}, "")
		}
		if !device.About(tv.Value("kind")).OpensApps {
			continue
		}
		listed, state := paletteList(tv)
		for _, app := range paletteApps(s, tv, listed, state) {
			if plan, err := compile(sel, "app", app.name); err == nil {
				add(paletteRow{Kind: "app", Name: app.name, State: state}, plan, app.id)
			}
		}
		for _, v := range showButtons(s, config.ShowNames(s), favouritesTV(tv), listed, state == "cached") {
			show := py.AsObject(v)
			r := paletteRow{Kind: "show", Name: strOf(show.Get("name")), State: state, Service: strOf(show.Get("service")), AppOnly: show.Get("app_only") == true}
			if plan, err := compile(sel, "show", r.Name); err == nil {
				add(r, plan, "")
			}
		}
	}
	for _, name := range speakers {
		if _, ok := speakerOf(byName[name]); !ok {
			continue
		}
		sel := schedule.Selection{Type: "speaker", Name: name}
		for _, cmd := range []string{"mute", "unmute"} {
			if plan, err := compile(sel, cmd); err == nil {
				add(paletteRow{Kind: "speaker", Name: cmd}, plan, "")
			}
		}
	}
	for _, file := range scenes {
		if !file.Type().IsRegular() || !schedule.SceneName(file.Name()) || isCommand(file.Name()) {
			continue
		}
		// One choice per possible room for unqualified lines. Explicit scenes
		// are independent of the default and occur just once.
		for _, name := range append([]string{""}, names...) {
			var root schedule.Selection
			if name != "" {
				root = schedule.Selection{Type: "tv", Name: name}
			}
			plan, err := compile(root, "scene", file.Name())
			if err != nil {
				continue
			}
			add(paletteRow{Kind: "scene", Name: file.Name()}, plan, "")
			if name == "" {
				break
			}
		}
	}
	return rows
}

// paletteList is what this TV last said that it has, and how old that is. The ordinary favourites command
// goes on to ask the TV if its list has expired, which is wrong while browsing. An app may have come since an
// old list, so those that Rimokon knows are in it too, unless this kind has to list an app for it to be there.
func paletteList(tv *config.Dict) (listed []apps.Listed, state string) {
	kind := tv.Value("kind")
	about := device.About(kind)
	if !about.ListsApps {
		return nil, "unknown"
	}
	saved := cacheAt(tv, tv.Value("host")) // where the choice would go, whatever a variable says
	if fresh, ok := saved.read(appsCacheFor); ok {
		return fresh, "cached"
	}
	old, ok := saved.read(0)
	if !ok {
		return nil, "unknown"
	}
	if about.MissingAppList == "" {
		for _, a := range apps.Known(kind) {
			if ids := a.IDs(kind); !slices.ContainsFunc(old, func(l apps.Listed) bool { return slices.Contains(ids, l.ID) }) {
				old = append(old, apps.Listed{ID: ids[0], Name: a.Label})
			}
		}
	}
	return old, "stale"
}

type paletteApp struct{ name, id string }

func paletteApps(s, tv *config.Dict, listed []apps.Listed, state string) []paletteApp {
	kind := tv.Value("kind")
	names := apps.ParseFavourites(s.Value("BEAM_APPS"))
	if list, ok := s.List("BEAM_APPS"); ok {
		names = apps.NormalizeFavourites(list)
	}
	check := apps.Check(names, favouritesTV(tv), listed, state == "cached")
	var out []paletteApp
	for _, v := range check.Get("apps").([]any) {
		row := py.AsObject(v)
		if row.Get("available") != true {
			continue
		}
		a := apps.Find(strOf(row.Get("name")))
		if a == nil || len(a.IDs(kind)) == 0 {
			continue
		}
		item := paletteApp{a.Label, strOf(row.Get("id"))}
		if !slices.Contains(out, item) {
			out = append(out, item)
		}
	}
	return out
}
