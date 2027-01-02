package lg

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"unicode"

	"github.com/eyadsibai/rimokon/core/internal/shared/image"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
	"github.com/eyadsibai/rimokon/core/internal/shared/ws"
)

// plainLetters has the key for a letter that the keyboards have only without its accent or hamza.
var plainLetters = func() map[rune]rune {
	plain := map[rune]rune{}
	for key, letters := range map[rune]string{
		'a': "àáâãäåāăą", 'c': "çćĉċč", 'd': "ďđ", 'e': "èéêëēĕėęě", 'g': "ĝğġģ", 'h': "ĥħ", 'i': "ìíîïĩīĭįı", 'j': "ĵ",
		'k': "ķ", 'l': "ĺļľŀł", 'n': "ñńņň", 'o': "òóôõöøōŏő", 'r': "ŕŗř", 's': "śŝşšș", 't': "ţťŧț", 'u': "ùúûüũūŭůűų",
		'w': "ŵ", 'y': "ýÿŷ", 'z': "źżž", 'ا': "أإآٱ", 'ي': "ى",
	} {
		for _, letter := range letters {
			plain[letter] = key
		}
	}
	return plain
}()

// tatweel makes an Arabic word longer, and isn't a letter.
const tatweel = 'ـ'

// unit is one key press on a grid: "char" (ch), "space", "bksp" (n times) or "clear".
type unit struct {
	kind string
	ch   rune
	n    int
}

// op is what to type: "clear", "del" (n), or "text".
type op struct {
	kind string
	text string
	n    int
}

// gridUnits splits ops into single key presses.
func gridUnits(ops []op) []unit {
	var units []unit
	for _, o := range ops {
		switch o.kind {
		case "clear":
			units = append(units, unit{kind: "clear"})
		case "del":
			if o.n > 0 && len(units) > 0 && units[len(units)-1].kind == "bksp" { // one press after another
				units[len(units)-1].n += o.n
			} else if o.n > 0 {
				units = append(units, unit{kind: "bksp", n: o.n})
			}
		default:
			for _, ch := range textfmt.ASCIIDigits(textfmt.Lower(o.text)) {
				if plain, ok := plainLetters[ch]; ok {
					ch = plain
				}
				switch {
				case textfmt.IsSpace(ch):
					units = append(units, unit{kind: "space"})
				case ch != tatweel && !unicode.In(ch, unicode.Mn, unicode.Cf): // (accents and vowels that follow their letter)
					units = append(units, unit{kind: "char", ch: ch})
				}
			}
		}
	}
	return units
}

// leftOut says that the app's keyboard doesn't have some of the letters to type, and what it has; "" when it has
// them all. Anything else without a key, a hyphen say, is left out without a word: it matters little in a search.
func leftOut(appID string, units []unit) string {
	ga := gridApp(appID)
	if ga == nil {
		return ""
	}
	if !slices.ContainsFunc(units, func(u unit) bool {
		return unicode.IsLetter(u.ch) && !slices.ContainsFunc(ga.layouts, func(l layout) bool {
			_, has := l.g.find(u.ch)
			return has
		})
	}) {
		return ""
	}
	keys := "a to z and digits"
	if layoutNamed(ga.layouts, "ar") != nil {
		keys = "Arabic letters, " + keys
	}
	return ga.title + "'s keyboard has only " + keys + ", so some letters were left out"
}

// fatal says whether a screenshot's failure ends grid typing (the TV refused, or the
// connection went), rather than being something to look past.
func fatal(err error) bool {
	var te tvError
	var lost errLost
	return errors.As(err, &te) || errors.As(err, &lost)
}

// gridTyper is one run of typing on an app's letter grid: what's left to type, and where the
// highlight is, as the screenshots and the keys sent say.
type gridTyper struct {
	call    caller
	sock    *ws.Conn
	title   string // the app's name
	layouts []layout
	before  []layout    // the app's older keyboard
	units   *[]unit     // what's left to type
	last    *image.Shot // the latest screenshot, nil when it can't be trusted to be current
	gap     float64     // seconds between arrows; longer once the app is seen dropping them

	layout string          // the layout on screen
	pos    gpos            // the highlight on it
	memo   int             // the column UP from a bottom key returns to, -1 when not known
	known  map[string]bool // the layouts whose letters were seen to be on their keys

	seen bool // the app's box showed a letter that was typed
	full bool // it has no room for more: what's typed doesn't show

	tries    int // walks in a row that ended somewhere unexpected
	switches int // presses of the alphabets' toggle in a row that didn't switch
}

