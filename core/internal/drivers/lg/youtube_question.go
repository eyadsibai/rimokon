package lg

import (
	"math"

	"github.com/eyadsibai/rimokon/core/internal/shared/image"
)

// ---------- YouTube asking who's watching, in a screenshot ----------
//
// YouTube may ask who's watching before anything else. It has a row of round pictures, the accounts and
// "Add account", a light ring around the one that OK chooses, and a button "Watch as guest" under them.
// youtube_account.go presses keys on it, so a screenshot counts as the question only when all that it always has is in
// its place: YouTube's sign, one ring, what belongs under that, and the button. Whatever else it is, it
// isn't the question. No words are read, as they're in the TV's language: two names are only compared.

// What the question looks like. Every number that depends on a picture of it is here. They were measured in eleven
// screenshots of a real LG (a C3, in English, with a row of four) on 2 January 2027, with the ring on each place and
// after DOWN (#152). The simulated LG draws by the same ones (sim/lg/accounts.go): a new look of YouTube's changes
// both.
const (
	whoWidth, whoHeight = 960, 540

	// The sign on top is YouTube's, or YouTube Kids' with the ring on a child's account: a red one, 29 to 30 wide and 20 to
	// 23 high, with 492 to 536 red pixels, and a light word. Together they're in the middle
	signLeft, signTop, signRight, signBottom = 390, 64, 570, 104
	redLeast, redMost                        = 400, 640
	wordLeast, wordMost                      = 150, 900

	// The row: from one middle to the next, and a tile's size. The one with the ring is larger, and stands higher
	tilesApart          = 526.0 / 3
	tilesY, tileRadius  = 251.0, 74.5
	ringY               = 243.5
	onRing, outsideRing = 83.5, 90.0 // the ring is from 82 to 86.5, and it's dark around it
	namesTop, namesEnd  = 339, 361
	nameHalf, nameInk   = 80, 20

	// Under an account with the ring: the button for its settings, a light gear on a round. DOWN turns the shades around
	gearY             = 423.0
	gearInk, gearMost = 45, 220

	// "Watch as guest": a bar with round ends, its text light, in the middle. DOWN turns the shades around
	guestTop, guestBottom     = 456, 491
	guestNarrow, guestWide    = 30, 260 // half of it
	guestTextTop, guestTextTo = 465, 484
	guestInk                  = 60

	// Shades, of 255. The ring has 226 and more, the chosen name and the sign's word 185, other names 130. Around the ring
	// it's at most 49. What's a little lighter than the dark behind it (the gear's round, the bar, "Add
	// account") is so by 20 to 25
	lightShade, nameShade, darkShade = 185, 130, 95
	paler, palerMost                 = 11, 45

	// Two looks at a tile are the same while no part of it changes its colour by more: what's see-through changes
	// by 30 with the colours behind it. Of a name so much may be other, as its edges are
	samePicture = 60
	sameName    = 0.4
)

// question is YouTube asking who's watching, as one screenshot has it.
type question struct {
	ring    float64 // the middle of the tile with the ring, from the left
	account bool    // that's an account, and not "Add account"
	left    side    // what's on its left
	places  map[int]place
}

// place is one in the row without the ring, by how far it's from the ring's: 1 is right of it.
type place struct {
	taken bool
	look  look
}

// side is what a screenshot tells of the place on the left of the ring.
type side int

const (
	offScreen side = iota // nothing for certain: it's off the screen
	empty
	taken
)

// look is a tile's picture made small, and where its name has ink, to see whether two are the same.
type look struct {
	cells [lookSide * lookSide][3]float64
	name  [(namesEnd - namesTop) * (2*nameHalf + 1)]bool
}

const lookSide, lookCell = 12, 8

// readQuestion is the question on a screenshot, or false when it isn't there for certain.
func readQuestion(img *image.Shot) (question, bool) {
	if img.W != whoWidth || img.H != whoHeight || !signThere(img) || !guestThere(img) {
		return question{}, false
	}
	ring, rings := ringOn(img)
	if rings != 1 || inkAt(img, ring, lightShade) < nameInk {
		return question{}, false
	}
	q := question{ring: ring, account: gearAt(img, ring), places: map[int]place{}}
	if !q.account && !plusAt(img, ring) {
		return question{}, false
	}
	for n := -5; n <= 5; n++ {
		x := ring + float64(n)*tilesApart
		if half := float64(lookSide * lookCell / 2); n == 0 || x-half < 0 || x+half >= whoWidth {
			continue
		}
		q.places[n] = placeAt(img, x)
	}
	switch left := ring - tilesApart; {
	case left > -tileRadius && takenAt(img, left):
		q.left = taken
	case left > nameHalf/8: // (a name's middle would be seen)
		q.left = empty
	}
	return q, true
}

