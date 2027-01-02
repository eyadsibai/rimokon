package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// setUpTVs lists the TVs found, asks which to set up, and does: their names, the first of them
// the current TV now. s are the settings they're known by.
func (b *rimokon) setUpTVs(ctx context.Context, tvs []discover.Device, s *config.Dict) ([]string, error) {
	as := make([]string, len(tvs))
	others := make([][]string, len(tvs))
	moves := tvMoves(ctx, s, tvs)
	moved := make([]*move, len(tvs))
	labels := make([]string, len(tvs))
	for i, d := range tvs {
		as[i], others[i] = savedAs(ctx, s, d, moves)
		labels[i] = as[i]
		if m := movedHere(d, moves); m != nil && m.name == as[i] {
			moved[i] = m
			if m.ask {
				labels[i] = ""
			}
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	for _, m := range moves {
		if m.claims != nil {
			b.sayClaims(m)
		}
	}
	b.showTVs(tvs, labels)
	picked, err := b.pickTVs(ctx, len(tvs))
	if err != nil {
		return nil, err
	}
	var names []string
	doubtful := contested(moves)
	for _, i := range picked {
		doubt := slices.Contains(doubtful, tvs[i].IP)
		if !device.About(tvs[i].Kind).NoNetwork {
			tvs[i].MAC = macOf(tvs[i].IP) // once: the one that the user is asked about is the one that's kept
		}
		if newMAC(s, as[i], tvs[i]) {
			if moved[i] == nil {
				moved[i] = &move{name: as[i], kind: tvs[i].Kind, from: tvs[i].IP, to: tvs[i].IP}
			}
			moved[i].ask = true
		}
		if moved[i] != nil {
			yes, err := b.isMoved(ctx, *moved[i])
			switch {
			case err != nil:
				return nil, err
			case !yes && moved[i].from == moved[i].to:
				moved[i], doubt = nil, true
				as[i], others[i] = "", append(others[i], as[i])
			case !yes:
				moved[i], doubt = nil, true
				as[i], others[i] = savedAs(ctx, s, tvs[i], nil)
			}
		}
		// It would be the current TV from now on. One that's saved here already stays as it is
		if doubt && !savedHere(s, as[i], tvs[i]) {
			yes, err := b.asNew(ctx, tvs[i], "TV")
			if err != nil {
				return nil, err
			}
			if !yes {
				continue
			}
		}
		if as[i] == "" {
			for _, n := range others[i] {
				fmt.Fprintf(b.stderr, "%s was at this address, but this looks like another TV\n", n)
			}
		}
		name, err := b.setUpTV(ctx, tvs[i], as[i], names)
		if err != nil {
			return nil, err
		}
		names = append(names, name)
		if moved[i] != nil && name == as[i] && moved[i].from != moved[i].to {
			b.sayMoved(*moved[i])
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	if err := b.makeCurrent(names[0]); err != nil {
		return nil, err
	}
	return names, nil
}

// makeCurrent makes name the current TV. Where a config that can't be changed names another, that one stays, and
// setup goes on.
func (b *rimokon) makeCurrent(name string) error {
	_, err := config.UseTV(name)
	if err == nil {
		return nil
	}
	if !errors.As(err, new(config.ReadOnlyConfig)) {
		return b.cantSave(err, "RIMOKON_TV="+name)
	}
	s, err := config.Settings()
	if err == nil {
		fmt.Fprintf(b.stderr, "commands still go to %s, as your config says\n", s.Value("RIMOKON_TV"))
	}
	return err
}

// withoutShut leaves out the TVs of a model that can't be controlled, and says why.
func (b *rimokon) withoutShut(tvs []discover.Device) (rest []discover.Device) {
	for _, d := range tvs {
		if why := d.Shut(); why != "" {
			fmt.Fprintf(b.stderr, "%s (%s): %s\n", d.Name, d.IP, why)
		} else {
			rest = append(rest, d)
		}
	}
	return rest
}

// savedHere says whether name is a TV of d's kind saved at d's address.
func savedHere(s *config.Dict, name string, d discover.Device) bool {
	_, all := config.TVs(s)
	tv := all[name]
	return tv != nil && tv.Value("kind") == d.Kind && tv.Value("host") == d.IP
}

// showTVs lists the TVs found, a numbered row each, with the names as they're saved under.
func (b *rimokon) showTVs(tvs []discover.Device, as []string) {
	fmt.Fprintln(b.stdout)
	for i, d := range tvs {
		about := device.About(d.Kind)
		what := cmp.Or(about.SetupWords, "casting only")
		if about.Cast == device.ByCastField && d.Cast != "" {
			what += ", Google Cast"
		}
		row := fmt.Sprintf("  %d) %s — %s  (%s)", i+1, d.Name, d.IP, what)
		if as[i] != "" {
			row += "  [set up as " + as[i] + "]"
		}
		fmt.Fprintln(b.stdout, row)
	}
	fmt.Fprintln(b.stdout)
}

// pickTVs asks which of the n TVs listed to set up, from 0: the only one isn't asked about.
func (b *rimokon) pickTVs(ctx context.Context, n int) (picked []int, err error) {
	for i := range n {
		picked = append(picked, i)
	}
	if n == 1 {
		return picked, nil
	}
	if !onTerminal(os.Stdin) {
		return nil, b.quit("found %d TVs; pick one: rimokon setup <ip>", n)
	}
	answer, err := b.ask(ctx, fmt.Sprintf("Which TV? [1-%d, or a for all] ", n))
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(strings.ToLower(answer), "a") {
		return picked, nil
	}
	i := choice(answer, n)
	if i < 0 {
		return nil, b.quit("no TV %s", discover.Clean(answer))
	}
	return []int{i}, nil
}

// setUpTV pairs one TV and saves it: its name. as is the one it has already, "" for a new TV;
// taken are those given in this run. One that isn't paired in the end leaves the settings and
// the keys as they were.
func (b *rimokon) setUpTV(ctx context.Context, d discover.Device, as string, taken []string) (string, error) {
	name, err := b.keepName(ctx, d, as)
	if err != nil {
		return "", err
	}
	var replaces bool
	isNew := name == ""
	if isNew {
		if name, replaces, err = b.askName(ctx, d, taken); err != nil {
			return "", err
		}
	}
	err = b.orPutBack(ctx, name, d.IP, isNew, func() error {
		if replaces { // the MAC address seen before the question, or none: the one before it isn't this TV's
			return config.SetTVFields(d.Kind, name, "", config.Field{Key: "mac", Value: d.MAC})
		}
		if isNew && device.About(d.Kind).ConfirmEndpoint {
			return device.TVSetup().AddTV(name, d.Kind, d.IP, true)
		}
		return b.saveTV(d, name)
	}, func() error {
		b.current(name)
		fmt.Fprintf(b.stderr, "setting up %s (%s) as %s\n", d.Name, d.IP, name)
		if replaces {
			// Pair afresh. The previous TV's key must not go to its replacement.
			c := b.openTV(name)
			if c == nil {
				return b.quit("couldn't open %s; run rimokon setup again", d.Name)
			}
			if code := c.pair(ctx, nil); code != 0 {
				return exitCode(code)
			}
			return nil
		}
		return b.pairNew(ctx, d, name)
	})
	if err != nil {
		return "", err
	}
	return name, b.oncePaired(ctx, d, name)
}

// saveTV saves the TV found as name; where it can't, nothing is.
func (b *rimokon) saveTV(d discover.Device, name string) error {
	err := device.TVSetup().AddTV(name, d.Kind, d.IP)
	if err == nil {
		return nil
	}
	s, serr := config.Settings()
	if serr != nil {
		return err
	}
	lines := []string{config.TVPrefix + name + "=" + textfmt.ShellQuote(config.FormatTV(device.TVSetup().NewTV(s, name, d.Kind, d.IP)))}
	if s.Value("RIMOKON_TV") == "" {
		lines = append(lines, "RIMOKON_TV="+name)
	}
	return b.cantSave(err, lines...)
}

// oncePaired is what a TV that's set up is asked: whatever ends it here, the TV stays.
func (b *rimokon) oncePaired(ctx context.Context, d discover.Device, name string) error {
	about := device.About(d.Kind)
	if !about.Remote || !about.Casts() {
		b.learn(ctx, name)
		return ctx.Err()
	}
	if about.NetworkDebugging {
		if err := b.offerADB(ctx, d, name); err != nil {
			return err
		}
	}
	if about.Cast == device.ByCastField {
		b.noteCast(name, d.Cast)
	}
	b.answers(ctx, name, io.Discard) // learns its MAC, for turning it on
	return ctx.Err()
}

// learn has a TV that isn't paired known by its id from now on (device.Learner).
func (b *rimokon) learn(ctx context.Context, name string) {
	s, err := config.Settings()
	if err != nil {
		return
	}
	_, all := config.TVs(s)
	drv, err := device.Open(tvConfig(name, all[name]))
	if err != nil {
		return
	}
	if l, ok := drv.(device.Learner); ok {
		askWho(ctx, l)
	}
}

// askWho is device.Learner's Learn; the unit tests have their own, for nothing is at the addresses they set up.
var askWho = func(ctx context.Context, l device.Learner) { l.Learn(ctx) }

// offerADB offers an Android TV's network debugging: optional, like LG's Developer Mode.
func (b *rimokon) offerADB(ctx context.Context, d discover.Device, name string) error {
	s, err := config.Settings()
	if err != nil {
		return err
	}
	if _, all := config.TVs(s); !onTerminal(os.Stdin) || all[name].Value("adb") != "" {
		return nil
	}
	yes, err := b.yes(ctx, "also turn on network debugging (ADB) on "+d.Name+"? Optional: it adds screenshots, the installed apps, what's playing and seeking", false)
	if !yes || err != nil {
		return err
	}
	if !b.adbSetup(ctx, name) && ctx.Err() == nil {
		fmt.Fprintf(b.stderr, "skipped; any time later: rimokon -t %s tv adb setup\n", name)
	}
	return ctx.Err()
}

// adbSetup is rimokon tv adb setup for the TV name: whether it's set up. It asks on stderr, as
// setup does.
func (b *rimokon) adbSetup(ctx context.Context, name string) bool {
	return soon(ctx, func() bool {
		c := b.openTV(name)
		if c == nil {
			return false
		}
		t, ok := c.drv.(device.OwnCommander)
		if !ok {
			return false
		}
		if err := t.OwnCommand(ctx, "adb", []string{"setup"}, b.stderr); err != nil {
			if ctx.Err() == nil {
				c.say(err)
			}
			return false
		}
		return true
	})
}

// noteCast has rimokon cast go over Google Cast to an Android TV with Chromecast built in (most
// don't do DLNA), unless it was set to go over DLNA (cast=no).
func (b *rimokon) noteCast(name, id string) {
	if id == "" {
		return
	}
	s, err := config.Settings()
	if err == nil {
		_, all := config.TVs(s)
		if said := all[name].Value("cast"); said != "" && !config.CastOn(said) {
			return
		}
		err = config.SetCast(name, id)
	}
	if err != nil {
		b.failed(err)
		fmt.Fprintf(b.stderr, "%s: couldn't note that %s takes Google Cast\n", naming.New, name)
	}
}