// gridType types units on the app's letter grid, removing edits whose writes
// succeeded even if a confirmation later fails. The remaining units are what
// to retry after an error. Returns a message
// saying why it stopped, or "" when all of it went; err for what failed underneath
// (a screenshot, the connection), or a gridFault when there's no use in trying again.
// progress hears how many are left.
//
// All of it, call included, is on the caller's goroutine: the pipe numbers its requests there.
//
// Before each OK it checks on a fresh screenshot that the intended key is highlighted,
// and walks again from wherever the highlight really is if not: an app busy loading
// results can drop or delay a press. After it, it waits until the app's box shows the letter,
// so that what's in the box is what was asked for, as far as it got.
func gridType(ctx context.Context, call caller, sock *ws.Conn, appID string, units *[]unit, progress func(int)) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if progress == nil {
		progress = func(int) {}
	}
	ga := gridApp(appID)
	if ga == nil { // The foreground app has no known layout.
		return "", keyError{appID}
	}
	t := &gridTyper{call: call, sock: sock, title: ga.title, layouts: ga.layouts, before: ga.before, units: units, gap: gridGapLeast, known: map[string]bool{}}
	if msg, err := t.find(ctx, 0, nil); msg != "" || err != nil {
		return msg, err
	}
	for len(*units) > 0 {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		progress(len(*units))
		if msg, err := t.next(ctx); msg != "" || err != nil {
			return msg, err
		}
	}
	progress(0)
	return "", nil
}

// next walks to the first unit's key and presses it, or only finds out where the highlight
// is when it isn't there after the walk: the unit then waits for the next call.
func (t *gridTyper) next(ctx context.Context) (string, error) {
	u := (*t.units)[0]
	to, ok := t.target(u)
	if !ok {
		*t.units = (*t.units)[1:] // not on this keyboard
		return "", nil
	}
	there, msg, err := t.walk(ctx, to)
	if !there {
		return msg, err
	}
	field := t.grid().field
	switch {
	case u.kind == "char" && to.layout == "" && field != nil && !t.full:
		t.switches = 0
		return "", t.pressLetter(ctx, field)
	case u.kind == "bksp" || u.kind == "clear":
		t.full = false // there's room again
	default: // a space can't be seen at the end of the text, and the layout toggle types nothing
		field = nil
	}
	if u.kind == "clear" && to.presses == 0 {
		return t.pressClearBelow(ctx)
	}
	sent, err := t.pressOK(ctx, to.presses, field)
	if to.layout != "" {
		if err != nil {
			return "", err
		}
		return t.switched(ctx, to.layout)
	}
	t.consume(sent, to.presses)
	if err != nil {
		return "", err
	}
	t.switches = 0
	return "", nil
}

// gridTarget is the key to press for a unit: a cell or, without one, a bottom key by name.
type gridTarget struct {
	cell    *cell
	key     string
	presses int    // 0: not this one, but the Clear key below it
	layout  string // the layout the key switches to, "" when it types
}

// target is the key for u on the layout on screen, or the toggle when u is on another one.
// Not ok when it's on none.
func (t *gridTyper) target(u unit) (to gridTarget, ok bool) {
	g := t.grid()
	switch u.kind {
	case "char":
		if c, ok := g.find(u.ch); ok {
			return gridTarget{cell: &c, presses: 1}, true
		}
		for _, l := range t.layouts {
			if _, ok := l.g.find(u.ch); ok {
				return gridTarget{key: "toggle", presses: 1, layout: l.name}, true
			}
		}
		return gridTarget{}, false
	case "clear":
		for _, b := range g.bottom {
			if b.name == "clear" {
				return gridTarget{key: "clear", presses: 1}, true
			}
		}
		if g.clearBelow > 0 {
			return gridTarget{key: "bksp"}, true // then step down to the Clear key
		}
		return gridTarget{key: "bksp", presses: gridClearDeletes}, true
	case "bksp":
		return gridTarget{key: "bksp", presses: u.n}, true
	}
	return gridTarget{key: u.kind, presses: 1}, true
}

// gridClearDeletes is how many backspaces clear a search with no Clear key: more than one holds.
const gridClearDeletes = 30

// pressClearBelow steps from backspace down to the Clear key and presses it.
func (t *gridTyper) pressClearBelow(ctx context.Context) (string, error) {
	g := t.grid()
	if err := t.arrows(ctx, slices.Repeat([]string{"DOWN"}, g.clearBelow)); err != nil {
		return "", err
	}
	gridSleep(ctx, 0.25)
	img, err := t.capture(ctx)
	if err != nil {
		return "", err
	}
	if hit, ok := gridLocate(img, t.layouts); ok && hit.pos.via && hit.pos.name == "clear" {
		sent, err := t.pressOK(ctx, 1, g.field)
		t.consume(sent, 1)
		if err != nil {
			return "", err
		}
	} else {
		(*t.units)[0] = unit{kind: "bksp", n: gridClearDeletes} // didn't find it: delete instead
	}
	return t.find(ctx, 0.25, nil)
}

