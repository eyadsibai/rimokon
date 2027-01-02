package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/doctor"
	"github.com/eyadsibai/rimokon/core/internal/screen"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/omarchy"
)

// rimokon omarchy: what Rimokon can add to an Omarchy desktop, in four parts that are put there,
// looked at and taken away on their own. It shows what it would change and asks first. Besides its
// own files it changes two: the menu's extensions, between markers, and Hyprland's settings, by one line.

const omarchyUsage = `usage: rimokon omarchy [status [widget] [menu] [windows] [keys]]
       rimokon omarchy install [widget] [menu] [windows] [keys] [--yes] [--print]
       rimokon omarchy remove [widget] [menu] [windows] [keys] [--yes]`

var deskParts = []string{"widget", "menu", "windows", "keys"}

const (
	givesWidget  = "Rimokon on the bar: power, volume, what plays, the remote"
	givesMenu    = "a TV submenu in the Omarchy menu"
	givesWindows = "the remote stays at the right edge, on every workspace; the caster and the palette open in the middle"
)

// desk is this Omarchy desktop, as far as Rimokon's parts of it go.
type desk struct {
	home    string
	widget  omarchy.State
	version string // the widget's, "" when it can't be read
	ofGit   bool   // Omarchy can update the widget
	menu    string // the rows in the menu: "", "old" or "there"
	hypr    omarchy.Hypr
	hyprctl screen.Hyprctl
	binds   []omarchy.Bind
	live    bool // Hyprland answers
}

var errNoOmarchy = errors.New("this isn't an Omarchy desktop (there's no omarchy command)")

