package web

import (
	"slices"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
)

// A finger that stays on a key of the page. Where the TV takes that (its pipe's hold_keys), the key is pressed
// once and let go once, and the TV repeats it by itself, quicker and quicker. The page says every second that
// the finger is still there: a phone that goes away says nothing, and then the key is let go all the same.

// stillThere is how long the page may say nothing before its key is let go.
var stillThere = 2500 * time.Millisecond

// heldKey is the key that the page holds down on the TV.
type heldKey struct {
	id, key string // id is the page's own, for this one hold
	pipe    *pipe
	quiet   *time.Timer // lets it go, unless the page says that the finger is still there
}

func heldOrNot(held bool) answer { return answer{ok: true, data: object{"held": held}} }

// hold presses a key and leaves it down. It's pressed once instead, before anything that comes after it, on a TV
// that can't be told that, for a key that can't be held, and once the finger has left.
func (b *Rimokon) hold(body object) (answer, error) {
	key, id := keys[word(body, "key")], word(body, "id")
	if key == "" {
		return answer{}, badRequest("unknown key")
	}
	if !nameRe.MatchString(id) {
		return answer{}, badRequest("a hold needs an id")
	}
	return b.inTurn(&b.keys, body, false, func(t turn) answer {
		once := func() answer {
			a := b.press(key, t)
			a.data = object{"held": false}
			return a
		}
		p, why := b.holder(key, t)
		if why != "" {
			return answer{msg: why}
		}
		if p == nil || b.hasLeft(id) {
			return once()
		}
		if changesScreen(key) {
			defer b.beginChange()()
		}
		switch how, why := b.give(p, "hold "+key, t); how {
		case noPipe:
			return once()
		case notSent:
			return answer{msg: why}
		}
		b.mu.Lock()
		if b.pipe == p { // (else it let go as it ended)
			b.held = &heldKey{id, key, p, time.AfterFunc(stillThere, func() { b.release(object{"id": id}) })}
		}
		left := b.left == id
		b.mu.Unlock()
		if left { // while it was on its way
			b.letGo(t, id)
		}
		return heldOrNot(true)
	})
}

// holder is the TV's pipe, if it takes a hold of this key, which its first line says; why is what to say when
// nobody can tell.
func (b *Rimokon) holder(key string, t turn) (p *pipe, why string) {
	if p, _, why = b.openedPipe(t); p == nil {
		return nil, why
	}
	late := time.NewTimer(time.Until(t.made.Add(keypress.Longest())))
	defer late.Stop()
	select {
	case <-p.ready:
		if !slices.Contains(p.holds, key) {
			p = nil
		}
		return p, ""
	case <-p.ended:
		return nil, p.whyEnded(t)
	case <-t.queue.over:
		return nil, switched
	case <-late.C:
		return nil, silent
	}
}

// stillHeld is the page saying that the finger is still there.
func (b *Rimokon) stillHeld(body object) (answer, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	h := b.held
	return heldOrNot(h != nil && h.id == word(body, "id") && !h.pipe.isOver() && h.quiet.Reset(stillThere)), nil
}

// release is the finger leaving. A hold that's still on its way then isn't begun, or ends as it begins.
func (b *Rimokon) release(body object) (answer, error) {
	id := word(body, "id")
	if !nameRe.MatchString(id) {
		return answer{}, badRequest("a release needs the hold's id")
	}
	b.mu.Lock()
	b.left = id
	held := b.held != nil && b.held.id == id
	b.mu.Unlock()
	if !held {
		return answer{ok: true}, nil
	}
	return b.inTurn(&b.keys, object{}, true, func(t turn) answer { return b.letGo(t, id) })
}

func (b *Rimokon) hasLeft(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.left == id
}

// letGo lets go of the key that's held: of any, or of the one with this id. It's for the keys' turn (inTurn).
func (b *Rimokon) letGo(t turn, id string) answer {
	b.mu.Lock()
	h := b.held
	if h == nil || id != "" && h.id != id || h.pipe.isOver() {
		b.mu.Unlock()
		return answer{ok: true}
	}
	b.holdEnds()
	b.mu.Unlock()
	if changesScreen(h.key) {
		defer b.beginChange()()
	}
	t.made, t.typed = time.Now(), false // it's never too late for this
	how, why := b.give(h.pipe, "release "+h.key, t)
	return answer{ok: how != notSent, msg: why}
}

// holdEnds is for a key that its pipe lets go of, or has. The caller has b.mu.
func (b *Rimokon) holdEnds() {
	if b.held != nil {
		b.held.quiet.Stop()
		b.held = nil
	}
}
