//go:build linux || darwin

package lg

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"slices"

	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// ----- Plex's search, whose keyboard Plex draws itself -----
//
// Only the arrows and OK reach that keyboard, and only a screenshot shows where its highlight is. This one is as
// it was measured on a real LG on 2026-11-29 (commit 76580bb96): the places of its keys and of its search box,
// their shades, and where UP leads from the wide keys below the letters, which is the column that DOWN came from,
// or the wide key's first one after a step to the side. Plex has been updated since, and its keyboard of today
// isn't known: what a test changes about this one is made up.
//
// Not measured either is what it does with more text than the box has room for. Here the rest isn't seen.

// plex is Plex's app id, as an LG has it.
const plex = "cdp-30"

// LetterGrid is the search as it is on the screen, and what was typed there.
type LetterGrid struct {
	Rows  []string `json:"rows"`  // the letters on its keys
	At    [2]int   `json:"at"`    // the middle of the first key, in the 960x540 screenshot
	Pitch int      `json:"pitch"` // from one key's middle to the next one's, across and down
	Blank bool     `json:"blank"` // the box doesn't show what's typed
	Takes int      `json:"takes"` // so many OKs more, and loses the ones after them, as an app that hangs does; -1: all

	Typed string `json:"typed"`

	row, col int // the highlight; row len(Rows) is the wide keys', whose col is the first column of one
	from     int // the column that UP goes back to from there
}

// The wide keys, each over two columns.
const wideBackspace, wideSpace, wideClear = 0, 2, 4

// The search box, and where its text begins.
var (
	gridBox  = image.Rect(50, 28, 236, 60)
	gridText = image.Pt(56, 37)
)

// letterGrid is the search that "letter_grid" asks for: what isn't named is as it was measured. null is none.
func letterGrid(v any) (*LetterGrid, error) {
	if v == nil {
		return nil, nil
	}
	g := &LetterGrid{Rows: []string{"abcdef", "ghijkl", "mnopqr", "stuvwx", "yz1234", "567890"}, At: [2]int{62, 85}, Pitch: 36, Takes: -1}
	d := json.NewDecoder(bytes.NewReader([]byte(simkit.JSON(v))))
	d.DisallowUnknownFields()
	if err := d.Decode(g); err != nil || len(g.Rows) == 0 || g.Pitch < 20 || slices.Contains(g.Rows, "") {
		return nil, errors.New(`letter_grid is {"rows": ["abcdef", ...], "at": [62, 85], "pitch": 36, "blank": false, "takes": -1, "typed": ""}, or null`)
	}
	return g, nil
}

// clone is a copy of it, for State.
func (g *LetterGrid) clone() *LetterGrid {
	if g == nil {
		return nil
	}
	c := *g
	c.Rows = slices.Clone(g.Rows)
	return &c
}

// onLetterGrid is the search, when it's on the screen (s.mu held).
func (s *Sim) onLetterGrid() *LetterGrid {
	if s.st.App != plex {
		return nil
	}
	return s.st.LetterGrid
}

// screen is the picture of what the TV shows (s.mu held).
func (s *Sim) screen() string {
	if g := s.onLetterGrid(); g != nil {
		return g.draw(s.st.Shots%2 == 0)
	}
	if a := s.asking(); a != nil {
		return string(a.Picture())
	}
	return s.more.screen
}

// press is a key for the search.
func (g *LetterGrid) press(key string) {
	wide := g.row == len(g.Rows)
	switch key {
	case "UP":
		switch {
		case wide:
			g.row, g.col = g.row-1, g.from
		case g.row > 0:
			g.row--
		}
	case "DOWN":
		switch {
		case g.row == len(g.Rows)-1:
			g.row, g.from, g.col = g.row+1, g.col, min(g.col/2*2, wideClear)
		case !wide:
			g.row++
		}
	case "LEFT", "RIGHT":
		step := 1
		if key == "LEFT" {
			step = -1
		}
		if wide {
			if to := g.col + 2*step; to >= wideBackspace && to <= wideClear {
				g.col, g.from = to, to
			}
		} else {
			g.col += step
		}
	case "ENTER":
		g.ok()
	}
	if g.row < len(g.Rows) {
		g.col = min(max(g.col, 0), len(g.letters(g.row))-1)
	}
}

func (g *LetterGrid) letters(row int) []rune { return []rune(g.Rows[row]) }

// ok presses the key that's highlighted.
func (g *LetterGrid) ok() {
	if g.Takes == 0 {
		return
	}
	if g.Takes > 0 {
		g.Takes--
	}
	typed := []rune(g.Typed)
	switch {
	case g.row < len(g.Rows):
		typed = append(typed, g.letters(g.row)[g.col])
	case g.col == wideSpace:
		typed = append(typed, ' ')
	case g.col == wideClear:
		typed = nil
	case len(typed) > 0:
		typed = typed[:len(typed)-1]
	}
	g.Typed = string(typed)
}

// draw is the search as the TV's screenshot has it, a JPEG: a dark screen, the box with the text and, when it isn't
// its moment to blink, a caret, and grey keys with bright letters, but the highlighted one, which is white.
func (g *LetterGrid) draw(caret bool) string {
	img := image.NewRGBA(image.Rect(0, 0, 960, 540))
	fill := func(r image.Rectangle, shade uint8) {
		draw.Draw(img, r, image.NewUniform(color.RGBA{shade, shade, shade, 255}), image.Point{}, draw.Src)
	}
	fill(img.Bounds(), 20)
	fill(gridBox, 40)
	x := gridText.X
	if !g.Blank {
		box := img.SubImage(gridBox.Inset(2)).(*image.RGBA) // what doesn't fit is cut off
		for _, ch := range g.Typed {
			x = writeLetter(box, ch, x, gridText.Y, 235) + letterGap
		}
	}
	if caret && x < gridBox.Max.X-4 {
		fill(image.Rect(x, gridText.Y-2, x+1, gridText.Y+glyphRows+2), 235)
	}
	// key draws a key of so many columns, and returns the shade to write on it with
	key := func(row, col, columns int) (middle image.Point, ink uint8) {
		middle = image.Pt(g.At[0]+col*g.Pitch+(columns-1)*g.Pitch/2, g.At[1]+row*g.Pitch)
		size := image.Pt(columns*g.Pitch-5, g.Pitch-5)
		shade := uint8(69)
		if ink = 235; row == g.row && col == g.col {
			shade, ink = 240, 20
		}
		fill(image.Rectangle{Max: size}.Add(middle.Sub(size.Div(2))), shade)
		return middle, ink
	}
	for row := range g.Rows {
		for col, ch := range g.letters(row) {
			at, ink := key(row, col, 1)
			writeLetter(img, ch, at.X-glyphs[ch].width/2, at.Y-glyphRows/2, ink)
		}
	}
	for _, col := range []int{wideBackspace, wideSpace, wideClear} {
		at, ink := key(len(g.Rows), col, 2)
		fill(image.Rect(at.X-8, at.Y-1, at.X+8, at.Y+1), ink) // the sign on it
	}
	var out bytes.Buffer
	jpeg.Encode(&out, img, nil) // into memory: it can't fail
	return out.String()
}
