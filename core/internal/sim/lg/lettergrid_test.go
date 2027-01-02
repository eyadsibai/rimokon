//go:build linux || darwin

package lg

import (
	"bytes"
	"image"
	"image/jpeg"
	"strings"
	"testing"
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

// OK types the letter that the arrows got to. UP from a wide key goes back to the column that DOWN came from, or
// to the key's first one after a step to the side, as on the real one.
func TestLetterGrid_Keys(t *testing.T) {
	s := tvOn(t)
	for _, tc := range []struct {
		what, keys, typed string
		grid              map[string]any
	}{
		{what: "letters", keys: "OK RIGHT OK DOWN OK LEFT LEFT LEFT OK UP UP OK", typed: "abhga"},
		{what: "the right edge", keys: strings.Repeat("RIGHT ", 9) + "OK", typed: "f"},
		{what: "space", keys: "OK " + strings.Repeat("DOWN ", 6) + "RIGHT OK UP OK", typed: "a 7"},
		{what: "backspace", grid: map[string]any{"typed": "abc"}, keys: strings.Repeat("DOWN ", 6) + "OK OK", typed: "a"},
		{what: "backspace in an empty box", keys: strings.Repeat("DOWN ", 8) + "OK", typed: ""},
		{what: "clear", grid: map[string]any{"typed": "abc"}, keys: strings.Repeat("RIGHT ", 5) + strings.Repeat("DOWN ", 6) + "OK UP OK", typed: "0"},
		{what: "back to another column", keys: "RIGHT " + strings.Repeat("DOWN ", 6) + "UP OK", typed: "6"},
		{what: "OKs that are lost", grid: map[string]any{"takes": 1}, keys: "OK RIGHT OK OK", typed: "a"},
		{what: "other letters", grid: map[string]any{"rows": []string{"qwertyuiop", "asdfghjkl"}}, keys: strings.Repeat("RIGHT ", 9) + "OK DOWN OK DOWN UP OK", typed: "pll"},
	} {
		if got := pressed(t, s, tc.grid, tc.keys); got != tc.typed {
			t.Errorf("%s: typed %q, want %q", tc.what, got, tc.typed)
		}
	}
}

// The keys are for the search only while it's open and its app in front, and so is its picture.
func TestLetterGrid_OnlyInPlex(t *testing.T) {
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
		for x := gridBox.Min.X; x < gridBox.Max.X; x++ {
			for y := gridBox.Min.Y; y < gridBox.Max.Y; y++ {
				if shade(img, x, y) > 150 {
					n++
				}
			}
		}
		return n
	}
	img := look(nil, "DOWN DOWN RIGHT") // on n: the middles of m's, n's and o's keys, beside the letter
	for x, white := range map[int]bool{62: false, 98: true, 134: false} {
		if got := shade(img, x-11, 157-11); (got > 200) != white {
			t.Errorf("the key at %d has the shade %d", x, got)
		}
	}
	empty := written(img)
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
