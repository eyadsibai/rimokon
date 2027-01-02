package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/exitcode"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// modeWords are what follows sound-mode: the mode's name ("": list them), and whether --json is
// asked for.
func modeWords(args []string) (name string, json, ok bool) {
	var words []string
	var list bool
	for _, a := range args {
		switch {
		case a == "--list" && !list:
			list = true
		case a == "--json" && !json:
			json = true
		case a == "" || strings.HasPrefix(a, "-"):
			return "", false, false
		default:
			words = append(words, a)
		}
	}
	name = device.ModeName(strings.Join(words, "_"))
	return name, json, len(words) == 0 || !list && name != ""
}

// canMode says whether a kind of speaker can do what sound-mode asks: list the modes and say
// which is on, or set one.
func canMode(kind, name string) bool {
	k := device.AboutSpeaker(kind)
	return k.SaysMode && (name == "" && k.ListsModes || name != "" && k.SetsMode)
}

func tvModeMessage(o op, kind string) string {
	what := "sound"
	if o == opPictureMode {
		what = "picture"
	}
	return "Changing the " + what + " mode on this TV (" + tvKind(kind).Name + ") hasn't been tried yet."
}

// Sound follows the linked speaker unless the command starts with tv.
// Picture always belongs to the TV, which messages call tv.
func (b *rimokon) mode(ctx context.Context, o op, args []string, tv, kind string, spk *config.Dict) int {
	name, json, ok := modeWords(args)
	if !ok {
		command := "sound-mode"
		if o == opPictureMode {
			command = "picture-mode"
		}
		return b.usage("usage: rimokon " + command + " [--list | NAME] [--json]")
	}
	if o == opPictureMode {
		if b.explicitSpSet {
			return b.usage("A picture mode needs a TV, so leave out -s.")
		}
		say(b.stderr, tvModeMessage(o, kind), tv)
		return exitcode.Mistake
	}
	cfg, ok := speakerOf(spk)
	switch {
	case !ok && spk != nil:
		return b.die(hasNoAddress(spk.Value("name")))
	case !ok:
		say(b.stderr, tvModeMessage(o, kind), tv)
		return exitcode.Mistake
	case !canMode(cfg.Kind, name):
		return b.usage("Rimokon can't list or set sound modes on " + or(cfg.Name, thisSpeaker) + " (" + device.AboutSpeaker(cfg.Kind).Name(cfg.Kind) + ").")
	}
	c, ok := b.openSpeaker(cfg)
	if !ok {
		return b.speakerSetupError(cfg)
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
	out := jsonv.NewObject().Set("speaker", cfg.Name).Set("kind", cfg.Kind)
	if name != "" {
		now, err := c.sp.(device.SoundModeSetter).SetSoundMode(ctx, name)
		switch {
		case errors.Is(err, device.ErrAmbiguousMode):
			return c.usage(err.Error() + ". Check the IDs with rimokon sound-mode --list --json.")
		case errors.Is(err, device.ErrNoSuchMode):
			return c.noSuchMode(name)
		case err != nil:
			return c.fail(err)
		case json:
			fmt.Fprintln(b.stdout, jsonv.Dumps(out.Set("current", now), true))
		case device.ModeName(now) != name:
			fmt.Fprintln(b.stdout, "the receiver chose", device.ModeName(now))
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
		for _, n := range modes.IDs {
			names = append(names, jsonv.NewObject().Set("id", n).Set("name", modeLabel(n)))
		}
		if modes.FromSpeaker {
			from = "speaker"
		}
		fmt.Fprintln(b.stdout, jsonv.Dumps(out.Set("current", now).Set("modes", names).Set("modes_from", from), true))
		return 0
	}
	if !slices.Contains(modes.IDs, now) { // one that it picks itself
		modes.IDs = append(modes.IDs, now)
	}
	for _, n := range modes.IDs {
		mark := " "
		if n == now {
			mark = "*"
		}
		fmt.Fprintln(b.stdout, mark, device.ModeName(n))
	}
	return 0
}

func (c *speakerCommand) noSuchMode(name string) int {
	return c.usage(fmt.Sprintf("there's no sound mode called %q here; rimokon sound-mode lists them", name))
}

// modeLabel spells a mode for a menu. Keep the original ID alongside it.
func modeLabel(id string) string {
	words := strings.Fields(strings.ReplaceAll(device.ModeName(id), "_", " "))
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}
