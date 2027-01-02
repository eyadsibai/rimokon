package lg

import (
	"math"
	"slices"

	"github.com/eyadsibai/rimokon/core/internal/shared/image"
)

// Noticing that an app's keyboard isn't the one that grid_layout.go has: an update can move its keys, or put
// other letters on them, and typing would press the wrong ones. Which font an app has isn't known, so the
// letters aren't read: only their widths are compared, over the whole keyboard.
//
// This was tried on keyboards drawn with 54 fonts at four sizes, as JPEGs of a screenshot's size. No known
// keyboard was taken for another one, not even with a key covered. With a row more or less, the digits first, or
// each row from its other end, at least 9 in 10 were noticed, and with one letter more after n, 3 in 4. The one
// real app there are pictures of is Plex (testdata/plex): its letters fit in all of them.

// gridFault is why typing on a letter grid can't go on, and wouldn't if it were tried again.
type gridFault string

func (f gridFault) Error() string { return string(f) }

// letterWidths are how wide letters are drawn, in tenths of what's usual in their alphabet: the mean over small
// letters and capitals, and for the Arabic ones over their forms that stand alone.
var letterWidths = map[rune]float64{
	'a': 11, 'b': 10, 'c': 10, 'd': 11, 'e': 9, 'f': 7, 'g': 11, 'h': 11, 'i': 3, 'j': 6, 'k': 10, 'l': 6, 'm': 15,
	'n': 11, 'o': 12, 'p': 10, 'q': 12, 'r': 8, 's': 9, 't': 8, 'u': 11, 'v': 11, 'w': 16, 'x': 10, 'y': 10, 'z': 9,
	'1': 6, '2': 9, '3': 9, '4': 10, '5': 9, '6': 10, '7': 9, '8': 10, '9': 10, '0': 10,
	'ا': 3, 'ب': 15, 'ت': 15, 'ث': 15, 'ج': 10, 'ح': 10, 'خ': 10, 'د': 7, 'ذ': 7, 'ر': 7, 'ز': 7, 'س': 21, 'ش': 21,
	'ص': 21, 'ض': 21, 'ط': 13, 'ظ': 13, 'ع': 10, 'غ': 10, 'ف': 17, 'ق': 13, 'ك': 13, 'ل': 11, 'م': 9, 'ن': 11,
	'ه': 10, 'و': 8, 'ي': 13, 'ة': 7, 'ئ': 13, 'ء': 7, 'ؤ': 8,
}

// lettersFit says whether the letters drawn on a layout's keys go with the ones that it has there, and whether
// enough of them could be measured to tell.
func lettersFit(img *image.Shot, g *grid) (fit, known bool) {
	var drawn, usual []float64 // from key to key, 0 for one that can't be measured
	measured := 0
	for r, row := range g.rows {
		for c, ch := range row {
			w := inkWidth(img, g.xs[c], g.ys[r], g.half)
			drawn, usual = append(drawn, float64(w)), append(usual, letterWidths[ch])
			if w > 0 {
				measured++
			}
		}
	}
	if 3*measured < 2*len(drawn) {
		return false, false
	}
	alike, known := likeness(drawn, usual)
	if !known || alike < 0.6 {
		return false, known
	}
	// A letter more or less than it has, as ñ is in Spanish, moves only the ones after it. Far down the keyboard
	// those are mostly digits, which are all about as wide.
	for k := range usual[:20] {
		more, _ := likeness(drawn, slices.Concat(usual[:k], []float64{0}, usual[k:len(usual)-1]))
		less, _ := likeness(drawn, slices.Concat(usual[:k], usual[k+1:], []float64{0}))
		if max(more, less) > alike+0.1 {
			return false, true
		}
	}
	return true, true
}

// likeness is how well the letters' widths go with the usual ones, from -1 to 1: their correlation, without the
// three that fit worst, as the TV's pointer or a message may cover a few keys. 0 is a width that isn't known.
// Not ok when the drawn ones are all about as wide, as in a font for programs.
func likeness(drawn, usual []float64) (r float64, ok bool) {
	var a, b, scale []float64
	for i := range drawn {
		if drawn[i] > 0 && usual[i] > 0 {
			a, b, scale = append(a, drawn[i]), append(b, usual[i]), append(scale, drawn[i]/usual[i])
		}
	}
	size := middle(scale)
	for range 3 {
		worst, most := 0, 0.0
		for i := range a {
			if off := math.Abs(a[i]/size - b[i]); off > most {
				worst, most = i, off
			}
		}
		a, b = slices.Delete(a, worst, worst+1), slices.Delete(b, worst, worst+1)
	}
	return correlation(a, b)
}

// inkWidth is how wide the letter on the key around x, y is, bright on dark or dark on bright; 0 without one.
func inkWidth(img *image.Shot, x, y, half int) int {
	shades := make([]int, 0, 625)
	for dx := -half; dx <= half; dx++ {
		for dy := -half; dy <= half; dy++ {
			shades = append(shades, img.Gray(x+dx, y+dy))
		}
	}
	sorted := slices.Sorted(slices.Values(shades))
	plain := sorted[len(sorted)/2]
	contrast := max(sorted[len(sorted)-1]-plain, plain-sorted[0])
	if contrast < 50 {
		return 0
	}
	left, right := half+1, -half-1
	for i, shade := range shades {
		if 2*abs(shade-plain) >= contrast {
			dx := i/(2*half+1) - half
			left, right = min(left, dx), max(right, dx)
		}
	}
	return right - left + 1
}

