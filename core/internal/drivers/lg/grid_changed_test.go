package lg

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/py"
	"github.com/eyadsibai/rimokon/core/internal/shared/image"
)

// An app's keyboard isn't the known one any more, or what's typed doesn't show.

const (
	unknownKeyboard = "'s keyboard has changed and Rimokon doesn't know the new one yet: pick the letters with the arrows"
	plexNothing     = "the letters don't show up in Plex's search box: the app may have changed, so pick them with the arrows"
	plexStopped     = "a letter didn't show up in Plex's search box, so typing stopped there: look at the TV"
)

// drawnWidths is how wide two fonts draw the letters at 18 pixels: Noto Sans, and Noto Kufi Arabic for the Arabic ones.
var drawnWidths = map[rune]int{
	'a': 8, 'b': 9, 'c': 7, 'd': 9, 'e': 8, 'f': 7, 'g': 9, 'h': 9, 'i': 2, 'j': 4, 'k': 8, 'l': 2, 'm': 14,
	'n': 9, 'o': 9, 'p': 9, 'q': 9, 'r': 6, 's': 7, 't': 6, 'u': 9, 'v': 9, 'w': 14, 'x': 8, 'y': 9, 'z': 7,
	'1': 4, '2': 8, '3': 8, '4': 10, '5': 8, '6': 8, '7': 8, '8': 8, '9': 8, '0': 8,
	'ا': 2, 'ب': 11, 'ت': 11, 'ث': 11, 'ج': 9, 'ح': 9, 'خ': 9, 'د': 7, 'ذ': 7, 'ر': 4, 'ز': 4, 'س': 19, 'ش': 19,
	'ص': 19, 'ض': 19, 'ط': 13, 'ظ': 13, 'ع': 7, 'غ': 8, 'ف': 15, 'ق': 13, 'ك': 11, 'ل': 9, 'م': 10, 'ن': 9,
	'ه': 12, 'و': 7, 'ي': 13, 'ة': 8, 'ئ': 13, 'ء': 7, 'ؤ': 7,
	'ñ': 9, '-': 5,
}

// typing types text on tv in app, for a minute at most: how it ended, and what's left.
func typing(t *testing.T, tv *fakePlex, app, text string) (why string, left int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	call, sock := onTV(t, tv, nil)
	units := letters(text)
	msg, err := gridType(ctx, call, sock, app, &units, nil)
	sock.Close(10 * time.Second) // once it answers, the TV has had every key: typing waits for no box that it doesn't know
	var fault gridFault
	switch {
	case errors.As(err, &fault):
		msg = fault.Error()
	case err != nil:
		t.Fatalf("typing: %v", err)
	}
	return msg, len(units)
}

// watched is after how many keys at least so many pictures were taken, to see what the key did. There are at most
// fifty in a second, and fewer on a busy computer: so it says how long a letter was waited for, and never too much.
func (f *fakePlex) watched(pictures int) (keys int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, n := range f.looks {
		if n >= pictures {
			keys++
		}
	}
	return keys
}

// withRows is g with other letters on its keys.
func withRows(g *grid, rows ...string) *grid {
	other := *g
	other.rows = nil
	for _, r := range rows {
		other.rows = append(other.rows, []rune(r))
	}
	return &other
}

// shifted is g with each key's letter on a key n later, and the last ones first.
func shifted(g *grid, n int) *grid {
	var all []rune
	for _, r := range g.rows {
		all = append(all, r...)
	}
	all = append(slices.Clone(all[len(all)-n:]), all[:len(all)-n]...)
	var rows []string
	for i := range g.rows {
		rows = append(rows, string(all[i*len(g.xs):(i+1)*len(g.xs)]))
	}
	return withRows(g, rows...)
}