// under is what OK would press once the ring has gone from the row with DOWN.
type under int

const (
	theRow under = iota // the ring is still there
	theGear
	theGuest
)

// below is where DOWN went from q: the gear or the button for a guest is white then, and the row as it was, but
// without a ring. false is a picture that has neither for certain.
func (q question) below(img *image.Shot) (under, bool) {
	if img.W != whoWidth || img.H != whoHeight || !signThere(img) || !takenAt(img, q.ring) {
		return theRow, false
	}
	if _, rings := ringOn(img); rings != 0 {
		return theRow, false
	}
	for n, was := range q.places {
		if !was.same(placeAt(img, q.ring+float64(n)*tilesApart)) {
			return theRow, false
		}
	}
	gear, guest := whiteGearAt(img, q.ring), whiteGuest(img)
	switch {
	case gear && !guest && guestThere(img):
		return theGear, true
	case guest && !gear:
		return theGuest, true
	}
	return theRow, false
}

func placeAt(img *image.Shot, x float64) place {
	p := place{taken: takenAt(img, x)}
	if p.taken {
		p.look = lookAt(img, x)
	}
	return p
}

// patch is where pixels of one kind are, and how many.
type patch struct{ left, top, right, bottom, count int }

func (b *patch) add(x, y int) {
	if b.count == 0 {
		*b = patch{x, y, x, y, 0}
	}
	b.left, b.top, b.right, b.bottom = min(b.left, x), min(b.top, y), max(b.right, x), max(b.bottom, y)
	b.count++
}

// signThere says whether YouTube's sign, or YouTube Kids', is on top: something red, a light word on its right, and both
// together in the middle.
func signThere(img *image.Shot) bool {
	var red, word patch
	for y := signTop; y < signBottom; y++ {
		for x := signLeft; x < signRight; x++ {
			if r, g, b := img.At(x, y); r >= 180 && g <= 95 && b <= 95 {
				red.add(x, y)
			} else if img.Gray(x, y) >= lightShade {
				word.add(x, y)
			}
		}
	}
	wide, high := red.right-red.left+1, red.bottom-red.top+1
	return red.count >= redLeast && red.count <= redMost && wide >= 26 && wide <= 34 && high >= 17 && high <= 27 &&
		word.count >= wordLeast && word.count <= wordMost && word.left > red.left && word.top >= red.top-4 && word.bottom <= red.bottom+6 &&
		abs(red.left+word.right-whoWidth) <= 10
}

// guestThere says whether the button for a guest is under the row: a bar a little lighter than what's above and below
// it, with a light text.
func guestThere(img *image.Shot) bool {
	return guestBar(img, func(inside, outside int) bool { return inside >= outside+paler && inside <= outside+palerMost },
		func(shade int) bool { return shade >= lightShade })
}

// whiteGuest says whether it's the one that OK presses: a white bar with a dark text.
func whiteGuest(img *image.Shot) bool {
	return guestBar(img, func(inside, outside int) bool { return inside >= lightShade && outside <= darkShade },
		func(shade int) bool { return shade <= darkShade })
}

// guestBar says whether there's a bar where the button for a guest is, as far to the left as to the right of the middle,
// with a text. is says it of the shades in the bar and of those above and below it, and text of the text's.
func guestBar(img *image.Shot, is func(inside, outside int) bool, text func(shade int) bool) bool {
	const middle = whoWidth / 2
	bar := func(x int) bool {
		return is(column(img, x, guestTop+3, guestTop+8), column(img, x, guestTop-9, guestTop-4)) &&
			is(column(img, x, guestBottom-8, guestBottom-3), column(img, x, guestBottom+5, guestBottom+10))
	}
	reach := func(by int) (far int) {
		for far < guestWide && bar(middle+by*(far+1)) {
			far++
		}
		return far
	}
	left, right := reach(-1), reach(1)
	if min(left, right) < guestNarrow || max(left, right) == guestWide || abs(left-right) > 6 {
		return false
	}
	ink := 0
	for y := guestTextTop; y < guestTextTo; y++ {
		for x := middle - left; x <= middle+right; x++ {
			if text(img.Gray(x, y)) {
				ink++
			}
		}
	}
	return ink >= guestInk
}