// switched finds the highlight after a press of the toggle. The other layout opens on its
// first key, but a busy app can drop or delay the switch: the letter is planned from what
// the screen shows.
func (t *gridTyper) switched(ctx context.Context, to string) (string, error) {
	if msg, err := t.find(ctx, 0.4, &located{to, gpos{}}); msg != "" || err != nil {
		return msg, err
	}
	if t.layout != to {
		t.switches++
		if t.switches > 3 {
			return fmt.Sprintf("%s's letters didn't switch to the other alphabet; try again", t.title), nil
		}
	}
	return "", nil
}

// consume takes what was sent off the first unit.
// A partially sent multi-press unit is either grouped backspaces or a clear
// implemented as repeated backspaces. Retry only the remaining deletions.
// A nonpositive count has no presses left.
func (t *gridTyper) consume(sent, total int) {
	if sent >= total {
		*t.units = (*t.units)[1:]
	} else if sent > 0 {
		(*t.units)[0] = unit{kind: "bksp", n: total - sent}
	}
}

// pressLetter presses OK on a letter, and waits until the box shows it. One that doesn't show ends the
// typing: the next ones would only go astray as well, or leave a word with a letter missing.
func (t *gridTyper) pressLetter(ctx context.Context, field *box) error {
	before := t.last
	if before == nil {
		var err error
		if before, err = t.capture(ctx); err != nil {
			return err
		}
	}
	if err := t.press(ctx, "ENTER"); err != nil {
		return err
	}
	t.consume(1, 1)
	w := &boxWatch{field: field, before: before}
	for range 2 { // a busy app gets twice the time that a delete does
		shows, err := t.awaitChange(ctx, w)
		switch {
		case err != nil:
			return err
		case shows:
			t.seen = true
			return nil
		case t.last == nil: // it can't be looked at
			return nil
		case boxFull(t.last, field):
			t.full = true
			return nil
		}
	}
	if t.seen {
		return gridFault("a letter didn't show up in " + t.title + "'s search box, so typing stopped there: look at the TV")
	}
	return gridFault("the letters don't show up in " + t.title + "'s search box: the app may have changed, so pick them with the arrows")
}

// pressOK presses OK times over, each once the last one shows in field (nil: nothing to
// watch). It reports how many were sent even if the later screenshot fails:
// they may have reached the TV. A failed send itself is unconfirmed.
func (t *gridTyper) pressOK(ctx context.Context, times int, field *box) (sent int, err error) {
	for sent < times {
		before := t.last
		if field != nil && before == nil {
			if before, err = t.capture(ctx); err != nil {
				return sent, err
			}
		}
		if err := t.press(ctx, "ENTER"); err != nil {
			return sent, err
		}
		sent++
		if field == nil {
			gridSleep(ctx, 0.15)
			if err := ctx.Err(); err != nil {
				return sent, err
			}
			continue
		}
		shows, err := t.awaitChange(ctx, &boxWatch{field: field, before: before})
		if err != nil {
			return sent, err
		}
		if !shows {
			field = nil // watching it is no use: the presses left go out unwatched
		}
	}
	return sent, nil
}

// awaitChange waits for what w looks for. False, with no error, when it doesn't come (the box
// was empty, say) or the screen can't be looked at, which leaves t.last nil.
func (t *gridTyper) awaitChange(ctx context.Context, w *boxWatch) (bool, error) {
	deadline := time.Now().Add(2500 * time.Millisecond)
	for {
		gridSleep(ctx, 0.2)
		img, err := t.capture(ctx)
		if err != nil {
			if stop := ctx.Err(); stop != nil {
				return false, stop
			}
			if fatal(err) {
				return false, err
			}
			t.last = nil
			return false, nil
		}
		t.last = img
		if w.changed(img) {
			return true, nil
		}
		if time.Now().After(deadline) {
			return false, nil
		}
	}
}

// press sends one key, unless ctx is done.
func (t *gridTyper) press(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := press(t.sock, key); err != nil {
		return errLost{err}
	}
	return nil
}

// capture is a screenshot, or ctx's error once it's done.
func (t *gridTyper) capture(ctx context.Context) (*image.Shot, error) {
	img, err := tvScreenshot(func(uri string) (*jsonv.Object, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p, err := t.call(uri)
		if stop := ctx.Err(); stop != nil {
			return nil, stop
		}
		return p, err
	})
	if stop := ctx.Err(); stop != nil {
		return nil, stop
	}
	return img, err
}

// A simulator can show the result of a key much sooner than a physical TV.
var gridSecond = time.Second

// gridSleep is a wait between steps; it ends early when ctx is done, and the next request
// fails (the caller aborts the connection then).
func gridSleep(ctx context.Context, secs float64) {
	t := time.NewTimer(time.Duration(secs * float64(gridSecond)))
	defer t.Stop()
	select {
	case <-t.C:
	case <-ctx.Done():
	}
}
