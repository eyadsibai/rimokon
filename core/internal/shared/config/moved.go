package config

import (
	"cmp"
	"errors"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/py"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
)

// A TV or speaker may get another address while the config with the old one can't be changed, as when home-manager
// writes it (#187). The learned file remembers the new one then, on a line of its own: the kind, the address in the
// config that it's in place of, and the new one.
//
//	RIMOKON_MOVED_TV_den='KIND 192.0.2.5 192.0.2.9'
//
// It counts only while the config has a device of that name and kind at that old address. So a config that's
// corrected wins at once, and such a line never makes a device that the config hasn't, or has under another name.

var movedLine = lazy.Pattern(`^BEAM_MOVED_(TV|SPEAKER)_([a-z0-9_]+)$`)

// movedKey is the key of that line for the TV or speaker that key sets, by the name that the code has it under.
func movedKey(key string) string {
	if name, ok := strings.CutPrefix(key, TVPrefix); ok {
		return "BEAM_MOVED_TV_" + name
	}
	return "BEAM_MOVED_SPEAKER_" + strings.TrimPrefix(key, SpeakerPrefix)
}

// movedDevice is the key that sets the device which this line of the learned file is about, and what every such key
// starts with: "" when it's no such line.
func movedDevice(line string) (key, prefix string) {
	m := movedLine.FindStringSubmatch(line)
	if m == nil {
		return "", ""
	}
	prefix = SpeakerPrefix
	if m[1] == "TV" {
		prefix = TVPrefix
	}
	return prefix + m[2], prefix
}

// followMoves gives each device in d, which is made of learned and conf, the address that learned remembers for it,
// and leaves out the lines that say so.
func (d *Dict) followMoves(learned, conf *Dict) *Dict {
	for _, line := range learned.Keys() {
		key, _ := movedDevice(line)
		if key == "" {
			continue
		}
		d.Delete(line)
		if to := movedTo(learned, conf, line); to != "" {
			device := NewDict()
			if d.Has(key) {
				device = d.Record(key)
			}
			device.Set("host", to)
			d.SetRecord(key, device)
		}
	}
	return d
}

// ToAdd is what the tools learned, for whoever writes the config to put there: each device at its address now.
func ToAdd() (*Dict, error) {
	learned, conf, err := (&change{sources: map[string]*changed{}}).both()
	if err != nil {
		return nil, err
	}
	return learned.Copy().followMoves(learned, conf), nil
}

// Elsewhere is a TV or speaker that's used at another address than the one that the config has for it.
type Elsewhere struct {
	Table, Name     string // its table in the config, as tv.den, and its name
	InConfig, Saved string // the two addresses
}

// Moved are those TVs and speakers, for whoever can change the config.
func Moved() (all []Elsewhere, err error) {
	learned, conf, err := (&change{sources: map[string]*changed{}}).both()
	if err != nil {
		return nil, err
	}
	for _, line := range learned.Keys() {
		key, _ := movedDevice(line)
		if key == "" {
			continue
		}
		if to := movedTo(learned, conf, line); to != "" {
			table, _ := namedPath(key)
			all = append(all, Elsewhere{strings.Join(table, "."), table[len(table)-1], conf.Record(key).Value("host"), to})
		}
	}
	return all, nil
}

// movedTo is the address that this line of learned remembers, "" when it doesn't count. One that the config gives
// another device of the kind doesn't: whoever wrote it there knows more.
func movedTo(learned, conf *Dict, line string) string {
	key, prefix := movedDevice(line)
	moved := py.Fields(learned.Value(line))
	if len(moved) != 3 || !conf.Has(key) {
		return ""
	}
	kind, from, to := moved[0], moved[1], moved[2]
	if kind != "cec" && !hostRe.MatchString(to) { // cec: a port, as for AddTV
		return ""
	}
	if from == to || conf.Record(key).Value("host") != from || kindBoth(learned, conf, key) != kind {
		return ""
	}
	for _, other := range conf.Keys() {
		if other != key && strings.HasPrefix(other, prefix) && conf.Record(other).Value("host") == to && kindBoth(learned, conf, other) == kind {
			return ""
		}
	}
	return to
}

// kindBoth is the kind of a device in conf, as its commands have it.
func kindBoth(learned, conf *Dict, key string) string {
	if IsTVKey(key) {
		return cmp.Or(MergeTV(learned.Record(key), conf.Record(key)).Value("kind"), DefaultKind)
	}
	return cmp.Or(conf.Record(key).Value("kind"), DefaultSpeakerKind)
}

// fixedHost is the address that the config has for the device that key sets, when host can't take its place there: the
// config is read-only, or is written in a way that can't safely be edited. "" when it can, or when it has none.
func (c *change) fixedHost(key, host string) (string, error) {
	f, err := c.file(ConfigFile())
	if err != nil {
		return "", err
	}
	d, err := f.dict()
	if err != nil || !d.Has(key) {
		return "", err
	}
	old := d.Record(key)
	own := old.Value("host")
	if own == "" || !ConfigWritable() {
		return own, nil
	}
	table, _ := namedPath(key)
	desired := old.Copy()
	desired.Set("host", host)
	if _, err := checkedTOMLRecord(f.tomlText, table, old, desired, false); err != nil {
		return own, nil
	}
	return "", nil
}

// rememberHost notes that the device of this kind that key sets, which the config has at own, is at host.
func (c *change) rememberHost(key, kind, own, host string) error {
	if own == host {
		return c.forgetMove(key)
	}
	f, err := c.file(LearnedFile())
	if err != nil {
		return err
	}
	line, value := movedKey(key), kind+" "+own+" "+host
	if ParseSettings(f.text()).Value(line) != value {
		f.set(line, value)
	}
	s, err := c.settings()
	if err != nil {
		return err
	}
	if s.Record(key).Value("host") != host {
		return errors.New("the config can't be changed (e.g. managed by home-manager) and has another device at the new address: change the address there")
	}
	return nil
}

// forgetMove drops what's remembered of the address of the device that key sets.
func (c *change) forgetMove(key string) error {
	f, err := c.file(LearnedFile())
	if err == nil && ParseSettings(f.text()).Has(movedKey(key)) {
		f.unset(movedKey(key))
	}
	return err
}

// dropOldMoves takes the lines that don't count any more out of a learned file that changes anyway. One that stayed
// would count again for another device that gets the name and the address later.
func (c *change) dropOldMoves() error {
	f, err := c.file(LearnedFile())
	if err != nil || !f.dirty {
		return err
	}
	learned, conf, err := c.both()
	if err != nil {
		return err
	}
	for _, line := range learned.Keys() {
		if key, _ := movedDevice(line); key != "" && movedTo(learned, conf, line) == "" {
			f.unset(line)
		}
	}
	return nil
}
