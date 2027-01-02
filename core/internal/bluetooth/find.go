package bluetooth

import (
	"context"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/eyadsibai/rimokon/core/internal/shared/dbus"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// named are the devices that a name means. An address means the one that has it, and none that only calls itself
// so: whoever is near can give a device any name. A name is as it's shown, here or by the device itself; else its
// words are, whatever their capitals and brackets.
func named(all []device, name string) []device {
	if isAddress(name) {
		return slices.DeleteFunc(slices.Clone(all), func(d device) bool { return words(d.address) != words(name) })
	}
	name = strings.TrimSpace(name)
	for _, same := range []func(d device) bool{
		func(d device) bool { return name != "" && (d.alias == name || d.name == name) },
		func(d device) bool { w := words(name); return w != "" && (words(d.alias) == w || words(d.name) == w) },
	} {
		if found := slices.DeleteFunc(slices.Clone(all), func(d device) bool { return !same(d) }); len(found) > 0 {
			return found
		}
	}
	return nil
}

// isAddress is whether a name has the form of a Bluetooth address: six pairs of hexadecimal digits, with anything
// between them (BlueZ calls a device with no name by its address, with dashes).
func isAddress(name string) bool {
	pairs := strings.Fields(words(name))
	return len(pairs) == 6 && !slices.ContainsFunc(pairs, func(p string) bool {
		_, err := hex.DecodeString(p)
		return err != nil || len(p) != 2
	})
}

// words are a name's letters and digits, in small ones: "[LG] webOS TV" is "lg webos tv".
func words(name string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

// shown is a device's name for a person. Whoever is near this computer can give a device any name.
func (d device) shown() string {
	for _, name := range []string{d.alias, d.name} {
		if name = textfmt.Printable(name); name != "" && words(name) != words(d.address) { // (BlueZ's alias for one with no name)
			return name
		}
	}
	return d.address
}

// called is a device's name in an error. The log keeps errors, for bug reports, but nothing that's in quotes:
// these names are people's, and some are the neighbours'.
func called(name string) string {
	return `"` + strings.ReplaceAll(textfmt.Printable(name), `"`, "'") + `"`
}

func (d device) called() string { return called(d.shown()) }

// oneOf is the one device of several with the same name that's meant, if that can be told.
func oneOf(found []device) (device, error) {
	if len(found) == 1 {
		return found[0], nil
	}
	if on := slices.DeleteFunc(slices.Clone(found), func(d device) bool { return !d.connected }); len(on) == 1 {
		return on[0], nil
	}
	var addresses []string
	for _, d := range found {
		addresses = append(addresses, d.address)
	}
	return device{}, fmt.Errorf("%d Bluetooth devices are called %s. Give the address of the one you mean: %s", len(found), found[0].called(), strings.Join(addresses, " or "))
}

// find is the device that a name means: one that's paired with this computer, else one that a search hears.
// looking is called when it comes to a search: the device has to be in pairing mode for that.
func (r *radio) find(ctx context.Context, name string, p pace, looking func()) (device, error) {
	before, err := r.devices(ctx)
	if err != nil {
		return device{}, err
	}
	paired := slices.DeleteFunc(slices.Clone(before), func(d device) bool { return !d.paired })
	if known := named(paired, name); len(known) > 0 {
		return oneOf(known)
	}
	looking()
	// Over Low Energy many devices show a second address, with the same name, that plays nothing. A BlueZ
	// that can't leave it out is fine too: hear does
	r.shortly(ctx, r.adapter.path, adapterType, "SetDiscoveryFilter", "a{sv}", map[string]dbus.Variant{"Transport": {Sig: "s", Value: "bredr"}})
	if err := r.shortly(ctx, r.adapter.path, adapterType, "StartDiscovery", ""); err != nil && !is(err, "InProgress") {
		return device{}, r.why(ctx, err, "can't look for Bluetooth devices")
	}
	defer r.shortly(context.WithoutCancel(ctx), r.adapter.path, adapterType, "StopDiscovery", "") // ours alone: another program's goes on
	return r.hear(ctx, name, before, p)
}

// hear waits for a device that the search finds.
func (r *radio) hear(ctx context.Context, name string, before []device, p pace) (device, error) {
	var since time.Time // one of that name was heard
	for end := time.Now().Add(p.search); ; {
		all, err := r.devices(ctx)
		if err != nil {
			return device{}, r.why(ctx, err, "can't look for Bluetooth devices")
		}
		// BlueZ may still list one that was here the other day
		all = slices.DeleteFunc(all, func(d device) bool {
			return d.lowEnergyOnly || !d.near && slices.ContainsFunc(before, func(b device) bool { return b.path == d.path })
		})
		found := named(all, name)
		if len(found) > 0 && since.IsZero() {
			since = time.Now()
		}
		switch {
		case len(found) > 0 && (isAddress(name) || time.Since(since) >= p.twins):
			return oneOf(found)
		case len(found) == 0 && time.Now().After(end):
			if off := r.pickAdapter(ctx, ""); off != nil { // it was switched off meanwhile
				return device{}, off
			}
			return device{}, &notThere{name: name, others: heard(all)}
		}
		if !pause(ctx, p.look) {
			return device{}, ctx.Err()
		}
	}
}

// notThere is a device that no search heard, and some that it did hear.
type notThere struct {
	name       string
	others     []string
	tv, screen string // the TV that should have answered, and its screen for it
	asked      bool   // the person gave the name, and not the TV
}

func (e *notThere) Error() string {
	says := "no Bluetooth device called " + called(e.name) + " answered. "
	switch {
	case e.tv == "":
		says += "Switch it on near this computer, put it into pairing mode, and try again"
	case e.asked:
		says += "Compare the name with the one that " + e.tv + " shows in " + e.screen + ", and try again near the TV"
	default:
		says += "If " + e.tv + " shows another name in " + e.screen + ", give that one: " + ByName(e.tv)
	}
	if len(e.others) > 0 {
		says += ". These answered: " + strings.Join(e.others, ", ")
	}
	return says
}

// ByName is the command for a TV whose name over Bluetooth is another one.
func ByName(tv string) string {
	return "rimokon -t " + tv + " cast --audio desktop --bluetooth NAME"
}

// heard are some of the devices that could have been meant.
func heard(near []device) (names []string) {
	for _, d := range near {
		if !d.mayNot() && len(names) < 5 {
			names = append(names, d.called())
		}
	}
	return names
}