// The known keyboards, in a real font's widths, are typed on. With other letters on the same keys nothing is
// pressed.
func TestGridNoticesOtherLetters(t *testing.T) {
	t.Parallel()
	plex, prime := layoutsOf("cdp-30")[0].g, layoutsOf("amazon")[0].g
	shahid := layoutsOf("net.mbc.shahid-lgapp")
	ar, en := layoutNamed(shahid, "ar"), layoutNamed(shahid, "en")
	for _, tc := range []struct {
		name, app, title, text string
		known                  *grid
		changed                []*grid
	}{
		{"Plex", "cdp-30", "Plex", "ba", plex, []*grid{
			shifted(plex, 10), shifted(plex, 6), shifted(plex, 1), shifted(plex, 35),
			withRows(plex, "qwerty", "uiopas", "dfghjk", "lzxcvb", "nm1234", "567890"),
			withRows(plex, "fedcba", "lkjihg", "rqponm", "xwvuts", "4321zy", "098765"),
			withRows(plex, "abcdef", "ghijkl", "mnñopq", "rstuvw", "xyz123", "456789"), // one letter more, as in Spanish
			withRows(plex, "abcdef", "ghijkl", "mnoprs", "tuvwxy", "z12345", "67890-"), // and one less
		}},
		{"Prime Video", "amazon", "Prime Video", "ba", prime, []*grid{shifted(prime, 10), shifted(prime, 1)}},
		{"Shahid in Arabic", "net.mbc.shahid-lgapp", "Shahid", "با", ar, []*grid{shifted(ar, 10), shifted(ar, 1), shifted(ar, 41)}},
		{"Shahid in English", "net.mbc.shahid-lgapp", "Shahid", "ba", en, []*grid{shifted(en, 10), shifted(en, 1)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tv := &fakePlex{g: tc.known, memo: -1, labels: drawnWidths}
			if why, _ := typing(t, tv, tc.app, tc.text); why != "" {
				t.Errorf("the known keyboard: %q", why)
			}
			if typed, _ := tv.got(); typed != tc.text {
				t.Errorf("typed %q on the known keyboard", typed)
			}
			for _, g := range tc.changed {
				tv := &fakePlex{g: g, memo: -1, labels: drawnWidths}
				why, left := typing(t, tv, tc.app, tc.text)
				if _, keys := tv.got(); why != tc.title+unknownKeyboard || left != 2 || len(keys) != 0 {
					t.Errorf("with %q first: %q, %d left, pressed %v", string(g.rows[0]), why, left, keys)
				}
			}
		})
	}
}

// The TV's own pointer, or a message, may cover a key. That's no other keyboard.
func TestGridTypesWithAKeyCovered(t *testing.T) {
	t.Parallel()
	for app, covered := range map[string]string{"cdp-30": "ilw0", "net.mbc.shahid-lgapp": "اس0"} {
		for _, ch := range covered {
			tv := &fakePlex{g: layoutsOf(app)[0].g, memo: -1, labels: drawnWidths, pointer: ch}
			text := string(tv.g.rows[1][:2])
			why, _ := typing(t, tv, app, text)
			if typed, _ := tv.got(); why != "" || typed != text {
				t.Errorf("%s with %c covered: %q, typed %q", app, ch, why, typed)
			}
		}
	}
}

// The other alphabet has changed, and the one on the screen hasn't: that shows once it's switched to.
func TestGridNoticesTheOtherAlphabetsLetters(t *testing.T) {
	t.Parallel()
	shahid := layoutsOf("net.mbc.shahid-lgapp")
	en := layoutNamed(shahid, "en")
	tv := &fakePlex{g: en, memo: -1, labels: drawnWidths, layouts: []layout{{"ar", shifted(layoutNamed(shahid, "ar"), 1)}, {"en", en}}}
	why, left := typing(t, tv, "net.mbc.shahid-lgapp", "aبb")
	if typed, _ := tv.got(); why != "Shahid"+unknownKeyboard || typed != "a" || left != 2 {
		t.Errorf("%q, typed %q, %d left", why, typed, left)
	}
}

// Keys at other places than the known ones: the keyboard is there, but it isn't the known one.
func TestGridNoticesKeysElsewhere(t *testing.T) {
	t.Parallel()
	elsewhere := *layoutsOf("cdp-30")[0].g
	elsewhere.xs, elsewhere.ys = []int{300, 344, 388, 432, 476, 520}, []int{100, 144, 188, 232, 276, 320}
	tv := &fakePlex{g: &elsewhere, memo: -1, labels: drawnWidths}
	why, left := typing(t, tv, "cdp-30", "ab")
	if _, keys := tv.got(); why != "Plex"+unknownKeyboard || left != 2 || len(keys) != 0 {
		t.Errorf("%q, %d left, pressed %v", why, left, keys)
	}
}