func readDesk(ctx context.Context) (*desk, error) {
	if _, err := exec.LookPath("omarchy"); err != nil {
		return nil, errNoOmarchy
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	d := &desk{home: home, menu: menuState(menuFile())}
	if d.hypr, err = omarchy.ReadHypr(home); err != nil {
		return nil, err
	}
	d.binds, d.live = d.hyprctl.Binds(ctx)
	d.widget, d.version = omarchy.Read(ctx), widgetVersion(home)
	_, err = os.Stat(filepath.Join(widgetFolder(home), ".git"))
	d.ofGit = err == nil
	return d, ctx.Err()
}

func widgetFolder(home string) string {
	return filepath.Join(home, ".config", "omarchy", "plugins", omarchy.ID)
}

// widgetVersion is what the installed widget's manifest says, "" when it can't be read.
func widgetVersion(home string) string {
	var m struct {
		Version string `json:"version"`
	}
	text, err := os.ReadFile(filepath.Join(widgetFolder(home), "manifest.json"))
	if err != nil || json.Unmarshal(text, &m) != nil {
		return ""
	}
	return m.Version
}

// look is how one part is now, and the words for it.
func (d *desk) look(part string) (mark doctor.Status, says string) {
	switch part {
	case "widget":
		than := "older than this Rimokon (" + d.version + ", and " + omarchy.WidgetVersion + " is out)"
		switch {
		case d.widget == omarchy.Unknown:
			return doctor.Skip, "Omarchy's shell doesn't answer, so it can't say"
		case d.widget == omarchy.Missing:
			return doctor.Skip, givesWidget
		case d.widget == omarchy.Disabled && d.outdated():
			return doctor.Skip, "installed, but not on the bar, and " + than
		case d.widget == omarchy.Disabled:
			return doctor.Skip, "installed, but not on the bar"
		case d.outdated():
			return doctor.Warn, "on the bar, but " + than
		}
		return doctor.OK, "on the bar"
	case "menu":
		switch d.menu {
		case "":
			return doctor.Skip, givesMenu
		case "old":
			return doctor.Warn, "its rows are from another version of Rimokon"
		}
		return doctor.OK, givesMenu
	}
	// The windows and the keys share one file
	own, gives := d.hypr.Windows, givesWindows
	if part == "keys" {
		own, gives = len(d.hypr.Keys) > 0, "keys for the TV: the remote, the volume, play and pause"
		if own {
			gives = chords(d.hypr.Keys)
		}
	}
	switch {
	case d.hypr.Foreign:
		return doctor.Skip, d.short(d.hypr.File) + " is there, and isn't Rimokon's"
	case !d.hypr.There:
		mark = doctor.Skip
		if own {
			mark = doctor.Warn
		}
		return mark, "there's no " + d.short(d.hypr.Main)
	case !own:
		return doctor.Skip, gives
	case !d.hypr.Read:
		return doctor.Warn, "written, but " + d.short(d.hypr.Main) + " doesn't read it"
	case !d.hypr.Edited && !d.hypr.Current():
		return doctor.Warn, "from another version of Rimokon"
	}
	if part == "keys" {
		for _, k := range d.hypr.Keys {
			if by, taken := omarchy.Taken(d.binds, k, true); taken {
				return doctor.Warn, k.Name() + " also does something else: " + by
			}
		}
	}
	if d.hypr.Edited {
		gives += " (changed by hand)"
	}
	return doctor.OK, gives
}

// has says whether a part is there, well or not.
func (d *desk) has(part string) bool {
	switch part {
	case "widget":
		return d.widget == omarchy.Enabled || d.widget == omarchy.Disabled
	case "menu":
		return d.menu != ""
	case "windows":
		return d.hypr.Windows
	}
	return len(d.hypr.Keys) > 0
}

// short is a path as people write it, from ~.
func (d *desk) short(path string) string {
	if rel, err := filepath.Rel(d.home, path); err == nil && !strings.HasPrefix(rel, "..") {
		return "~/" + rel
	}
	return path
}

func chords(keys []omarchy.Key) string {
	var all []string
	for _, k := range keys {
		all = append(all, k.Name())
	}
	return strings.Join(all, " · ")
}

// outdated says that the widget is installed, on the bar or off it, and that this Rimokon came out with a newer one.
func (d *desk) outdated() bool { return d.has("widget") && older(d.version, omarchy.WidgetVersion) }

// older says whether version a comes before b; false when one of them isn't a version.
func older(a, b string) bool {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := range min(len(as), len(bs)) {
		x, errX := strconv.Atoi(as[i])
		y, errY := strconv.Atoi(bs[i])
		if errX != nil || errY != nil || x > y {
			return false
		}
		if x < y {
			return true
		}
	}
	return false
}

// omarchy is rimokon omarchy [status|install|remove] [part...].
func (b *beam) omarchy(ctx context.Context, args []string) int {
	if helpFlag(args) != "" {
		return b.helpWithUsage("omarchy")
	}
	action := "status"
	if len(args) > 0 {
		action, args = args[0], args[1:]
	}
	var parts []string
	var yes, show bool
	for _, a := range args {
		switch {
		case (a == "--yes" || a == "-y") && action != "status":
			yes = true
		case a == "--print" && action == "install":
			show = true
		case slices.Contains(deskParts, a):
			parts = append(parts, a)
		default:
			fmt.Fprintln(b.stderr, omarchyUsage)
			return 2
		}
	}
	if !slices.Contains([]string{"status", "install", "remove"}, action) {
		fmt.Fprintln(b.stderr, omarchyUsage)
		return 2
	}
	d, err := readDesk(ctx)
	if err != nil {
		return b.failed(err)
	}
	switch action {
	case "status":
		b.logAs = "-"
		return b.deskStatus(d, parts)
	case "remove":
		return b.removeFromDesk(ctx, d, parts, yes)
	}
	p := d.plan(parts)
	if show {
		fmt.Fprint(b.stdout, p.text())
		return 0
	}
	return b.addToDesk(ctx, d, p, yes)
}

// deskStatus says how the parts are, all of them unless some are named. By the exit code a script knows, and the
// widget too, whether one that's there is out of date or broken.
func (b *beam) deskStatus(d *desk, named []string) (code int) {
	if len(named) == 0 {
		fmt.Fprintln(b.stdout, "Rimokon on this Omarchy desktop:")
	}
	for _, part := range deskParts {
		if len(named) > 0 && !slices.Contains(named, part) {
			continue
		}
		mark, says := d.look(part)
		if mark == doctor.Warn {
			code = 1
		}
		fmt.Fprintf(b.stdout, "  %s %-8s %s\n", mark.Mark(), part, says)
	}
	if len(named) == 0 {
		fmt.Fprintln(b.stdout, "\nrimokon omarchy install adds or renews a part, rimokon omarchy remove takes it away")
	}
	return code
}

// deskPlan is what install would do.
type deskPlan struct {
	d       *desk
	asked   bool     // the parts were named
	parts   []string // to add or renew, in order
	cannot  []string // why a part can't be: "part: why"
	keys    []omarchy.Key
	leftOut []string // the suggested keys that won't be there, and why
}

func (p *deskPlan) has(part string) bool { return slices.Contains(p.parts, part) }

// plan is what install does for these parts; with none named, for all that aren't there as they should be.
func (d *desk) plan(named []string) *deskPlan {
	p := &deskPlan{d: d, asked: len(named) > 0}
	for _, part := range deskParts {
		if p.asked && !slices.Contains(named, part) {
			continue
		}
		mark, says := d.look(part)
		stuck := false
		switch part {
		case "widget":
			stuck = d.widget == omarchy.Unknown
			if d.outdated() && !d.ofGit {
				stuck, mark = true, doctor.Warn
				says += ". Omarchy can't update a copy, so first run rimokon omarchy remove widget, then this again"
			}
		case "windows":
			stuck = d.hypr.Foreign || !d.hypr.There
		case "keys":
			stuck = d.hypr.Foreign || !d.hypr.There || !d.live
			if !d.live && !d.hypr.Foreign && d.hypr.There {
				says = "Hyprland doesn't answer, so it can't say which keys are free; try again on the desktop"
			}
		}
		switch {
		case stuck && (p.asked || mark == doctor.Warn):
			p.cannot = append(p.cannot, part+": "+says)
		case !stuck && (mark != doctor.OK || p.asked && part != "widget" && part != "menu"):
			p.parts = append(p.parts, part)
		}
	}
	// The keys that ask the widget went with it, and come back with it. None of them in a file that's as Rimokon writes it:
	// nobody took them out by hand
	back := !p.has("keys") && (p.has("widget") || !p.asked && d.widget == omarchy.Enabled) &&
		d.live && d.hypr.Read && d.hypr.Current() && len(d.hypr.Keys) > 0 && !slices.ContainsFunc(d.hypr.Keys, asksWidget)
	if back {
		p.parts = append(p.parts, "keys")
	}
	if p.has("keys") {
		p.chooseKeys()
		if len(p.keys) == 0 || back && !slices.ContainsFunc(p.keys, asksWidget) {
			p.parts = slices.DeleteFunc(p.parts, func(part string) bool { return part == "keys" })
			if p.asked && !back {
				p.cannot = append(p.cannot, "keys: "+strings.Join(p.leftOut, "; "))
			}
		}
	}
	return p
}

func asksWidget(k omarchy.Key) bool { return k.Widget }

// chooseKeys are the suggested keys that are free, or Rimokon's already.
func (p *deskPlan) chooseKeys() {
	p.keys, p.leftOut = nil, nil
	widget := p.d.widget == omarchy.Enabled || p.has("widget")
	for _, k := range omarchy.Keys() {
		if by, taken := omarchy.Taken(p.d.binds, k, p.d.hypr.HasKey(k)); taken {
			p.leftOut = append(p.leftOut, k.Name()+" does something already: "+by)
			continue
		}
		if k.Widget && !widget {
			p.leftOut = append(p.leftOut, k.Name()+" needs the widget")
			continue
		}
		if k.Needs != "" {
			if _, err := exec.LookPath(k.Needs); err != nil {
				continue
			}
		}
		p.keys = append(p.keys, k)
	}
}

// widgetCommands is how the widget gets on the bar, or is renewed: an old one before it's on the bar, where it would run
// commands that are gone.
func (d *desk) widgetCommands() [][]string {
	if !d.has("widget") {
		return [][]string{{"omarchy", "plugin", "add", omarchy.Repo, "--enable"}}
	}
	var cmds [][]string
	if d.outdated() {
		cmds = append(cmds, []string{"omarchy", "plugin", "update", omarchy.ID})
	}
	if d.widget == omarchy.Disabled {
		cmds = append(cmds, []string{"omarchy", "plugin", "enable", omarchy.ID})
	}
	return cmds
}

// addWidget puts the widget on the bar, or renews the one that's there.
func (d *desk) addWidget(ctx context.Context, yes bool) error {
	run := func(cmd ...string) error {
		if onTheTerminal(ctx, os.Stdout, cmd[0], cmd[1:]...) != nil {
			return errors.New("that didn't work; try: " + strings.Join(cmd, " "))
		}
		return nil
	}
	renews := d.outdated()
	for _, cmd := range d.widgetCommands() {
		does := cmd[2]
		if yes && does != "enable" {
			cmd = append(cmd, "--yes")
		}
		if err := run(cmd...); err != nil && does == "update" {
			return errors.New("that didn't work, and Omarchy says why above. If you changed its files, first run rimokon omarchy remove widget, then this again; your changes are gone then")
		} else if err != nil {
			return err
		}
		// Omarchy says that all went well with nothing newer there, or a no to what's new, too
		if version := widgetVersion(d.home); does == "update" && older(version, omarchy.WidgetVersion) {
			return errors.New("it's still " + version + ", as nothing newer is out yet or you left it; try again later")
		}
	}
	if renews {
		return run("omarchy", "restart", "shell") // until then it shows the old one
	}
	return nil
}

// text is the plan for a person: each part, what it's for, and what it changes.
func (p *deskPlan) text() string {
	var b strings.Builder
	line := func(name, says string) { fmt.Fprintf(&b, "  %-8s %s\n", name, says) }
	file := "writes " + p.d.short(p.d.hypr.File)
	if !p.d.hypr.Read {
		file += ", and a line at the end of " + p.d.short(p.d.hypr.Main) + " that reads it"
	}
	for _, part := range p.parts {
		switch part {
		case "widget":
			line(part, givesWidget)
			for _, cmd := range p.d.widgetCommands() {
				line("", "runs "+strings.Join(cmd, " "))
			}
			if p.d.outdated() {
				line("", "and starts Omarchy's shell again, for the new version")
			}
		case "menu":
			line(part, givesMenu)
			line("", "writes its rows into "+p.d.short(menuFile()))
		case "windows":
			line(part, givesWindows)
			line("", file)
		case "keys":
			for i, k := range p.keys {
				name := ""
				if i == 0 {
					name = part
				}
				line(name, fmt.Sprintf("%-18s %s", k.Name(), k.Does))
			}
			for _, k := range p.leftOut {
				line("", "left out: "+k)
			}
			if p.has("windows") {
				line("", "writes them into the same file")
			} else {
				line("", file)
			}
		}
	}
	return b.String()
}

// offer shows what would change and asks for it; on a yes, p has the parts that were said yes to.
func (b *beam) offer(ctx context.Context, p *deskPlan, yes bool) (bool, error) {
	fmt.Fprint(b.stdout, p.text())
	if yes {
		return true, nil
	}
	if !onTerminal(os.Stdin) {
		fmt.Fprintln(b.stdout, "Nothing was changed. To add it without a question: rimokon omarchy install --yes")
		return false, nil
	}
	do := "Renew"
	if slices.ContainsFunc(p.parts, func(part string) bool {
		return !p.d.has(part) || part == "widget" && p.d.widget == omarchy.Disabled || part == "keys" && len(p.keys) > len(p.d.hypr.Keys)
	}) {
		do = "Add"
	}
	if len(p.parts) == 1 {
		return b.yes(ctx, do+" it?", true)
	}
	parts, err := b.whichParts(ctx, do+" all of it?", p.parts)
	if err != nil || len(parts) == 0 {
		return false, err
	}
	p.parts = parts
	if p.has("keys") { // the widget may have been left out, and some keys with it
		p.chooseKeys()
	}
	return true, nil
}

// whichParts asks which of parts are meant: all of them, none, or those that are named.
func (b *beam) whichParts(ctx context.Context, question string, parts []string) ([]string, error) {
	for {
		answer, err := b.ask(ctx, question+" [Y/n, or the ones you want: "+strings.Join(parts, " ")+"] ")
		if err != nil {
			return nil, err
		}
		words := strings.FieldsFunc(strings.ToLower(answer), func(r rune) bool { return r == ' ' || r == ',' })
		if len(words) == 0 || len(words) == 1 && strings.HasPrefix("yes", words[0]) {
			return parts, nil
		}
		if len(words) == 1 && strings.HasPrefix("no", words[0]) {
			return nil, nil
		}
		var chosen []string
		for _, part := range parts {
			if slices.Contains(words, part) {
				chosen = append(chosen, part)
			}
		}
		if !slices.ContainsFunc(words, func(w string) bool { return !slices.Contains(parts, w) }) {
			return chosen, nil
		}
	}
}

func (b *beam) addToDesk(ctx context.Context, d *desk, p *deskPlan, yes bool) int {
	code := 0
	for _, why := range p.cannot {
		fmt.Fprintln(b.stderr, naming.Command()+": "+why)
		code = 1
	}
	if len(p.parts) == 0 {
		if code == 0 {
			fmt.Fprintln(b.stdout, "It's all there and up to date.")
		}
		return code
	}
	ok, err := b.offer(ctx, p, yes)
	if err != nil {
		return b.failed(err)
	}
	if !ok {
		if onTerminal(os.Stdin) {
			return code
		}
		return 1
	}
	if !b.addParts(ctx, d, p, yes) {
		code = 1
	}
	if ctx.Err() != nil {
		return 1
	}
	return code
}

// addParts does what the plan says, each part whether or not another could be added.
func (b *beam) addParts(ctx context.Context, d *desk, p *deskPlan, yes bool) bool {
	ok := true
	done := func(part, says string, err error) {
		if err != nil {
			ok = false
			fmt.Fprintf(b.stderr, "%s: %s: %v\n", naming.Command(), part, err)
			return
		}
		fmt.Fprintf(b.stdout, "  %s %-8s %s\n", doctor.OK.Mark(), part, says)
	}
	if p.has("widget") {
		err := d.addWidget(ctx, yes)
		if err != nil && d.widget != omarchy.Enabled { // some keys ask it
			p.keys = slices.DeleteFunc(p.keys, asksWidget)
		}
		done("widget", "on the bar", err)
	}
	if ctx.Err() != nil {
		return false
	}
	if p.has("menu") {
		done("menu", givesMenu, addMenu())
	}
	windows, keys := p.has("windows"), p.has("keys")
	if !windows && !keys {
		return ok
	}
	want := d.hypr.Keys
	if keys {
		want = p.keys
	}
	err := b.writeHypr(ctx, d, windows || d.hypr.Windows, want)
	if windows {
		done("windows", givesWindows, err)
	}
	if keys && (err == nil || !windows) {
		done("keys", chords(want), err)
	}
	return ok
}

// addMenu puts the TV's rows into the Omarchy menu.
func addMenu() error {
	err := writeMenu(menuFile(), true)
	var said menuRefused
	if errors.As(err, &said) {
		return errors.New(menuFile() + string(said))
	}
	return err
}

// writeHypr writes Rimokon's file for Hyprland and has Hyprland read it. When the keys don't come, the
// settings are put back as they were.
func (b *beam) writeHypr(ctx context.Context, d *desk, windows bool, keys []omarchy.Key) error {
	kept, err := d.hypr.Write(windows, keys)
	if err != nil {
		return err
	}
	if kept != "" {
		fmt.Fprintf(b.stdout, "  your changes to %s are kept in %s\n", filepath.Base(d.hypr.File), d.short(kept))
	}
	if !d.live || !d.hyprctl.Reload(ctx) || d.took(ctx, keys) {
		return nil
	}
	if err := d.hypr.Restore(); err != nil {
		return fmt.Errorf("Hyprland doesn't take it, and it couldn't be taken back: %w", err)
	}
	d.hyprctl.Reload(ctx)
	return errors.New("Hyprland didn't take the keys, so its settings are as they were. Hyprland --verify-config says what's wrong with them; if nothing is, log out and in again")
}

// took waits for Hyprland to have these keys: it says nothing when it can't read a file.
func (d *desk) took(ctx context.Context, keys []omarchy.Key) bool {
	for end := time.Now().Add(3 * time.Second); ; {
		binds, _ := d.hyprctl.Binds(ctx)
		if !slices.ContainsFunc(keys, func(k omarchy.Key) bool { return !omarchy.Bound(binds, k) }) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(200 * time.Millisecond):
		}
		if time.Now().After(end) {
			return false
		}
	}
}