// column is the mean shade of some pixels below each other.
func column(img *image.Shot, x, from, to int) int {
	sum := 0
	for y := from; y < to; y++ {
		sum += img.Gray(x, y)
	}
	return sum / (to - from)
}

// around says how many of so many places on a circle are as is wants them. What's off the screen isn't counted.
func around(x, y, r float64, places int, is func(x, y int) bool) (yes, seen int) {
	for i := range places {
		turn := 2 * math.Pi * float64(i) / float64(places)
		px, py := int(math.Round(x+r*math.Cos(turn))), int(math.Round(y+r*math.Sin(turn)))
		if px < 0 || px >= whoWidth || py < 0 || py >= whoHeight {
			continue
		}
		if seen++; is(px, py) {
			yes++
		}
	}
	return yes, seen
}

// The places on the ring, and around it, from the middle of a tile.
var ringPlaces, outsidePlaces = circle(onRing), circle(outsideRing)

func circle(r float64) (places [64][2]int) {
	for i := range places {
		turn := 2 * math.Pi * float64(i) / float64(len(places))
		places[i] = [2]int{int(math.Round(r * math.Cos(turn))), int(math.Round(ringY + r*math.Sin(turn)))}
	}
	return places
}

// ringOn is the middle of the tile that has the ring, and how many rings there are: 2 for more than one.
func ringOn(img *image.Shot) (x float64, rings int) {
	ringAt := func(x int) bool {
		for _, at := range ringPlaces {
			if img.Gray(x+at[0], at[1]) < lightShade {
				return false
			}
		}
		for _, at := range outsidePlaces {
			if img.Gray(x+at[0], at[1]) > darkShade {
				return false
			}
		}
		return true
	}
	first, last := 0, 0
	for x := int(outsideRing); x < whoWidth-int(outsideRing); x++ {
		if !ringAt(x) {
			continue
		}
		if first == 0 {
			first, last, rings = x, x, 1
		} else if x-last > 2 {
			return 0, 2
		}
		last = x
	}
	return float64(first+last) / 2, rings
}

// inkAt is how much of a shade there is in a name's place.
func inkAt(img *image.Shot, x float64, shade int) (ink int) {
	for y := namesTop; y < namesEnd; y++ {
		for at := max(0, int(x)-nameHalf); at <= min(whoWidth-1, int(x)+nameHalf); at++ {
			if img.Gray(at, y) >= shade {
				ink++
			}
		}
	}
	return ink
}

// gearAt says whether the button for an account's settings is there: a light sign on a round that's a little
// lighter than what's around it.
func gearAt(img *image.Shot, x float64) bool {
	light, _, on, off := gearRound(img, x)
	return light >= gearInk && light <= gearMost && on >= off+paler && on <= off+palerMost
}

// whiteGearAt says whether it's the one that OK presses: a dark sign on a white round.
func whiteGearAt(img *image.Shot, x float64) bool {
	_, dark, on, off := gearRound(img, x)
	return dark >= gearInk && dark <= gearMost && on >= lightShade && off <= darkShade
}

// gearRound is how many pixels of the sign's place are light and how many dark, and the mean shade of the round around
// it and of what's beyond that.
func gearRound(img *image.Shot, x float64) (light, dark, on, off int) {
	inside, outside := 0, 0
	for dy := -23; dy <= 23; dy++ {
		for dx := -23; dx <= 23; dx++ {
			shade := img.Gray(int(math.Round(x))+dx, int(gearY)+dy)
			switch r := math.Hypot(float64(dx), float64(dy)); {
			case r <= 12 && shade >= nameShade:
				light++
			case r <= 12 && shade <= darkShade:
				dark++
			case r >= 13 && r <= 16:
				on, inside = on+shade, inside+1
			case r >= 20 && r <= 23:
				off, outside = off+shade, outside+1
			}
		}
	}
	return light, dark, on / inside, off / outside
}

// plusAt says whether the tile with the ring is "Add account": white all over, with a dark plus.
func plusAt(img *image.Shot, x float64) bool {
	dark := func(dx, dy float64) bool {
		return img.Gray(int(math.Round(x+dx)), int(math.Round(ringY+dy))) <= darkShade
	}
	for _, at := range []float64{-16, -8, 0, 8, 16} {
		if !dark(at, 0) || !dark(0, at) {
			return false
		}
	}
	for _, r := range []float64{32, 50, 70} {
		if yes, seen := around(x, ringY, r, 32, func(x, y int) bool { return img.Gray(x, y) >= lightShade }); yes < seen {
			return false
		}
	}
	return true
}