// A keyboard that's sliding in as typing begins is elsewhere for a moment. It's looked at again.
func TestGridWaitsForAKeyboardThatSlidesIn(t *testing.T) {
	t.Parallel()
	known := layoutsOf("cdp-30")[0].g
	sliding := *known
	sliding.ys = []int{205, 241, 277, 313, 349, 385}
	tv := &fakePlex{g: &sliding, memo: -1, labels: drawnWidths}
	call, sock := onTV(t, tv, nil)
	looks := 0
	units := letters("ab")
	msg, err := gridType(t.Context(), func(uri string) (*py.Object, error) {
		if looks++; looks == 2 {
			tv.mu.Lock()
			tv.g = known
			tv.mu.Unlock()
		}
		return call(uri)
	}, sock, "cdp-30", &units, nil)
	if typed, _ := tv.got(); msg != "" || err != nil || typed != "ab" {
		t.Errorf("%q, %v, typed %q", msg, err, typed)
	}
}

// The box never shows what's typed: typing stops at the first letter, and doesn't wait for each of the others.
func TestGridStopsWhenLettersDontShow(t *testing.T) {
	t.Parallel()
	for _, app := range []struct{ id, title string }{{"cdp-30", "Plex"}, {"amazon", "Prime Video"}} {
		tv := &fakePlex{g: layoutsOf(app.id)[0].g, memo: -1, blank: true}
		why, left := typing(t, tv, app.id, "abcdefghij")
		want := strings.ReplaceAll(plexNothing, "Plex", app.title)
		if typed, _ := tv.got(); why != want || typed != "a" || left != 9 {
			t.Errorf("%q, typed %q, %d left", why, typed, left)
		}
		if tv.watched(260) != 0 { // five seconds have 250
			t.Error("it waited for longer than five seconds")
		}
	}
}

// Shahid's search box was never measured, so nothing is said of it.
func TestGridDoesntWatchABoxItDoesntKnow(t *testing.T) {
	t.Parallel()
	tv := &fakePlex{g: layoutNamed(layoutsOf("net.mbc.shahid-lgapp"), "en"), memo: -1, blank: true}
	why, left := typing(t, tv, "net.mbc.shahid-lgapp", "abab")
	if typed, _ := tv.got(); why != "" || typed != "abab" || left != 0 {
		t.Errorf("%q, typed %q, %d left", why, typed, left)
	}
}

// What's typed past the end of the box doesn't show, which isn't the keyboard's fault. It's all typed, without
// waiting for each letter.
func TestGridTypesPastTheEndOfTheBox(t *testing.T) {
	t.Parallel()
	g := layoutsOf("cdp-30")[0].g
	tv := &fakePlex{g: g, memo: -1, typed: []rune(strings.Repeat("x", 16)), room: 18}
	why, left := typing(t, tv, "cdp-30", strings.Repeat("ab", 8))
	if typed, _ := tv.got(); why != "" || left != 0 || typed != strings.Repeat("x", 16)+strings.Repeat("ab", 8) {
		t.Errorf("%q, typed %q, %d left", why, typed, left)
	}
	if n := tv.watched(20); n > 3 { // one is, to see that the box is full
		t.Errorf("it waited for %d letters", n)
	}
}

