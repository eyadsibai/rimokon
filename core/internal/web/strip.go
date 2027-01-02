package web

import (
	"crypto/rand"
	"encoding/json"
	"slices"

	"github.com/eyadsibai/rimokon/core/internal/remotecontrol"
)

// The caller holds b.mu. The caster currently reports its global queue without
// a destination or per-film identity. Keep its own card and commands separate.
func (b *Rimokon) bindStrip(state, tv object, seq uint64) {
	previous := b.strip
	value, ok := state["contextual"]
	b.strip = remotecontrol.Strip{}
	if !ok {
		return
	}
	delete(state, "contextual")
	raw, err := json.Marshal(value)
	var strip remotecontrol.Strip
	if err != nil || json.Unmarshal(raw, &strip) != nil {
		return
	}
	sp, _ := state["speaker"].(object)
	switch strip.Route {
	case "tv":
		if strip.Target != word(tv, "id") {
			return
		}
	case "speaker":
		if strip.Target != word(sp, "id") || word(tv, "id") != "" {
			return
		}
	case "":
		if strip.Mode != remotecontrol.Basic || len(strip.Controls) != 0 {
			return
		}
	default:
		return
	}
	// A new source invalidates any open picker. A normal poll must leave a
	// finger resting on the same button, even if the volume has changed.
	source := [5]string{word(tv, "backend"), word(tv, "id"), word(tv, "app"), strip.Route, strip.Target}
	if b.source != source || b.sourceStamp == "" || !slices.Equal(strip.Controls, previous.Controls) {
		b.source = source
		b.sourceStamp = rand.Text()
	}
	if b.instance == "" {
		b.instance = rand.Text()
	}
	strip.Instance = b.instance
	strip.Sequence, strip.Source = seq, b.sourceStamp
	b.strip = strip
	state["contextual"] = strip
}

// beginChange brackets a possible change of TV or source. An answer from
// before, or during, that change can no longer populate the status cache.
func (b *Rimokon) beginChange() func() {
	b.mu.Lock()
	b.changing++
	b.invalidate()
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.changing--
		b.invalidate()
	}
}

func (b *Rimokon) invalidate() {
	b.last = nil
	b.request++
	b.strip = remotecontrol.Strip{}
	b.sourceStamp = ""
}

// destination pins the command to the exact name that supplied this control.
// Recheck after waiting in the press queue, including when another phone has
// changed the active room in the meantime.
func (b *Rimokon) destination(body object, action remotecontrol.Action) (remotecontrol.Strip, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.strip
	available := slices.ContainsFunc(s.Controls, func(c remotecontrol.Control) bool {
		return c.Action == action && c.Enabled
	})
	if !available || s.Source == "" || word(body, "source") != s.Source || !nameRe.MatchString(s.Target) {
		return s, badRequest("the remote controls changed; choose the current control")
	}
	return s, nil
}

func (b *Rimokon) inputs(body object) (answer, error) {
	s, err := b.destination(body, remotecontrol.Inputs)
	if err != nil || s.Route != "tv" {
		return answer{}, badRequest("the TV input changed; try again")
	}
	args := b.argv("="+s.Target, "tv", "input")
	if _, given := body["id"]; given {
		id := word(body, "id")
		if !nameRe.MatchString(id) {
			return answer{}, badRequest("unknown input")
		}
		defer b.beginChange()()
		return ran(b.run(append(args, "--exact", id), usual, ""))
	}
	ok, out := b.run(append(args, "--json"), usual, "")
	if !ok {
		return answer{msg: out}, nil
	}
	list, _ := parse([]byte(out))
	rows, ok := list.([]any)
	if !ok {
		return answer{msg: "the TV didn't return its inputs"}, nil
	}
	return answer{ok: true, data: rows}, nil
}

// group says who plays along with the speaker that's shown, after another one joined it or left, or after it
// left itself.
func (b *Rimokon) group(body object) (answer, error) {
	s, err := b.destination(body, remotecontrol.Group)
	if err != nil || s.Route != "speaker" {
		return answer{}, badRequest("the speaker changed; try again")
	}
	this, other := "="+s.Target, "="+word(body, "id")
	_, named := body["id"]
	with, given := body["with"]
	_, leaves := body["leave"]
	var change []string
	switch {
	case !named && !given && !leaves:
	case !named && !given && body["leave"] == true:
		change = []string{"-s", this, "speaker", "leave"}
	case !leaves && nameRe.MatchString(word(body, "id")) && with == true:
		change = []string{"-s", other, "speaker", "join", this}
	case !leaves && nameRe.MatchString(word(body, "id")) && with == false:
		change = []string{"-s", other, "speaker", "leave"}
	default:
		return answer{}, badRequest("group takes id and with, or leave: true")
	}
	if change != nil {
		defer b.forgetStatus() // the speaker may play something else now
		if ok, out := b.rimokon(usual, "", change...); !ok {
			return answer{msg: out}, nil
		}
	}
	ok, out := b.rimokon(usual, "", "-s", this, "speaker", "group", "--json")
	if !ok {
		return answer{msg: out}, nil
	}
	said, _ := parse([]byte(out))
	group, _ := said.(object)
	speakers, listed := group["speakers"].([]any)
	others, told := group["others"].([]any)
	if !listed || !told {
		return answer{msg: "the speaker didn't say who plays along"}, nil
	}
	return answer{ok: true, data: object{"speakers": speakers, "others": others}}, nil
}