// removeFromDesk takes parts away again; with none named, all that are there.
func (b *beam) removeFromDesk(ctx context.Context, d *desk, named []string, yes bool) int {
	var parts []string
	for _, part := range deskParts {
		if d.has(part) && (len(named) == 0 || slices.Contains(named, part)) {
			parts = append(parts, part)
		}
	}
	code := 0
	if _, err := os.Stat(widgetFolder(d.home)); err == nil && d.widget == omarchy.Unknown && (len(named) == 0 || slices.Contains(named, "widget")) {
		code = 1
		fmt.Fprintln(b.stderr, naming.Command()+": widget: Omarchy's shell doesn't answer, so it can't be taken off the bar; try again on the desktop")
	}
	if len(parts) == 0 {
		if code == 0 {
			fmt.Fprintln(b.stdout, "Nothing of it is there.")
		}
		return code
	}
	goes := func(part string) bool { return slices.Contains(parts, part) }
	var others, widgets []omarchy.Key // those that ask the widget do nothing without it: they go with it
	for _, k := range d.hypr.Keys {
		if k.Widget {
			widgets = append(widgets, k)
		} else {
			others = append(others, k)
		}
	}
	from := map[string]string{"widget": "omarchy plugin remove " + omarchy.ID, "menu": "the TV's rows in " + d.short(menuFile()),
		"windows": "how Rimokon's windows open, in " + d.short(d.hypr.File), "keys": chords(d.hypr.Keys)}
	for _, part := range parts {
		fmt.Fprintf(b.stdout, "  %-8s %s\n", part, from[part])
		if part == "widget" && len(widgets) > 0 && !goes("keys") {
			fmt.Fprintf(b.stdout, "  %-8s and the keys that ask it: %s\n", "", chords(widgets))
		}
	}
	if !yes {
		if !onTerminal(os.Stdin) {
			fmt.Fprintln(b.stdout, "Nothing was changed. To take it away without a question: rimokon omarchy remove --yes")
			return 1
		}
		var err error
		if len(parts) == 1 {
			ok := false
			if ok, err = b.yes(ctx, "Take it away?", true); !ok {
				parts = nil
			}
		} else {
			parts, err = b.whichParts(ctx, "Take all of it away?", parts)
		}
		if err != nil {
			return b.failed(err)
		}
	}
	gone := func(part string, err error) {
		if err != nil {
			code = 1
			fmt.Fprintf(b.stderr, "%s: %s: %v\n", naming.Command(), part, err)
			return
		}
		fmt.Fprintln(b.stdout, "  gone: "+part)
	}
	windows, keys := d.hypr.Windows && !goes("windows"), d.hypr.Keys
	if goes("keys") {
		keys = nil
	} else if goes("widget") {
		keys = others
	}
	if windows != d.hypr.Windows || len(keys) != len(d.hypr.Keys) {
		err := b.writeHypr(ctx, d, windows, keys)
		if goes("windows") {
			gone("windows", err)
		}
		if goes("keys") {
			gone("keys", err)
		} else if len(keys) != len(d.hypr.Keys) {
			gone("the keys that ask the widget", err)
		}
	}
	if goes("menu") {
		gone("menu", writeMenu(menuFile(), false))
	}
	if goes("widget") && ctx.Err() == nil {
		err := onTheTerminal(ctx, os.Stdout, "omarchy", "plugin", "remove", omarchy.ID, "--yes")
		if err != nil {
			err = errors.New("that didn't work; try: omarchy plugin remove " + omarchy.ID)
		}
		gone("widget", err)
	}
	return code
}

