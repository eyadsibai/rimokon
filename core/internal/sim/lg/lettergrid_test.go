//go:build linux || darwin

package lg

import (
	"bytes"
	"image"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/sim/simtest"
)

// pressed is what's typed in Plex's search after these keys, on the grid with these changes.
func pressed(t *testing.T, s *Sim, grid map[string]any, keys string) string {
	t.Helper()
	if grid == nil {
		grid = map[string]any{}
	}
	setTV(t, s, map[string]any{"app": plex, "letter_grid": grid, "remote": strings.Fields(strings.ReplaceAll(keys, "OK", "ENTER"))})
	return s.State().LetterGrid.Typed
}

// OK types the letter that the arrows got to. UP from a wide key leads to its first column. On the older keyboard it goes
// back to the column that DOWN came from, or to the key's first one after a step to the side.
func TestLetterGrid_Keys(t *testing.T) {
	simtest.Alone(t)
	s := tvOn(t)
	const bottom = "DOWN DOWN DOWN DOWN DOWN DOWN "
	for _, tc := range []struct {
		what, keys, typed string
		grid              map[string]any
	}{
		{what: "letters", keys: "OK RIGHT OK DOWN OK LEFT LEFT LEFT OK UP OK", typed: "abhga"},
		{what: "the right edge", keys: strings.Repeat("RIGHT ", 9) + "OK", typed: "f"},
		{what: "space", keys: "OK RIGHT " + bottom + "OK UP OK", typed: "a 5"},
		{what: "backspace", grid: map[string]any{"typed": "abc"}, keys: bottom + "RIGHT OK OK UP OK", typed: "a7"},
		{what: "backspace in an empty box", keys: bottom + "DOWN DOWN RIGHT OK", typed: ""},
		{what: "clear", grid: map[string]any{"typed": "abc"}, keys: strings.Repeat("RIGHT ", 5) + bottom + "RIGHT OK UP OK", typed: "9"},
		{what: "the filters", keys: "UP OK RIGHT UP OK DOWN OK DOWN OK", typed: "fl"},
		{what: "the older one's space", grid: map[string]any{"older": true}, keys: "OK " + bottom + "RIGHT OK UP OK", typed: "a 7"},
		{what: "its backspace", grid: map[string]any{"older": true, "typed": "abc"}, keys: bottom + "OK OK", typed: "a"},
		{what: "its clear", grid: map[string]any{"older": true, "typed": "abc"}, keys: strings.Repeat("RIGHT ", 5) + bottom + "OK UP OK", typed: "0"},
		{what: "back to its other column", grid: map[string]any{"older": true}, keys: "RIGHT " + bottom + "UP OK", typed: "6"},
		{what: "nothing above it", grid: map[string]any{"older": true}, keys: "UP UP OK", typed: "a"},
		{what: "OKs that are lost", grid: map[string]any{"takes": 1}, keys: "OK RIGHT OK OK", typed: "a"},
		{what: "other letters", grid: map[string]any{"rows": []string{"qwertyuiop", "asdfghjkl"}}, keys: strings.Repeat("RIGHT ", 9) + "OK DOWN OK DOWN UP OK", typed: "plg"},
	} {
		if got := pressed(t, s, tc.grid, tc.keys); got != tc.typed {
			t.Errorf("%s: typed %q, want %q", tc.what, got, tc.typed)
		}
	}
}

// The keys are for the search only while it's open and its app in front, and so is its picture.
func TestLetterGrid_OnlyInPlex(t *testing.T) {
	simtest.Alone(t)
	s := tvOn(t)
	screen := func() string {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.screen()
	}
	plain := screen()
	setTV(t, s, map[string]any{"letter_grid": map[string]any{}, "remote": []string{"ENTER"}})
	if got := s.State().LetterGrid.Typed; got != "" || screen() != plain {
		t.Errorf("with Live TV in front it typed %q", got)
	}
	setTV(t, s, map[string]any{"app": plex, "remote": []string{"ENTER"}})
	if got := s.State().LetterGrid.Typed; got != "a" || screen() == plain {
		t.Errorf("in Plex it typed %q", got)
	}
	setTV(t, s, map[string]any{"letter_grid": nil})
	if s.State().LetterGrid != nil || screen() != plain {
		t.Error("the search is still on the screen after it's closed")
	}
}

