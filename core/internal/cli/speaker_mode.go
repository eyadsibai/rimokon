package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/py"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

const modeUsage = "usage: rimokon speaker mode [NAME] [--json]"

// modeWords are what follows speaker mode: the mode's name ("": list them), and whether --json is
// asked for.
func modeWords(args []string) (name string, json, ok bool) {
	var words []string
	for _, a := range args {
		switch {
		case a == "--json" && !json:
			json = true
		case a == "" || strings.HasPrefix(a, "-"):
			return "", false, false
		default:
			words = append(words, a)
		}
	}
	name = device.ModeName(strings.Join(words, "_"))
	return name, json, name != "" || len(words) == 0
}

// canMode says whether a kind of speaker can do what speaker mode asks: list the modes and say
// which is on, or set one.
func canMode(kind, name string) bool {
	k := device.AboutSpeaker(kind)
	return k.SaysMode && (name == "" && k.ListsModes || name != "" && k.SetsMode)
}

// noModes says why there are no sound modes to list or set.
func (b *beam) noModes(tvKind string, sp device.SpeakerConfig) int {
	const cant = "Rimokon can't list or set sound modes on "
	if sp.Kind != "" {
		return b.usage(cant + or(sp.Name, sp.Host) + ": " + strings.ToUpper(sp.Kind) + "'s published protocol has none")
	}
	if tvKind == "" {
		return b.usage("pick the speaker with -s <name>")
	}
	return b.usage(cant + "this TV (" + or(device.About(tvKind).Name, tvKind) + "): there's no published way to. For a speaker's, pick it with -s NAME")
}

// speakerMode is rimokon speaker mode: it lists the sound modes and marks the one that's on, or
// sets one. Nothing else asks a speaker for them.
func (b *beam) speakerMode(ctx context.Context, args []string, tvKind string, spk *config.Dict) int {
	name, json, ok := modeWords(args)
	if !ok {
		fmt.Fprintln(b.stderr, modeUsage)
		return 2
	}
	cfg, ok := speakerOf(spk)
	switch {
	case !ok && spk != nil:
		return b.die(hasNoAddress(spk.Value("name")))
	case !ok:
		return b.noModes(tvKind, cfg)
	}
	c, ok := b.openSpeaker(cfg)
	if !ok {
		return b.speakerSetupError(cfg)
	}
	if !canMode(cfg.Kind, name) {
		return b.noModes(tvKind, cfg)
	}
	if valid := device.AboutSpeaker(cfg.Kind).ValidMode; name != "" && valid != nil && !valid(name) {
		return c.noSuchMode(name)
	}
	if c.setup != nil {
		return c.usage(c.setup.Error())
	}
	if err := c.find(ctx, true); err != nil {
		return c.fail(err)
	}
	out := py.NewObject().Set("speaker", cfg.Name).Set("kind", cfg.Kind)
	if name != "" {
		now, err := c.sp.(device.SoundModeSetter).SetSoundMode(ctx, name)
		switch {
		case errors.Is(err, device.ErrNoSuchMode):
			return c.noSuchMode(name)
		case err != nil:
			return c.fail(err)
		case json:
			fmt.Fprintln(b.stdout, py.Dumps(out.Set("current", now), true))
		case now != name:
			fmt.Fprintln(b.stdout, "the receiver chose", now)
		}
		return 0
	}
	modes, err := c.sp.(device.SoundModeLister).SoundModes(ctx)
	if err != nil {
		return c.fail(err)
	}
	now, err := c.sp.(device.SoundModeTeller).SoundMode(ctx)
	if err != nil {
		return c.fail(err)
	}
	if json {
		names, from := []any{}, "document"
		for _, n := range modes.Names {
			names = append(names, n)
		}
		if modes.FromSpeaker {
			from = "speaker"
		}
		fmt.Fprintln(b.stdout, py.Dumps(out.Set("current", now).Set("modes", names).Set("modes_from", from), true))
		return 0
	}
	if !slices.Contains(modes.Names, now) { // one that it picks itself
		modes.Names = append(modes.Names, now)
	}
	for _, n := range modes.Names {
		mark := " "
		if n == now {
			mark = "*"
		}
		fmt.Fprintln(b.stdout, mark, n)
	}
	return 0
}

func (c *speakerCommand) noSuchMode(name string) int {
	return c.usage(fmt.Sprintf("there's no sound mode called %q here; rimokon speaker mode lists them", name))
}