// takenAt says whether there's a tile in a place without the ring: it has a name, and a round edge. YouTube Kids'
// backdrop has things lying around that have neither.
func takenAt(img *image.Shot, x float64) bool {
	if inkAt(img, x, nameShade) >= nameInk {
		return true
	}
	edge, seen := 0, 0
	for i := range 48 {
		turn := 2 * math.Pi * float64(i) / 48
		shade := func(r float64) (int, bool) {
			px, py := int(math.Round(x+r*math.Cos(turn))), int(math.Round(tilesY+r*math.Sin(turn)))
			if px < 0 || px >= whoWidth {
				return 0, false
			}
			return img.Gray(px, py), true
		}
		in, ok := shade(tileRadius - 3)
		out, ok2 := shade(tileRadius + 3)
		if !ok || !ok2 {
			continue
		}
		if seen++; abs(in-out) >= paler {
			edge++
		}
	}
	return seen >= 8 && edge*3 >= seen*2
}

func lookAt(img *image.Shot, x float64) (l look) {
	const half = lookSide * lookCell / 2
	left, top := int(math.Round(x))-half, int(tilesY)-half
	for row := range lookSide {
		for col := range lookSide {
			var sum [3]int
			for dy := range lookCell {
				for dx := range lookCell {
					r, g, b := img.At(left+col*lookCell+dx, top+row*lookCell+dy)
					sum[0], sum[1], sum[2] = sum[0]+r, sum[1]+g, sum[2]+b
				}
			}
			for i, s := range sum {
				l.cells[row*lookSide+col][i] = float64(s) / (lookCell * lookCell)
			}
		}
	}
	for i := range l.name {
		at, y := int(math.Round(x))-nameHalf+i%(2*nameHalf+1), namesTop+i/(2*nameHalf+1)
		l.name[i] = at >= 0 && at < whoWidth && img.Gray(at, y) >= nameShade
	}
	return l
}

func (p place) same(other place) bool {
	if p.taken != other.taken {
		return false
	}
	for i := range p.look.cells {
		for c := range p.look.cells[i] {
			if math.Abs(p.look.cells[i][c]-other.look.cells[i][c]) > samePicture {
				return false
			}
		}
	}
	return p.look.sameName(other.look)
}

// sameName compares two names, one of them moved by up to two pixels: a place in the row is rounded to whole ones.
func (l look) sameName(other look) bool {
	const row = 2*nameHalf + 1
	ink := 0
	for i := range l.name {
		if l.name[i] {
			ink++
		}
		if other.name[i] {
			ink++
		}
	}
	for by := -2; by <= 2; by++ {
		unlike := 0
		for i, on := range l.name {
			if x := i%row + by; x >= 0 && x < row && on != other.name[i+by] {
				unlike++
			}
		}
		if float64(unlike) <= sameName*float64(ink)/2 {
			return true
		}
	}
	return false
}

// same says whether nothing moved from one picture to the next.
func (q question) same(next question) bool { return q.fits(next, 0) }

// moved is how many places the ring went to the right from q to next: -1, 0 or 1. false is when the
// two pictures don't say: something else is there, it went farther, or more than one of them would do.
// On a row that's longer than the screen the ring may stay and the row move, so it goes by the tiles around the ring.
func (q question) moved(next question) (by int, sure bool) {
	found := 0
	for _, n := range []int{-1, 0, 1} {
		if q.fits(next, n) {
			by, found = n, found+1
		}
	}
	return by, found == 1
}

// fits says whether next can be q with the ring gone by so many places to the right. Tiles are compared as
// they are without the ring, which makes them larger.
func (q question) fits(next question, by int) bool {
	const jitter = 3
	across := next.ring - q.ring
	if by == 0 {
		if math.Abs(across) > jitter || q.account != next.account {
			return false
		}
	} else if way := float64(by) * across; way < -jitter || way > tilesApart+jitter { // the row may come towards it
		return false
	}
	seen := 0
	for n, now := range next.places {
		was, ok := q.places[n+by]
		if !ok {
			continue
		}
		if !was.same(now) {
			return false
		}
		seen++
	}
	return seen >= 2
}