// deskChecks are the doctor's: the parts that are there, and how they are. Nothing on any other desktop.
func (b *beam) deskChecks(ctx context.Context) []doctor.Check {
	d, err := readDesk(ctx)
	if err != nil {
		return nil
	}
	var checks []doctor.Check
	for _, part := range deskParts {
		mark, says := d.look(part)
		if mark == doctor.Skip {
			continue
		}
		fix := "rimokon omarchy install " + part
		if part == "widget" && !d.ofGit {
			fix = "rimokon omarchy remove widget, then rimokon omarchy install widget"
		}
		checks = append(checks, doctor.Check{Group: "Omarchy", Status: mark, Title: part, Detail: says, Fix: fix})
	}
	return checks
}

// offerDesk offers, at the end of setup, what Rimokon can add to an Omarchy desktop and isn't there.
// Only on a terminal: nothing of the desktop is changed unasked.
func (b *beam) offerDesk(ctx context.Context) error {
	if !onTerminal(os.Stdin) || !onTerminal(os.Stdout) {
		return nil
	}
	d, err := readDesk(ctx)
	if err != nil {
		return ctx.Err() // not an Omarchy desktop, or one that can't be read: setup goes on
	}
	p := d.plan(nil)
	if len(p.parts) == 0 {
		return nil
	}
	fmt.Fprintln(b.stdout, "\nRimokon can add to this Omarchy desktop:")
	ok, err := b.offer(ctx, p, false)
	if ok && err == nil {
		b.addParts(ctx, d, p, false)
	}
	if err != nil {
		return err
	}
	return ctx.Err()
}