// Letters that come late are waited for, each before the next one is pressed. At the first that never comes,
// typing stops: what is in the box is the beginning of the word.
func TestGridWaitsForLettersUntilOneDoesntCome(t *testing.T) {
	t.Parallel()
	// never loses the nth OK
	never := func(nth int) func(int, string) bool {
		oks := 0
		return func(_ int, name string) bool {
			if name == "ENTER" {
				oks++
			}
			return name == "ENTER" && oks == nth
		}
	}
	late := func(nth int) func(int) time.Duration {
		return func(n int) time.Duration {
			if n == nth {
				return 4 * time.Second
			}
			return 0
		}
	}
	for _, tc := range []struct {
		name, text, typed, why string
		left                   int
		slow                   func(int) time.Duration
		drops                  func(int, string) bool
	}{
		{name: "the first is late", text: "abcd", typed: "abcd", slow: late(1)},
		{name: "the last is late", text: "abcd", typed: "abcd", slow: late(4)},
		{name: "the first is lost", text: "abcd", why: plexNothing, left: 3, drops: never(1)},
		{name: "one is lost", text: "abcd", typed: "ab", why: plexStopped, left: 1, drops: never(3)},
		{name: "the last is lost", text: "abcd", typed: "abc", why: plexStopped, drops: never(4)},
		{name: "a space doesn't show", text: "a b", typed: "a b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tv := &fakePlex{g: layoutsOf("cdp-30")[0].g, memo: -1, slow: tc.slow, drops: tc.drops}
			why, left := typing(t, tv, "cdp-30", tc.text)
			if typed, keys := tv.got(); why != tc.why || typed != tc.typed || left != tc.left {
				t.Errorf("%q, typed %q, %d left (keys %v)", why, typed, left, keys)
			}
		})
	}
}

// An i or an l changes no more of the box than its caret does when it blinks. It stays there, so it's seen all the
// same, and a caret in a box that shows no letters isn't taken for one.
func TestGridSeesThinLettersAndNotTheCaret(t *testing.T) {
	t.Parallel()
	for _, caret := range []time.Duration{0, 500 * time.Millisecond} {
		tv := &fakePlex{g: layoutsOf("cdp-30")[0].g, memo: -1, thin: true, caret: caret}
		why, left := typing(t, tv, "cdp-30", "ill")
		if typed, _ := tv.got(); why != "" || typed != "ill" || left != 0 {
			t.Errorf("with a caret for %v: %q, typed %q, %d left", caret, why, typed, left)
		}
	}
	tv := &fakePlex{g: layoutsOf("cdp-30")[0].g, memo: -1, blank: true, caret: 500 * time.Millisecond}
	if why, left := typing(t, tv, "cdp-30", "ill"); why != plexNothing || left != 2 {
		t.Errorf("only the caret: %q, %d left", why, left)
	}
}

