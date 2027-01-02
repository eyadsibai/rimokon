package cli

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
)

// keepName is as, the name the TV saved at this address has, or "" when this is another TV that
// isn't to replace it: the address is another's now.
func (b *rimokon) keepName(ctx context.Context, d discover.Device, as string) (string, error) {
	s, err := config.Settings()
	if err != nil {
		return "", err
	}
	_, all := config.TVs(s)
	if old := all[as]; old != nil && device.TVSetup().OtherTV(old, d.Kind) {
		if yes, err := b.yes(ctx, nameTaken(as, old, d), false); !yes || err != nil {
			return "", err
		}
	}
	return as, nil
}

// askName is the name for a new TV. A name of another TV's is that TV at its new address, or
// replaces it once the user has said so; but two TVs set up in one run can't have the same one.
// replaces is a yes to another TV at the same address, which has to be paired afresh (compareTV).
func (b *rimokon) askName(ctx context.Context, d discover.Device, taken []string) (name string, replaces bool, err error) {
	s, err := config.Settings()
	if err != nil {
		return "", false, err
	}
	// A model name ("LG webOS TV OLED83C1PVA") makes a poor name; the kind is short and clear
	names, all := config.TVs(s)
	fresh := freshName(d.Kind, "tv", names)
	if !onTerminal(os.Stdin) {
		return fresh, false, nil
	}
	for {
		answer, err := b.ask(ctx, fmt.Sprintf("name for %s (%s)? (one word, like living_room) [%s] ", d.Name, d.IP, fresh))
		if err != nil {
			return "", false, err
		}
		name := fresh
		var folded, dropped, truncated bool
		if answer != "" {
			name, folded, dropped, truncated = config.SlugInfo(answer)
			if name == "" {
				fmt.Fprintln(b.stderr, "names are a-z, 0-9 and _; pick another name")
				continue
			}
		}
		if slices.Contains(taken, name) {
			fmt.Fprintf(b.stderr, "%s is the TV you've just set up; give this one another name\n", name)
			continue
		}
		if dropped || truncated {
			why := "names are a-z, 0-9 and _"
			switch {
			case dropped && truncated:
				why = "names are a-z, 0-9 and _ (up to 24 characters)"
			case truncated:
				why = "names are at most 24 characters"
			}
			yes, err := b.yes(ctx, fmt.Sprintf("%s; use %s?", why, name), false)
			if err != nil {
				return "", false, err
			}
			if !yes {
				continue
			}
		}
		old := all[name]
		same, replaces := compareTV(old, d)
		if old != nil && !same {
			yes, err := b.yes(ctx, nameTaken(name, old, d), false)
			if err != nil {
				return "", false, err
			}
			if !yes {
				continue
			}
		}
		if folded && !dropped && !truncated {
			fmt.Fprintf(b.stderr, "using %s (names are a-z, 0-9 and _)\n", name)
		}
		return name, replaces, nil
	}
}

// freshName is a name nobody has yet, from what the device calls itself: "Living Room" is living_room.
func freshName(text, def string, taken []string) string {
	base := config.Slug(text, def)
	name := base
	for n := 2; slices.Contains(taken, name); n++ {
		name = base + strconv.Itoa(n)
	}
	return name
}

// nameTaken asks about a name that's old's already, so that yes is right for a TV that only got
// a new address.
func nameTaken(name string, old *config.Dict, d discover.Device) string {
	kind := discover.Clean(cmp.Or(old.Value("kind"), config.DefaultKind))
	is := kind
	if host := old.Value("host"); host != "" {
		is += " at " + discover.Clean(host)
	}
	if kind == d.Kind && (!toldApart(kind) && recogniser(device.Config{Kind: kind}) == nil || old.Value("host") != d.IP) {
		return fmt.Sprintf("%s is already saved (%s). Is this the same TV, at a new address?", name, is)
	}
	return fmt.Sprintf("you already have a TV named %s (%s). Replace it with this one?", name, is)
}

// toldApart says whether a TV of this kind is refused at its address once another MAC address is
// saved for it, so that the one replacing it can't keep that one.
func toldApart(kind string) bool { return kind == "lg" || kind == "samsung" }

// compareTV recognises a saved TV that moved. An LG or a Samsung that isn't the one saved at its address
// replaces it: the key of the one before it isn't for it, so it's paired afresh, also when its MAC address can't
// be told. Pairing checks an LG's identity again on the actual connection, and saves the one a Samsung gives.
func compareTV(old *config.Dict, d discover.Device) (same, replaces bool) {
	if old == nil || old.Value("kind") != d.Kind {
		return false, false
	}
	if len(d.Cast) > len("yes") && old.Value("cast") == d.Cast { // its id: not just that it's a Cast device
		return true, false
	}
	if discover.SameMAC(old.Value("mac"), d.MAC) {
		return true, false
	}
	return false, toldApart(d.Kind) && old.Value("host") == d.IP
}

// macOf is discover.MAC; the unit tests have their own.
var macOf = discover.MAC
