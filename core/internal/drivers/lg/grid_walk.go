package lg

import (
	"context"
	"fmt"

	"github.com/eyadsibai/rimokon/core/internal/shared/image"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// Moving the highlight on a letter grid: finding it, planning the arrows to a key, and
// walking them.

// Seconds between arrows, at least and at most.
const gridGapLeast, gridGapMost = 0.15, 0.6

// grid is the layout on screen.
func (t *gridTyper) grid() *grid { return layoutNamed(t.layouts, t.layout) }

// find looks where the highlight is and plans from there; a message when no grid shows.
func (t *gridTyper) find(ctx context.Context, settle float64, expect *located) (string, error) {
	at, err := t.where(ctx, settle, expect)
	if err != nil {
		return "", err
	}
	if at == nil {
		return t.lost(), nil
	}
	t.stand(*at)
	return "", nil
}

func (t *gridTyper) lost() string {
	return fmt.Sprintf("open %s's search first: its letter grid isn't on the screen", t.title)
}

// stand takes the highlight to be at at, however it got there.
func (t *gridTyper) stand(at located) { t.layout, t.pos, t.memo = at.layout, at.pos, -1 }

// where locates the highlight, stepping back onto the grid when it's in the results
// beside the letters or on a known extra key. Anywhere but expect is only believed once
// two screenshots agree, and another keyboard than the known one once four do: the known
// one may still be sliding in. nil when no grid shows.
func (t *gridTyper) where(ctx context.Context, settle float64, expect *located) (*located, error) {
	var seen *located
	changed := 0
	coming := 0 // looks left for the letters to come back from under the TV's screen saver
	for range 12 {
		gridSleep(ctx, settle)
		img, err := t.capture(ctx)
		if err != nil {
			return nil, err
		}
		t.last = img
		if t.before != nil && !gridVisible(img, t.layouts) && gridVisible(img, t.before) {
			t.layouts = t.before
		}
		found, ok := gridLocate(img, t.layouts)
		if t.unknown(img, found, ok) {
			if changed++; changed == 4 {
				return nil, gridFault(t.title + "'s keyboard has changed and Rimokon doesn't know the new one yet: pick the letters with the arrows")
			}
			seen, settle = nil, 0.5
			continue
		}
		changed = 0
		if ok && !found.pos.via {
			if expect == nil || found == *expect || seen != nil && found == *seen {
				return &found, nil
			}
			seen, settle = &found, 0.35
			continue
		}
		seen = nil
		back := found.pos.key
		if !ok {
			if back = t.towardGrid(img); back == "" {
				if coming > 0 {
					coming, settle = coming-1, 0.4
					continue
				}
				if !t.screenSaver(ctx) {
					return nil, nil
				}
				back, coming = t.aside(), 3
			}
		}
		if err := t.press(ctx, back); err != nil {
			return nil, err
		}
		settle = 0.4
	}
	return nil, gridFault("the highlight doesn't come back to " + t.title + "'s letters: put it on one with the arrows, then try again")
}

// unknown says whether the screen has a letter grid that isn't one of the app's layouts: other letters on
// the keys around the highlight, or keys elsewhere. A layout's letters are looked at until they fit.
func (t *gridTyper) unknown(img *image.Shot, found located, ok bool) bool {
	if ok && t.known[found.layout] {
		return false
	}
	if ok {
		if fit, known := lettersFit(img, layoutNamed(t.layouts, found.layout)); known {
			t.known[found.layout] = fit
			return !fit
		}
	}
	return !gridVisible(img, t.layouts) && gridElsewhere(img)
}

// towardGrid is the arrow back to letters that show with no key of theirs highlighted: the
// results sit beside them, right of them for a left-to-right app. "" when none show.
func (t *gridTyper) towardGrid(img *image.Shot) string {
	switch {
	case !gridVisible(img, t.layouts):
		return ""
	case t.layouts[0].g.ltr:
		return "LEFT"
	}
	return "RIGHT"
}

// screenSaver says whether the TV's own screen saver covers the app, as it does two minutes after the last key.
func (t *gridTyper) screenSaver(ctx context.Context) bool {
	if ctx.Err() != nil {
		return false
	}
	p, err := t.call("ssap://com.webos.service.tvpower/power/getPowerState")
	return err == nil && jsonv.Str(p.Get("state")) == "Screen Saver"
}

// aside is the key that ends the screen saver. Any does, and does nothing else. This one would at most go to the
// results, which towardGrid comes back from.
func (t *gridTyper) aside() string {
	if t.layouts[0].g.ltr {
		return "RIGHT"
	}
	return "LEFT"
}

// walk moves the highlight to a key, and says whether it's there, by a fresh screenshot. When
// it isn't, the typer knows where it really is, to plan again from; after too many such walks
// there's a message instead.
func (t *gridTyper) walk(ctx context.Context, to gridTarget) (there bool, msg string, err error) {
	moves, end, memo := gridWalk(t.grid(), cell{t.pos.r, t.pos.c}, t.memo, to.cell, to.key)
	if err := t.arrows(ctx, moves); err != nil {
		return false, "", err
	}
	expect := located{t.layout, gpos{r: end.r, c: end.c}}
	if len(moves) > 0 {
		at, err := t.where(ctx, 0.25, &expect)
		if err != nil {
			return false, "", err
		}
		if at == nil {
			return false, t.lost(), nil
		}
		if *at != expect { // re-plan from where the highlight really is
			t.stand(*at)
			t.tries++
			t.gap = min(gridGapMost, t.gap*2) // presses went missing: the app is busy, go slower
			if t.tries > 6 {
				return false, fmt.Sprintf("the highlight on %s's letters keeps landing somewhere unexpected; try again", t.title), nil
			}
			return false, "", nil
		}
		// Landed where planned: ease back toward full speed
		t.gap = max(gridGapLeast, t.gap*0.7)
	}
	t.tries = 0
	t.pos, t.memo = expect.pos, memo
	return true, "", nil
}

// arrows presses keys, gap apart.
func (t *gridTyper) arrows(ctx context.Context, keys []string) error {
	for _, k := range keys {
		if err := t.press(ctx, k); err != nil {
			return err
		}
		gridSleep(ctx, t.gap)
	}
	return nil
}

// gridWalk is the arrow presses from pos to a cell or a bottom key (by name). memo is the
// column UP from a bottom key returns to, when known (-1: not). Returns the presses,
// where they end, and the memo there.
func gridWalk(g *grid, pos cell, memo int, toCell *cell, toKey string) ([]string, cell, int) {
	r, c := pos.r, pos.c
	var keys []string
	fwd := func(n int) {
		k := "RIGHT"
		if (n > 0) != g.ltr {
			k = "LEFT"
		}
		for i := 0; i < abs(n); i++ {
			keys = append(keys, k)
		}
	}
	vert := func(from, to int) {
		k := "DOWN"
		if to <= from {
			k = "UP"
		}
		for i := 0; i < abs(to-from); i++ {
			keys = append(keys, k)
		}
	}
	upOut := func() {
		i := g.special(c)
		if g.upFirst || memo < 0 && g.sideUp {
			memo = g.bottom[i].lo
		} else if g.bottom[i].name == "space" && memo < 0 {
			fwd(1) // unsure where UP from the space bar lands: step off it first
			i++
		}
		if memo >= 0 {
			c = memo
		} else {
			c = g.bottom[i].lo
		}
		keys = append(keys, "UP")
		r, memo = g.B-1, -1
	}
	if toCell != nil {
		if r == g.B {
			upOut()
		}
		vert(r, toCell.r)
		fwd(toCell.c - c)
		return keys, *toCell, -1
	}
	i := 0
	for j, b := range g.bottom {
		if b.name == toKey {
			i = j
			break
		}
	}
	lo, hi := g.bottom[i].lo, g.bottom[i].hi
	if r == g.B {
		j := g.special(c)
		fwd(i - j)
		if i != j {
			memo = -1
		}
	} else {
		// enter from a known column; all but the space bar from their first one
		col := lo
		if toKey == "space" {
			col = min(max(c, lo), hi)
		}
		if r != g.B-1 || c != col {
			vert(r, g.B-1)
			fwd(col - c)
		}
		keys = append(keys, "DOWN")
		memo = col
	}
	return keys, cell{g.B, lo}, memo
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