// The letters are there, and none is highlighted however often the highlight is called back to them.
func TestGridSaysWhenTheHighlightStaysAway(t *testing.T) {
	t.Parallel()
	came := make(chan string, 20)
	tv := &fakePlex{g: layoutsOf("cdp-30")[0].g, memo: -1, beside: "never", afterKey: func(key string) { came <- key }}
	why, left := typing(t, tv, "cdp-30", "a")
	if why != "the highlight doesn't come back to Plex's letters: put it on one with the arrows, then try again" || left != 1 {
		t.Errorf("%q, %d left", why, left)
	}
	for range 12 { // the last one may still be on its way
		select {
		case key := <-came:
			if key != "LEFT" {
				t.Errorf("pressed %s", key)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("it was called back less than 12 times")
		}
	}
}

// Letter grids of many shapes are one, wherever they are. What else has small bright things on it isn't.
func TestGridElsewhere(t *testing.T) {
	type paint func(fill func(x0, y0, x1, y1, shade int))
	screen := func(paints ...paint) *image.Shot {
		shades := make([]int, 960*540)
		for i := range shades {
			shades[i] = 20
		}
		for _, p := range paints {
			p(func(x0, y0, x1, y1, shade int) {
				for y := max(y0, 0); y <= min(y1, 539); y++ {
					for x := max(x0, 0); x <= min(x1, 959); x++ {
						shades[y*960+x] = shade
					}
				}
			})
		}
		return picture(960, 540, func(x, y int) (int, int, int) { s := shades[y*960+x]; return s, s, s })
	}
	// keys are letters in rows, the third of them on a white key
	keys := func(x, y, step int, rows ...string) paint {
		return func(fill func(x0, y0, x1, y1, shade int)) {
			n := 0
			for r, row := range rows {
				for c, ch := range []rune(row) {
					cx, cy, w := x+c*step, y+r*step, drawnWidths[ch]
					bg, ink := 60, 230
					if n++; n == 3 {
						bg, ink = 240, 20
					}
					fill(cx-step/2+2, cy-step/2+2, cx+step/2-2, cy+step/2-2, bg)
					fill(cx-w/2, cy-5, cx-w/2+w-1, cy+5, ink)
				}
			}
		}
	}
	// words are lines of them, as a list, a guide or a page has
	words := func(x, y, across, down, columns, rows int, letters string) paint {
		return func(fill func(x0, y0, x1, y1, shade int)) {
			for r := range rows {
				for c := range columns {
					at := x + c*across
					for _, ch := range letters {
						if ch != ' ' {
							fill(at, y+r*down, at+drawnWidths[ch]-1, y+r*down+10, 230)
						}
						at += max(drawnWidths[ch], 4) + 2
					}
				}
			}
		}
	}
	posters := func(fill func(x0, y0, x1, y1, shade int)) {
		for c := range 8 {
			for r := range 3 {
				fill(30+c*115, 40+r*170, 130+c*115, 180+r*170, 90+15*c)
			}
		}
	}
	known := gridApp("cdp-30").layouts[0].g
	for _, tc := range []struct {
		name string
		img  *image.Shot
		grid bool
	}{
		{"six in a row", screen(keys(300, 100, 44, latin...)), true},
		{"small", screen(keys(90, 90, 28, latin...)), true},
		{"seven in a row", screen(keys(80, 130, 42, "abcdefg", "hijklmn", "opqrstu", "vwxyz12", "3456789")), true},
		{"as on a PC, among posters", screen(posters, keys(200, 250, 50, "1234567890", "qwertyuiop", "asdfghjkl", "zxcvbnm")), true},
		{"in a right-to-left app", screen(keys(500, 130, 40, "حجثتبا", "سزرذدخ", "عظطضصش", "ملكقفغ", "ئةيوهن", "4321ؤء", "098765")), true},
		{"the known one", screen(keys(known.xs[0], known.ys[0], 36, latin...)), true},
		{"dark", screen(), false},
		{"posters with names", screen(posters, words(30, 190, 115, 170, 8, 3, "film")), false},
		{"a list", screen(words(60, 30, 400, 40, 2, 12, "setting")), false},
		{"a guide", screen(words(40, 30, 150, 50, 6, 10, "10 30 news")), false},
		{"digits for a PIN", screen(keys(400, 150, 55, "123", "456", "789", "0")), false},
		{"the days of a month", screen(words(150, 100, 95, 75, 7, 5, "28")), false},
		{"a line of letters", screen(words(20, 200, 30, 50, 30, 1, "a")), false},
		{"single digits far apart", screen(words(60, 60, 105, 95, 8, 5, "8")), false},
	} {
		if got := gridElsewhere(tc.img); got != tc.grid {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
}

// Letters that can't be measured, or are all as wide, say nothing of the keyboard.
func TestLettersFitNeedsLettersToTell(t *testing.T) {
	plex := layoutsOf("cdp-30")[0]
	for name, tc := range map[string]struct {
		labels     map[rune]int
		shade      uint8
		fit, known bool
	}{
		"a real font": {drawnWidths, 230, true, true}, "all as wide": {map[rune]int{}, 230, false, false},
		"too dim": {drawnWidths, 100, false, false},
	} {
		img := picture(300, 340, func(x, y int) (int, int, int) {
			for r, ky := range plex.g.ys {
				for c, kx := range plex.g.xs {
					w := tc.labels[plex.g.rows[r][c]]
					if w == 0 {
						w = 8
					}
					if x >= kx-w/2 && x < kx-w/2+w && abs(y-ky) < 6 {
						return int(tc.shade), int(tc.shade), int(tc.shade)
					}
				}
			}
			return 69, 69, 69
		})
		if fit, known := lettersFit(img, plex.g); fit != tc.fit || known != tc.known {
			t.Errorf("%s: fit %v, known %v", name, fit, known)
		}
	}
}
