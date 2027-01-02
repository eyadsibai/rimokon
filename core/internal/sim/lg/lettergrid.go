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
// Only the arrows and OK reach that keyboard, and only a screenshot shows where its highlight is. There are two: today's,
// and the one that Plex had before. Both were measured on a real LG, on 2027-01-02 (commit 8eb52894f, with pictures in
// drivers/lg/testdata/plex) and on 2026-11-29 (commit 76580bb96): the places of the keys and of the search box, their
// shades, and where UP leads from the wide keys below the letters. What a test changes about them is made up.
//
// Not measured is what it does with more text than the box has room for: here the rest isn't seen. Nor which letter
// DOWN leads to from the filters above them: here it's the one that's right below.

// plex is Plex's app id, as an LG has it.
const plex = "cdp-30"

// LetterGrid is the search as it is on the screen, and what was typed there.
type LetterGrid struct {
	Older bool     `json:"older"` // it's the keyboard that Plex had in November 2026
	Rows  []string `json:"rows"`  // the letters on its keys
	At    [2]int   `json:"at"`    // the middle of the first key, in the 960x540 screenshot
	Pitch int      `json:"pitch"` // from one key's middle to the next one's, across and down
	Blank bool     `json:"blank"` // the box doesn't show what's typed
	Takes int      `json:"takes"` // so many OKs more, and loses the ones after them, as an app that hangs does; -1: all

	Typed string `json:"typed"`

	row, col int // the highlight; row -1 is the filters', and len(Rows) the wide keys', whose col is the first column of one
	from     int // the column that UP goes to from there
}

// gridLook is what a keyboard has besides its letters.
type gridLook struct {
	at      [2]int          // the middle of the first key
	shade   uint8           // its keys'
	box     image.Rectangle // the search box
	text    image.Point     // where the text in it begins
	wide    [3]string       // the keys below the letters, each over two columns
	filters image.Point     // the middle of the button for them, above the letters; none at 0, 0
}

var (
	todaysGrid = gridLook{at: [2]int{82, 80}, shade: 54, box: image.Rect(60, 28, 236, 52), text: image.Pt(66, 33),
		wide: [3]string{"space", "backspace", "clear"}, filters: image.Pt(262, 40)}
	olderGrid = gridLook{at: [2]int{62, 85}, shade: 69, box: image.Rect(50, 28, 236, 60), text: image.Pt(56, 37),
		wide: [3]string{"backspace", "space", "clear"}}
)

// lastWide is the first column of the last wide key.
const lastWide = 4

func (g *LetterGrid) look() gridLook {
	if g.Older {
		return olderGrid
	}
	return todaysGrid
}