// correlation is how well a's ups and downs go with b's, from -1 to 1. Not ok when a hardly has any.
func correlation(a, b []float64) (r float64, ok bool) {
	n := float64(len(a))
	var meanA, meanB float64
	for i := range a {
		meanA, meanB = meanA+a[i]/n, meanB+b[i]/n
	}
	var ab, aa, bb float64
	for i := range a {
		x, y := a[i]-meanA, b[i]-meanB
		ab, aa, bb = ab+x*y, aa+x*x, bb+y*y
	}
	if math.Sqrt(aa/n) < 0.15*meanA || bb == 0 {
		return 0, false
	}
	return ab / math.Sqrt(aa*bb), true
}

// gridElsewhere says whether there's a letter grid on the screen, wherever its keys are: twenty marks at least, each
// as big as a letter and alone, in rows and columns that are the same distance apart. A screen without one never
// had more than nine, in 149 screenshots of a real LG and 30 drawn ones.
func gridElsewhere(img *image.Shot) bool {
	marks := letterMarks(img)
	var across, down []int // from each to the next on its right, and below it
	for _, a := range marks {
		right, below := 0, 0
		for _, b := range marks {
			dx, dy := b.x-a.x, b.y-a.y
			if dx >= 20 && abs(dy) <= 6 && (right == 0 || dx < right) {
				right = dx
			}
			if dy >= 20 && abs(dx) <= 3 && (below == 0 || dy < below) {
				below = dy
			}
		}
		if right > 0 {
			across = append(across, right)
		}
		if below > 0 {
			down = append(down, below)
		}
	}
	stepX, stepY := middle(across), middle(down)
	if stepX == 0 || stepY == 0 || stepX > 90 || stepY > 90 {
		return false
	}
	n := 0
	for _, a := range marks {
		inRow := slices.ContainsFunc(marks, func(b mark) bool { return abs(abs(b.x-a.x)-stepX) <= 2 && abs(b.y-a.y) <= 6 })
		inColumn := slices.ContainsFunc(marks, func(b mark) bool { return abs(abs(b.y-a.y)-stepY) <= 5 && abs(b.x-a.x) <= 3 })
		if inRow && inColumn {
			n++
		}
	}
	return n >= 20
}

// middle is the median, 0 of none.
func middle[T int | float64](a []T) T {
	if len(a) == 0 {
		return 0
	}
	return slices.Sorted(slices.Values(a))[len(a)/2]
}

// mark is the middle of something bright on the screen.
type mark struct{ x, y int }

// letterMarks are those as big as a letter, with nothing close beside them, as a letter has in a word.
func letterMarks(img *image.Shot) []mark {
	spots := brightSpots(img)
	var marks []mark
	for i, s := range spots {
		if s.x1-s.x0 > 25 || s.y1-s.y0 < 5 || s.y1-s.y0 > 25 {
			continue
		}
		beside := func(o box) bool {
			return o.y1-o.y0 > 2 && o.y0 <= s.y1 && o.y1 >= s.y0 && o.x0-s.x1 < 9 && s.x0-o.x1 < 9
		}
		if !slices.ContainsFunc(spots[:i], beside) && !slices.ContainsFunc(spots[i+1:], beside) {
			marks = append(marks, mark{(s.x0 + s.x1) / 2, (s.y0 + s.y1) / 2})
		}
	}
	return marks
}

// brightSpots are the outlines of what's bright on the screen: a letter is one, and so is a white key.
func brightSpots(img *image.Shot) []box {
	seen := make([]bool, img.W*img.H)
	var spots []box
	var next []mark
	visit := func(x, y int) {
		if x >= 0 && y >= 0 && x < img.W && y < img.H && !seen[y*img.W+x] && img.Gray(x, y) >= 140 {
			seen[y*img.W+x] = true
			next = append(next, mark{x, y})
		}
	}
	for y := range img.H {
		for x := range img.W {
			if visit(x, y); len(next) == 0 {
				continue
			}
			spot := box{x, y, x, y}
			for len(next) > 0 {
				p := next[len(next)-1]
				next = next[:len(next)-1]
				spot = box{min(spot.x0, p.x), min(spot.y0, p.y), max(spot.x1, p.x), max(spot.y1, p.y)}
				for dx := -1; dx <= 1; dx++ {
					for dy := -1; dy <= 1; dy++ {
						visit(p.x+dx, p.y+dy)
					}
				}
			}
			spots = append(spots, spot)
		}
	}
	return spots
}

// boxFull says whether the text in the search box reaches its end: what's typed after that may not show.
func boxFull(img *image.Shot, f *box) bool {
	for x := f.x1 - 16; x < f.x1; x++ {
		n := 0
		for y := f.y0; y < f.y1; y++ {
			if img.Gray(x, y) >= 180 {
				n++
			}
		}
		if n >= 2 {
			return true
		}
	}
	return false
}
