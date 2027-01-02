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
	"github.com/eyadsibai/rimokon/core/internal/shared/exitcode"
)

const groupUsage = "usage: rimokon speaker group [--json] | join SPEAKER | leave"

// asksGroup says whether the words after speaker are for groups.
func asksGroup(args []string) bool {
	return len(args) > 0 && slices.Contains([]string{"group", "join", "leave"}, args[0])
}

var errGroupUsage = errors.New(groupUsage)

// groupWith is the speaker that speaker join names, and why a group command can't be: all by the settings
// alone, for the command and for rimokon explain. Its error is errGroupUsage, a config.LookupError, an
// exitcode.Wrong, or says that the other one has no address.
func groupWith(cfg device.SpeakerConfig, args []string, settings *config.Dict) (other device.SpeakerConfig, err error) {
	join := args[0] == "join"
	switch {
	case join && (len(args) != 2 || args[1] == "" || strings.HasPrefix(args[1], "-")),
		!join && len(args) > 1 && !(args[0] == "group" && len(args) == 2 && args[1] == "--json"):
		return other, errGroupUsage
	case cfg.Host == "":
		return other, exitcode.Wrong("pick the speaker with -s <name>")
	case device.HasSpeaker(cfg.Kind) && !device.AboutSpeaker(cfg.Kind).Groups:
		return other, exitcode.Wrong("Rimokon can't group %s: it groups %s speakers", or(cfg.Name, thisSpeaker), groupedKinds())
	case !join:
		return other, nil
	}
	named, err := config.ResolveSpeaker(args[1], nil, settings, false)
	if err != nil {
		return other, err
	}
	other, ok := speakerOf(named)
	this, that := or(cfg.Name, cfg.Host), or(named.Value("name"), named.Value("host"))
	switch {
	case !ok:
		return other, errors.New(hasNoAddress(that))
	case this == that:
		return other, exitcode.Wrong("%s can't join itself", or(cfg.Name, thisSpeaker))
	case other.Kind != cfg.Kind:
		return other, exitcode.Wrong("%s is another kind of speaker than %s: only speakers of one kind play together", or(other.Name, "that speaker"), or(cfg.Name, thisSpeaker))
	}
	return other, nil
}

// groupedKinds are the kinds that have groups, as in "HEOS and Sonos".
func groupedKinds() string {
	var names []string
	for _, kind := range device.SpeakerKinds() {
		if k := device.AboutSpeaker(kind); k.Groups {
			names = append(names, or(k.Brand, kind))
		}
	}
	if last := len(names) - 1; last > 0 {
		return strings.Join(names[:last], ", ") + " and " + names[last]
	}
	return strings.Join(names, "")
}

// groupMates are the other speakers set up that this one could play along with: those of its kind, when that
// has groups.
func groupMates(cfg device.SpeakerConfig, settings *config.Dict) (mates []device.SpeakerConfig) {
	if !device.AboutSpeaker(cfg.Kind).Groups {
		return nil
	}
	names, all := config.Speakers(settings)
	for _, n := range names {
		if c, ok := speakerOf(all[n]); ok && c.Kind == cfg.Kind && c.Name != cfg.Name {
			mates = append(mates, c)
		}
	}
	return mates
}

// speakerGroup is rimokon speaker group, join and leave: who plays along with a speaker, and having it play
// along with another one, or on its own. Nothing else asks a speaker for its group.
func (b *beam) speakerGroup(ctx context.Context, args []string, spk *config.Dict) int {
	cfg, has := speakerOf(spk)
	with, err := groupWith(cfg, args, b.settings)
	switch {
	case errors.Is(err, errGroupUsage):
		return b.usage(groupUsage)
	case err != nil && spk != nil && !has:
		return b.die(hasNoAddress(spk.Value("name")))
	case err != nil:
		return b.failed(err)
	}
	c, ok := b.openSpeaker(cfg)
	if !ok {
		return b.speakerSetupError(cfg)
	}
	if c.setup != nil {
		return c.usage(c.setup.Error())
	}
	var other *speakerCommand
	if args[0] == "join" {
		if other, _ = b.openSpeaker(with); other.setup != nil {
			return other.usage(other.setup.Error())
		}
		if err := other.find(ctx, true); err != nil {
			return other.fail(err)
		}
	}
	if err := c.find(ctx, true); err != nil {
		return c.fail(err)
	}
	sp := c.sp.(device.SpeakerGrouper)
	switch args[0] {
	case "join":
		err = sp.Join(ctx, other.sp)
	case "leave":
		err = sp.Leave(ctx)
	default:
		return c.listGroup(ctx, sp, len(args) > 1)
	}
	if err != nil {
		return c.fail(err)
	}
	return 0
}

// notAlong is what's said of a speaker that can't join.
var notAlong = map[device.GroupPlace]string{
	device.Elsewhere:  " (off, or in another system)",
	device.PartOfRoom: " (part of another one's room)",
}

func (c *speakerCommand) listGroup(ctx context.Context, sp device.SpeakerGrouper, json bool) int {
	mates := groupMates(c.cfg, c.settings)
	var others []device.Speaker
	var asked []int // which of the mates each of them is
	for i, m := range mates {
		if o, _ := c.openSpeaker(m); o.setup == nil {
			others, asked = append(others, o.sp), append(asked, i)
		}
	}
	group, err := sp.Group(ctx, others)
	if err != nil {
		return c.fail(err)
	}
	places := make([]device.GroupPlace, len(mates)) // Elsewhere, for one that can't be used as it's set up
	for i, place := range group.Places {
		places[asked[i]] = place
	}
	if json {
		rows, more := []any{}, []any{}
		for i, m := range mates {
			rows = append(rows, py.NewObject().Set("id", m.Name).Set("with", places[i] == device.Along).
				Set("can_join", places[i] == device.Along || places[i] == device.Apart))
		}
		for _, name := range group.More {
			more = append(more, name)
		}
		fmt.Fprintln(c.stdout, py.Dumps(py.NewObject().Set("speaker", c.cfg.Name).Set("kind", c.cfg.Kind).
			Set("speakers", rows).Set("others", more), true))
		return 0
	}
	var along, apart strings.Builder
	for i, m := range mates {
		if places[i] == device.Along {
			fmt.Fprintln(&along, "*", m.Name)
		} else {
			fmt.Fprintln(&apart, " ", m.Name+notAlong[places[i]])
		}
	}
	for _, name := range group.More {
		fmt.Fprintln(&along, "*", name, "(not set up here)")
	}
	fmt.Fprint(c.stdout, along.String()+apart.String())
	return 0
}