// The screenshot has the highlighted key white, at its measured place, and the text in the box, unless it's blank.
func TestLetterGrid_Picture(t *testing.T) {
	simtest.Alone(t)
	s := tvOn(t)
	look := func(grid map[string]any, keys string) image.Image {
		t.Helper()
		pressed(t, s, grid, keys)
		s.mu.Lock()
		defer s.mu.Unlock()
		img, err := jpeg.Decode(strings.NewReader(s.screen()))
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	shade := func(img image.Image, x, y int) uint32 {
		r, _, _, _ := img.At(x, y).RGBA()
		return r >> 8
	}
	// written is how many pixels of the box are as bright as a letter
	written := func(img image.Image) (n int) {
		for x := 60; x < 236; x++ {
			for y := 28; y < 52; y++ {
				if shade(img, x, y) > 150 {
					n++
				}
			}
		}
		return n
	}
	for _, k := range []struct {
		older bool
		first int // the middle of m's key; n's and o's are beside it
		y     int
		keys  uint32 // their shade
	}{{older: false, first: 82, y: 152, keys: 54}, {older: true, first: 62, y: 157, keys: 69}} {
		img := look(map[string]any{"older": k.older}, "DOWN DOWN RIGHT") // on n
		for i, white := range []bool{false, true, false} {
			if got := shade(img, k.first+36*i-11, k.y-11); white != (got > 200) || !white && (got < k.keys-5 || got > k.keys+5) {
				t.Errorf("older %v: key %d has the shade %d", k.older, i, got)
			}
		}
	}
	above := look(nil, "UP") // on the filters, and on no letter
	if button, a := shade(above, 262-11, 40-11), shade(above, 82-11, 80-11); button < 200 || a > 120 {
		t.Errorf("on the filters their button has the shade %d, and a's key %d", button, a)
	}
	empty := written(look(nil, ""))
	one, more := written(look(nil, "OK")), written(look(nil, "OK RIGHT OK"))
	if one < empty+20 || more < one+20 {
		t.Errorf("the box has %d bright pixels, %d with a letter and %d with two", empty, one, more)
	}
	if n := written(look(map[string]any{"blank": true}, "OK RIGHT OK")); n > empty+20 {
		t.Errorf("a blank box has %d bright pixels", n)
	}
	moved := look(map[string]any{"at": []int{90, 120}, "pitch": 40}, "RIGHT")
	if shade(moved, 130-11, 120-11) < 200 || shade(moved, 90-11, 120-11) > 120 {
		t.Error("the moved keyboard isn't where it was put")
	}
	// What's typed past the end of the box isn't seen
	long := strings.Repeat("m", 30)
	if !bytes.Equal(pixels(look(map[string]any{"typed": long}, "")), pixels(look(map[string]any{"typed": long + "m"}, ""))) {
		t.Error("a letter past the end of the box changed the picture")
	}
}

func pixels(img image.Image) []byte { return img.(*image.YCbCr).Y }

func TestLetterGrid_SetRefuses(t *testing.T) {
	simtest.Alone(t)
	s := tvOn(t)
	for _, v := range []any{"plex", map[string]any{"row": "abc"}, map[string]any{"rows": []string{}}, map[string]any{"rows": []string{"abc", ""}},
		map[string]any{"pitch": 3}, map[string]any{"at": "here"}} {
		if err := s.Set(map[string]any{"volume": 40, "letter_grid": v}); err == nil || !strings.HasPrefix(err.Error(), "letter_grid is ") {
			t.Errorf("%v: %v", v, err)
		}
	}
	if st := s.State(); st.Volume == 40 || st.LetterGrid != nil {
		t.Errorf("a refused setting changed the TV: %+v", st)
	}
}