// letterGrid is the search that "letter_grid" asks for: what isn't named is as it was measured. null is none.
func letterGrid(v any) (*LetterGrid, error) {
	if v == nil {
		return nil, nil
	}
	g := &LetterGrid{Rows: []string{"abcdef", "ghijkl", "mnopqr", "stuvwx", "yz1234", "567890"}, Pitch: 36, Takes: -1}
	d := json.NewDecoder(bytes.NewReader([]byte(simkit.JSON(v))))
	d.DisallowUnknownFields()
	if err := d.Decode(g); err != nil || len(g.Rows) == 0 || g.Pitch < 20 || slices.Contains(g.Rows, "") {
		return nil, errors.New(`letter_grid is {"older": false, "rows": ["abcdef", ...], "at": [82, 80], "pitch": 36, "blank": false, "takes": -1, "typed": ""}, or null`)
	}
	if g.At == [2]int{} {
		g.At = g.look().at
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

// press is a key for the search. From a wide key UP leads to its first column. On the older keyboard it does so after a
// step to the side, and otherwise goes back to the column that DOWN came from.
func (g *LetterGrid) press(key string) {
	wide, filters := g.row == len(g.Rows), g.row < 0
	switch key {
	case "UP":
		switch {
		case wide:
			g.row, g.col = g.row-1, g.from
		case g.row > 0 || !filters && !g.Older:
			g.row--
		}
	case "DOWN":
		switch {
		case filters:
			g.row, g.col = 0, len(g.letters(0))-1
		case g.row == len(g.Rows)-1:
			from := g.col
			g.row, g.col = g.row+1, min(from/2*2, lastWide)
			if g.from = g.col; g.Older {
				g.from = from
			}
		case !wide:
			g.row++
		}
	case "LEFT", "RIGHT":
		step := 1
		if key == "LEFT" {
			step = -1
		}
		switch to := g.col + 2*step; {
		case wide && to >= 0 && to <= lastWide:
			g.col, g.from = to, to
		case !wide && !filters:
			g.col += step
		}
	case "ENTER":
		g.ok()
	}
	if g.row >= 0 && g.row < len(g.Rows) {
		g.col = min(max(g.col, 0), len(g.letters(g.row))-1)
	}
}

func (g *LetterGrid) letters(row int) []rune { return []rune(g.Rows[row]) }

// ok presses the key that's highlighted. The filters' button does nothing here.
func (g *LetterGrid) ok() {
	if g.Takes == 0 || g.row < 0 {
		return
	}
	if g.Takes > 0 {
		g.Takes--
	}
	typed := []rune(g.Typed)
	if g.row < len(g.Rows) {
		g.Typed = string(append(typed, g.letters(g.row)[g.col]))
		return
	}
	switch g.look().wide[g.col/2] {
	case "space":
		g.Typed += " "
	case "backspace":
		g.Typed = string(typed[:max(len(typed)-1, 0)])
	case "clear":
		g.Typed = ""
	}
}

// draw is the search as the TV's screenshot has it, a JPEG: a dark screen, the box with the text and, when it isn't
// its moment to blink, a caret, and grey keys with bright letters, but the highlighted one, which is white.
func (g *LetterGrid) draw(caret bool) string {
	img := image.NewRGBA(image.Rect(0, 0, 960, 540))
	fill := func(r image.Rectangle, shade uint8) {
		draw.Draw(img, r, image.NewUniform(color.RGBA{shade, shade, shade, 255}), image.Point{}, draw.Src)
	}
	look := g.look()
	fill(img.Bounds(), 20)
	fill(look.box, 40)
	x := look.text.X
	if !g.Blank {
		box := img.SubImage(look.box.Inset(2)).(*image.RGBA) // what doesn't fit is cut off
		for _, ch := range g.Typed {
			x = writeLetter(box, ch, x, look.text.Y, 235) + letterGap
		}
	}
	if caret && x < look.box.Max.X-4 {
		fill(image.Rect(x, look.text.Y-2, x+1, look.text.Y+glyphRows+2), 235)
	}
	if at := look.filters; at != (image.Point{}) {
		ink := uint8(235)
		if g.row < 0 {
			fill(image.Rect(at.X-15, at.Y-15, at.X+16, at.Y+16), 240)
			ink = 20
		}
		fill(image.Rect(at.X-7, at.Y-4, at.X+8, at.Y-3), ink) // the two lines of its sign
		fill(image.Rect(at.X-7, at.Y+3, at.X+8, at.Y+4), ink)
	}
	// key draws a key of so many columns, and returns the shade to write on it with
	key := func(row, col, columns int) (middle image.Point, ink uint8) {
		middle = image.Pt(g.At[0]+col*g.Pitch+(columns-1)*g.Pitch/2, g.At[1]+row*g.Pitch)
		size := image.Pt(columns*g.Pitch-5, g.Pitch-5)
		shade := look.shade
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
	for i := range look.wide {
		at, ink := key(len(g.Rows), 2*i, 2)
		fill(image.Rect(at.X-8, at.Y-1, at.X+8, at.Y+1), ink) // the sign on it
	}
	var out bytes.Buffer
	jpeg.Encode(&out, img, nil) // into memory: it can't fail
	return out.String()
}
