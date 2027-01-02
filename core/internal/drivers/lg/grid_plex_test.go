package lg

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/image"
)

// Plex's keyboard as an LG C1 showed it in January 2027, with the rest of the screen blacked out.
func plexShot(t *testing.T, name string) *image.Shot {
	t.Helper()
	data, err := os.ReadFile("testdata/plex/" + name + ".png")
	if err != nil {
		t.Fatal(err)
	}
	img, err := image.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestPlexsKeyboardOnARealTV(t *testing.T) {
	plex := gridApp("cdp-30")
	for name, want := range map[string]gpos{
		"first":   {r: 0, c: 0},
		"letter":  {r: 1, c: 2},
		"typed":   {r: 3, c: 1},
		"space":   {r: 6, c: 0},
		"bksp":    {r: 6, c: 2},
		"clear":   {r: 6, c: 4},
		"filters": {via: true, key: "DOWN", name: "filters"},
	} {
		img := plexShot(t, name)
		if got, ok := gridLocate(img, plex.layouts); !ok || got.pos != want {
			t.Errorf("%s: found %+v, %v", name, got, ok)
		}
		if !gridVisible(img, plex.layouts) || gridVisible(img, plex.before) {
			t.Errorf("%s: taken for another keyboard", name)
		}
		// What tells of a changed keyboard, on a real one
		if fit, known := lettersFit(img, plex.layouts[0].g); !fit || !known {
			t.Errorf("%s: the letters fit: %v, known: %v", name, fit, known)
		}
		if !gridElsewhere(img) {
			t.Errorf("%s: it isn't seen to be a keyboard", name)
		}
	}
	field := plex.layouts[0].g.field
	if (&boxWatch{field: field, before: plexShot(t, "first")}).changed(plexShot(t, "letter")) {
		t.Error("moving the highlight counted as typing")
	}
	if !(&boxWatch{field: field, before: plexShot(t, "letter")}).changed(plexShot(t, "typed")) {
		t.Error("the typed word wasn't seen")
	}
	if boxFull(plexShot(t, "typed"), field) {
		t.Error("the box counted as full")
	}
}

// Below the letters Plex lists earlier searches: UP comes back from any of them.
func TestPlexsEarlierSearches(t *testing.T) {
	for _, y := range []int{342, 382, 422, 462, 502} {
		img := picture(960, 540, func(px, py int) (int, int, int) {
			if px >= 66 && px <= 278 && abs(py-y) <= 16 {
				return 240, 240, 240
			}
			return 30, 30, 30
		})
		if got, ok := gridLocate(img, layoutsOf("cdp-30")); !ok || !got.pos.via || got.pos.key != "UP" {
			t.Errorf("at %d: %+v, %v", y, got, ok)
		}
	}
}

// A TV whose Plex still has its older keyboard.
func TestGridTypesOnPlexsOlderKeyboard(t *testing.T) {
	t.Parallel()
	old := gridApp("cdp-30").before[0].g
	for _, beside := range []string{"", "LEFT"} {
		tv := &fakePlex{g: old, r: 1, c: 1, memo: -1, typed: []rune("old"), beside: beside}
		msg, left := typeOnto(t, tv, "cdp-30", append([]unit{{kind: "clear"}}, letters("a z")...)...)
		if typed, keys := tv.got(); msg != "" || len(left) != 0 || typed != "a z" {
			t.Errorf("beside %q: %q, left %v, typed %q with %v", beside, msg, left, typed, keys)
		}
	}
}

// Two minutes after the last key the TV covers the app with its screen saver, and the next key only ends that.
func TestGridEndsTheScreenSaver(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		app, text, keys string
		back            int
		drops           func(n int, name string) bool
	}{
		{"cdp-30", "a", "RIGHT ENTER", 0, nil},
		{"cdp-30", "b", "RIGHT RIGHT ENTER", 2, nil},
		{"cdp-30", "a", "RIGHT RIGHT ENTER", 0, func(n int, _ string) bool { return n == 1 }},
		{"net.mbc.shahid-lgapp", "ا", "LEFT ENTER", 0, nil},
	} {
		tv := &fakePlex{g: layoutsOf(tc.app)[0].g, memo: -1, saver: true, back: tc.back, drops: tc.drops}
		msg, left := typeOnto(t, tv, tc.app, letters(tc.text)...)
		if typed, keys := tv.got(); msg != "" || len(left) != 0 || typed != tc.text || !slices.Equal(keys, strings.Fields(tc.keys)) {
			t.Errorf("%s: %q, left %v, typed %q with %v, want %s", tc.app, msg, left, typed, keys, tc.keys)
		}
	}
}

// Without letters on the screen and without a screen saver, no key is pressed.
func TestGridPressesNothingOutsideTheSearch(t *testing.T) {
	t.Parallel()
	tv := &fakePlex{g: layoutsOf("cdp-30")[0].g, memo: -1, gone: true}
	msg, left := typeOnto(t, tv, "cdp-30", letters("a")...)
	if _, keys := tv.got(); msg != "open Plex's search first: its letter grid isn't on the screen" || len(left) != 1 || len(keys) != 0 {
		t.Errorf("%q, left %v, pressed %v", msg, left, keys)
	}
	// Under the screen saver was another page of the app: the key that ended it is the only one
	tv = &fakePlex{g: layoutsOf("cdp-30")[0].g, memo: -1, gone: true, saver: true}
	msg, left = typeOnto(t, tv, "cdp-30", letters("a")...)
	if _, keys := tv.got(); msg != "open Plex's search first: its letter grid isn't on the screen" || len(left) != 1 || !slices.Equal(keys, []string{"RIGHT"}) {
		t.Errorf("under the screen saver: %q, left %v, pressed %v", msg, left, keys)
	}
}
