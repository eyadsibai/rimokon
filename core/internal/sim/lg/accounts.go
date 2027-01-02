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
	"maps"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// ----- YouTube asking who's watching, on the screen -----
//
// "youtube_picker" (lounge.go) is the question without a picture. This one is drawn, and the arrows
// and OK work on it. It's drawn after eleven screenshots of a real LG, a C3 with webOS in English, of
// 2 January 2027 (#152): YouTube's sign on top, the accounts in a row with "Add account" at its end, a ring
// around one of them, a gear under that, and a button "Watch as guest". On a child's account YouTube has
// the colours and the sign of YouTube Kids, and the sign comes later than the ring (Fades).
// The screenshots aren't in the repository, as they're somebody's TV at home.
//
// That LG did this, too:
//   - LEFT on the first and RIGHT on the last change nothing. The ring is on its new place within a
//     second.
//   - DOWN went from an account to its gear, which was white then and nothing had a ring, and from there
//     to "Watch as guest", white too and the red behind it gone. From "Add account" it went to that at once,
//     and UP went back.
//   - It asked when YouTube was opened on the TV itself, and after a video that had been sent to it was
//     over. Started over DIAL it didn't, and went on with the last account (Opened). Opened on the TV
//     it named no screen over DIAL while it asked, also when it was launched there once more.
//   - A video that was sent to it while it asked didn't play within 40 seconds, and the lounge said only that
//     it's in the list (takesVideo). In December one was heard behind the question (#149): Behind.
//   - Asked over the lounge what plays, it said nothing while it asked who's watching, as on its home page, and
//     named the video while one played (answersWhatPlays).
//
// The screen saver of a real LG came over Plex about two minutes after the last key. The TV's power state was "Screen
// Saver" then, Plex was still the app in front, and an arrow only ended it. Over a paused video it was black with a
// clock (RealSaver). Saver is that one, over the question.
//
// Guesses are a row of another length than four, LEFT and RIGHT on the gear and the button, the gear of a child's
// account, a question without "Watch as guest" (NoGuest), a screen saver over the question, and what comes after OK:
// nobody pressed it.

// Accounts is the question, as its screen has it.
type Accounts struct {
	Accounts int  `json:"accounts"` // so many, from the left, and then "Add account"
	Kids     int  `json:"kids"`     // the one that's a child's, from 1 (0: none)
	At       int  `json:"at"`       // which of the row has the ring, from 0
	Alike    bool `json:"alike"`    // every account has the same picture
	NoGuest  bool `json:"no_guest"` // there's no "Watch as guest"

	Opened  bool    `json:"opened"`  // it asks only when it was opened on the TV itself
	Behind  bool    `json:"behind"`  // a video plays behind the question, instead of waiting for an account
	Relinks bool    `json:"relinks"` // the app leaves YouTube's lounge once an account is chosen, and comes back without the video
	Loads   Seconds `json:"loads"`   // it asks so long after it came on the screen
	Loses   int     `json:"loses"`   // the next so many keys do nothing
	Ignores string  `json:"ignores"` // and this one never does
	Slow    Seconds `json:"slow"`    // what a key does is seen so much later
	Fades   Seconds `json:"fades"`   // the sign comes so much later than the ring, to a child's account and from it
	Saver   bool    `json:"saver"`   // the TV's own screen saver lies over it, until a key ends that

	// Chosen is what OK was pressed on: an account's number, "add", "settings" or "guest". The question is gone then.
	Chosen string `json:"chosen"`

	under  int       // the gear or the button for a guest is what OK presses: 0 is the one with the ring
	signed time.Time // when the sign is there again
}

const (
	theGear = iota + 1
	theGuest
)

// The places and shades of the real one's screenshots, which are 960x540. The driver has its own
// (drivers/lg/youtube_question.go): a new look of YouTube's changes both.
const (
	tilePitch              = 526.0 / 3 // from a tile's middle to the next one's: four are at 213, 388.3, 563.7 and 739
	rowMiddle              = 476.0
	mostTiles              = 5 // on the screen at once
	tileY, tileRadius      = 251.0, 74.5
	chosenY, chosenRadius  = 243.5, 86.5 // the one with the ring is larger
	ringWidth              = 5.0
	nameY, handleY, kindY  = 341, 366, 385
	gearY, buttonRadius    = 423.0, 18.0
	guestY, guestHalf      = 473.5, 59.0
	ringShade, whiteShade  = 241, 238
	nameShade, smallShade  = 170, 120
	lighter                = 0.1 // a tile without a picture, and a button, are so much lighter than what's behind them
	signY, signHeight      = 73, 20
	signLeft, kidsSignLeft = 432, 447
)

// accountsFrom is the question that "youtube_accounts" asks for. null is none.
func accountsFrom(v any) (*Accounts, error) {
	if v == nil {
		return nil, nil
	}
	a := Asking(2)
	d := json.NewDecoder(bytes.NewReader([]byte(simkit.JSON(v))))
	d.DisallowUnknownFields()
	if err := d.Decode(&a); err != nil || a.Accounts < 0 || a.Accounts > 9 || a.Kids < 0 || a.Kids > a.Accounts || a.At < 0 || a.At > a.Accounts ||
		a.Loads < 0 || a.Slow < 0 || a.Fades < 0 || a.Loses < 0 || a.Chosen != "" {
		return nil, errors.New(`youtube_accounts is {"accounts": 2, "kids": 0, "at": 0, "alike": false, "no_guest": false, "opened": false, ` +
			`"behind": false, "relinks": false, "loads": 0, "loses": 0, "ignores": "", "slow": 0, "fades": 0, "saver": false}, or null`)
	}
	return &a, nil
}

// Asking is the question with so many accounts, as it comes up: with the ring on the first.
func Asking(accounts int) Accounts { return Accounts{Accounts: accounts} }

// clone is a copy of it, for State.
func (a *Accounts) clone() *Accounts {
	if a == nil {
		return nil
	}
	c := *a
	return &c
}

// place is the middle of a tile of the row, from 0. A row that's longer than the screen moves to the left
// once the ring would leave it.
func (a Accounts) place(n int) float64 {
	tiles := a.Accounts + 1
	first := rowMiddle - float64(min(tiles, mostTiles)-1)*tilePitch/2
	return first + float64(n-max(0, a.At-mostTiles+1))*tilePitch
}

// onKids says whether the ring is on a child's account, or its gear white.
func (a Accounts) onKids() bool { return a.under != theGuest && a.Kids > 0 && a.At == a.Kids-1 }

// press is a key for it. true is OK on something.
func (a *Accounts) press(key string) (chosen bool) {
	kids := a.onKids()
	switch {
	case key == "DOWN" && (a.under > 0 || a.At == a.Accounts):
		if !a.NoGuest {
			a.under = theGuest
		}
	case key == "DOWN":
		a.under = theGear
	case key == "UP":
		a.under = 0
	case key == "ENTER" && a.under == theGuest:
		a.Chosen = "guest"
	case key == "ENTER" && a.under == theGear:
		a.Chosen = "settings"
	case key == "ENTER" && a.At == a.Accounts:
		a.Chosen = "add"
	case key == "ENTER":
		a.Chosen = strconv.Itoa(a.At + 1)
	case a.under > 0:
	case key == "LEFT":
		a.At = max(a.At-1, 0)
	case key == "RIGHT":
		a.At = min(a.At+1, a.Accounts)
	}
	if a.onKids() != kids {
		a.signed = time.Now().Add(a.Fades.Duration())
	}
	return a.Chosen != ""
}

// After is the question once these keys were pressed.
func (a Accounts) After(keys ...string) Accounts {
	for _, key := range keys {
		a.press(key)
	}
	return a
}

// ----- the app that asks (s.mu held) -----

// asking is the question, while it's on the screen.
func (s *Sim) asking() *Accounts {
	a := s.st.Accounts
	if a == nil || a.Chosen != "" || a.Opened && s.fresh || s.st.App != youTube || time.Since(s.lounge.opened) < a.Loads.Duration() {
		return nil
	}
	return a
}

// unanswered says whether the app waits for an account, seen or not: what it plays isn't told to the lounge.
func (s *Sim) unanswered() bool {
	app, a := s.st.Lounge, s.st.Accounts
	return app != nil && len(app.Picker) > 0 || a != nil && (a.Chosen == "" && !(a.Opened && s.fresh) || a.onAPage())
}

// onAPage says whether OK opened a page to sign in on, or an account's settings, instead of choosing one.
func (a *Accounts) onAPage() bool { return a.Chosen == "add" || a.Chosen == "settings" }

// powerSaid is the power state that the TV reports.
func (s *Sim) powerSaid() string {
	if a := s.asking(); a != nil && a.Saver && s.st.Power == active {
		return "Screen Saver"
	}
	return s.st.Power
}

// pressedOnQuestion is a key for the question, if it's on the screen.
func (s *Sim) pressedOnQuestion(key string) {
	a := s.asking()
	if a == nil {
		return
	}
	if a.Saver {
		a.Saver = false
		return
	}
	if a.Loses > 0 || key == a.Ignores {
		a.Loses = max(a.Loses-1, 0)
		return
	}
	does := func() {
		if a == s.asking() && a.press(key) {
			s.accountChosen()
		}
	}
	if a.Slow == 0 {
		does()
		return
	}
	time.AfterFunc(a.Slow.Duration(), func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		does()
	})
}

// accountChosen is the app going on.
func (s *Sim) accountChosen() {
	if s.st.Accounts.onAPage() {
		return
	}
	held := s.lounge.held
	s.lounge.held = nil
	if s.st.Accounts.Relinks {
		s.leaveLounge()
		return
	}
	if held != nil {
		s.inLounge().Video, s.inLounge().Start = held.Video, held.Start
	}
	s.saysWhatPlays(slices.Collect(maps.Values(s.lounge.links))...)
}

// ----- its picture -----

// pictures are those that were drawn, by what's on them: a test looks at the same few again and again.
var pictures sync.Map

// Picture is the question as a screenshot has it, a JPEG.
func (a Accounts) Picture() []byte {
	type view struct {
		accounts, kids, at, under     int
		alike, noGuest, signed, saver bool
	}
	on := view{a.Accounts, a.Kids, a.At, a.under, a.Alike, a.NoGuest, !time.Now().Before(a.signed), a.Saver}
	if drawn, ok := pictures.Load(on); ok {
		return drawn.([]byte)
	}
	drawn := asJPEG(a.draw(on.signed))
	pictures.Store(on, drawn)
	return drawn
}

// draw is that picture, with YouTube's sign or still without.
func (a Accounts) draw(signed bool) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 960, 540))
	if a.Saver {
		draw.Draw(img, img.Bounds(), image.Black, image.Point{}, draw.Src)
		write(img, "12 34", 480, 250, 2, grey(200))
		return img
	}
	button, ink := pale, grey(whiteShade)
	switch {
	case a.under == theGuest:
		button, ink = plainly(grey(ringShade)), grey(20)
		draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{17, 17, 18, 255}), image.Point{}, draw.Src)
		fade(img, 480, 560, 700, grey(57))
	case a.onKids():
		kidsBackdrop(img)
	default:
		backdrop(img)
	}
	if signed {
		sign(img, a.onKids())
	}
	for n := range a.Accounts + 1 {
		a.tile(img, n)
	}
	if a.NoGuest {
		return img
	}
	for x := 480 - guestHalf; x < 480+guestHalf; x++ {
		// A bar with round ends
		end := max(0, math.Abs(x+0.5-480)-guestHalf+buttonRadius)
		half := math.Sqrt(max(0, buttonRadius*buttonRadius-end*end))
		column(img, int(x), guestY-half, guestY+half, button)
	}
	write(img, "watch as guest", 480, 467, 0.7, ink)
	return img
}

// tile draws one of the row, with the ring or without, and what's under it.
func (a Accounts) tile(img *image.RGBA, n int) {
	x, y, r := a.place(n), tileY, tileRadius
	name := []string{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine", ""}[n]
	shade := uint8(nameShade)
	chosen := n == a.At && a.under == 0
	if chosen {
		y, r, shade = chosenY, chosenRadius, whiteShade
	}
	if n == a.Accounts {
		name = "add account"
		disc, plus := pale, grey(whiteShade)
		if chosen {
			disc, plus = plainly(grey(ringShade)), grey(15)
		}
		spot(img, x, y, 0, r, disc)
		arm := 0.29 * r
		for _, part := range [][4]float64{{arm, 2.5}, {2.5, arm}} {
			for at := x - part[0]; at < x+part[0]; at++ {
				column(img, int(math.Round(at)), y-part[1], y+part[1], plainly(plus))
			}
		}
	} else {
		who := n + 1
		if a.Alike {
			who = 1
		}
		portrait(img, x, y, r, who)
	}
	if chosen {
		spot(img, x, y, r-ringWidth, r, plainly(grey(ringShade)))
	}
	write(img, name, x, nameY, 1, grey(shade))
	if n == a.At && a.under != theGuest && n < a.Accounts { // its handle, its kind, and the button for its settings
		write(img, "at "+name, x, handleY, 0.8, grey(smallShade))
		write(img, "youtube", x, kindY, 0.8, grey(smallShade))
		button, ink := pale, grey(whiteShade)
		if a.under == theGear {
			button, ink = plainly(grey(ringShade)), grey(20)
		}
		spot(img, x, gearY, 0, buttonRadius, button)
		spot(img, x, gearY, 6, 8.5, plainly(ink))
		spot(img, x, gearY, 1.5, 3.5, plainly(ink))
	}
}

// portrait is an account's picture: by turns a letter on a colour, as YouTube has it for an account
// without one, and something like a photo.
func portrait(img *image.RGBA, x, y, r float64, n int) {
	colours := []color.RGBA{{123, 31, 162, 255}, {196, 164, 132, 255}, {0, 121, 107, 255}, {90, 120, 168, 255}, {230, 81, 0, 255}}
	spot(img, x, y, 0, r, plainly(colours[(n-1)%len(colours)]))
	if n%2 == 1 {
		write(img, string(rune('a'+n-1)), x, int(y-0.45*r), 0.055*r, grey(245))
		return
	}
	// Hair, a head and shoulders, kept inside the round
	for _, part := range []struct {
		x, y, r float64
		c       color.RGBA
	}{{0.05 * float64(n-2), -0.19, 0.48, color.RGBA{60, 40, 30, 255}}, {0, -0.03, 0.4, color.RGBA{224, 180, 150, 255}},
		{0, 0.8, 0.62, color.RGBA{uint8(30 * n), 70, 90, 255}}} {
		blend(img, x+part.x*r, y+part.y*r, part.r*r, func(px, py, d float64) float64 {
			return min(1, max(0, part.r*r+0.5-d)) * min(1, max(0, r-0.5-math.Hypot(px-x, py-y)))
		}, plainly(part.c))
	}
}

// sign draws YouTube's sign and word, or YouTube Kids', in the middle together.
func sign(img *image.RGBA, kids bool) {
	left, word, wordX, scale := signLeft, "youtube", 496.0, 0.87
	if kids {
		left, word, wordX, scale = kidsSignLeft, "kids", 496.0, 1.05
	}
	red := image.NewUniform(color.RGBA{255, 0, 45, 255})
	draw.Draw(img, image.Rect(left+2, signY, left+28, signY+signHeight), red, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(left, signY+2, left+30, signY+signHeight-2), red, image.Point{}, draw.Src)
	for i := range 9 { // the white arrow in it
		draw.Draw(img, image.Rect(left+12+i, signY+6+i/2, left+13+i, signY+14-i/2), image.NewUniform(grey(255)), image.Point{}, draw.Src)
	}
	write(img, word, wordX, signY, scale, grey(250))
}

// backdrop is what's behind the question: the dark, which glows red to the lower right, and some shapes there.
func backdrop(img *image.RGBA) {
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{15, 13, 16, 255}), image.Point{}, draw.Src)
	fade(img, 960, 520, 900, color.RGBA{96, 10, 36, 255})
	for _, shape := range []struct {
		x, y, r float64
		c       color.RGBA
	}{{905, 490, 68, color.RGBA{170, 50, 120, 255}}, {783, 465, 73, color.RGBA{200, 50, 90, 255}}, {690, 580, 88, color.RGBA{200, 60, 50, 255}}} {
		spot(img, shape.x, shape.y, 0, shape.r, plainly(shape.c))
	}
}

// kidsBackdrop is YouTube Kids': the dark glows blue, and toys lie around. One of them is where a row of four
// would have a tile more on its left.
func kidsBackdrop(img *image.RGBA) {
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{10, 15, 17, 255}), image.Point{}, draw.Src)
	fade(img, 960, 520, 900, color.RGBA{14, 82, 105, 255})
	spot(img, 33, 205, 26, 38, plainly(color.RGBA{72, 16, 92, 255})) // a magnifying glass
	for i := range 34 {
		spot(img, 52+float64(i), 230+float64(i), 0, 5, plainly(color.RGBA{72, 16, 92, 255}))
	}
	spot(img, 785, 445, 62, 85, plainly(color.RGBA{10, 120, 105, 255})) // headphones
	for _, toy := range []struct {
		x, y, r float64
		c       color.RGBA
	}{{728, 98, 31, color.RGBA{120, 118, 20, 255}}, {813, 70, 29, color.RGBA{120, 118, 20, 255}}, {258, 28, 66, color.RGBA{110, 34, 26, 255}},
		{905, 118, 16, color.RGBA{180, 150, 50, 255}}, {896, 256, 9, color.RGBA{110, 30, 50, 255}}, {60, 416, 13, color.RGBA{70, 50, 170, 255}}, {231, 466, 36, color.RGBA{62, 58, 44, 255}}} {
		spot(img, toy.x, toy.y, 0, toy.r, plainly(toy.c))
	}
}

func grey(shade uint8) color.RGBA { return color.RGBA{shade, shade, shade, 255} }

// paint is what a place becomes, from what it was.
type paint func(was color.RGBA) color.RGBA

func plainly(c color.RGBA) paint { return func(color.RGBA) color.RGBA { return c } }

// pale is a little lighter than what was there.
func pale(was color.RGBA) color.RGBA { return mix(was, grey(255), lighter) }

func mix(was, c color.RGBA, by float64) color.RGBA {
	each := func(a, b uint8) uint8 { return uint8(float64(a) + by*(float64(b)-float64(a)) + 0.5) }
	return color.RGBA{each(was.R, c.R), each(was.G, c.G), each(was.B, c.B), 255}
}

// spot paints what's between two circles, with soft edges; from 0 it's a whole one.
func spot(img *image.RGBA, x, y, from, to float64, p paint) {
	blend(img, x, y, to, func(_, _, d float64) float64 {
		cover := min(1, max(0, to+0.5-d))
		if from > 0 {
			cover *= min(1, max(0, d-from+0.5))
		}
		return cover
	}, p)
}

// fade is light that's weaker the farther it is from its middle.
func fade(img *image.RGBA, x, y, r float64, c color.RGBA) {
	blend(img, x, y, r, func(_, _, d float64) float64 { return max(0, 1-d/r) * max(0, 1-d/r) }, plainly(c))
}

// blend paints around a middle, each place as much as cover says of it and of its distance from there.
func blend(img *image.RGBA, x, y, r float64, cover func(px, py, d float64) float64, p paint) {
	there := image.Rect(int(x-r-1), int(y-r-1), int(x+r+3), int(y+r+3)).Intersect(img.Bounds())
	for py := there.Min.Y; py < there.Max.Y; py++ {
		for px := there.Min.X; px < there.Max.X; px++ {
			dx, dy := float64(px)-x, float64(py)-y
			if by := cover(float64(px), float64(py), math.Sqrt(dx*dx+dy*dy)); by > 0 {
				was := img.RGBAAt(px, py)
				img.SetRGBA(px, py, mix(was, p(was), by))
			}
		}
	}
}

// column paints a line downwards.
func column(img *image.RGBA, x int, from, to float64, p paint) {
	for y := int(math.Round(from)); y < int(math.Round(to)); y++ {
		if image.Pt(x, y).In(img.Bounds()) {
			img.SetRGBA(x, y, p(img.RGBAAt(x, y)))
		}
	}
}

// write writes text around the middle x, below y, with its letters so many times as big.
func write(img *image.RGBA, text string, x float64, y int, scale float64, c color.RGBA) {
	plain := image.NewRGBA(image.Rect(0, 0, 16*len(text)+1, glyphRows+6))
	end := 0
	for _, ch := range text {
		end = writeLetter(plain, ch, end, 0, 255) + letterGap
	}
	width := int(scale * float64(max(end-letterGap, 0)))
	left := int(math.Round(x - float64(width)/2))
	for dy := range int(scale * float64(plain.Bounds().Dy())) {
		for dx := range width {
			if at := image.Pt(left+dx, y+dy); at.In(img.Bounds()) && plain.RGBAAt(int(float64(dx)/scale), int(float64(dy)/scale)).R > 0 {
				img.SetRGBA(at.X, at.Y, c)
			}
		}
	}
}

func asJPEG(img image.Image) []byte {
	var out bytes.Buffer
	jpeg.Encode(&out, img, nil) // into memory: it can't fail
	return out.Bytes()
}

// Screen is what a screenshot of the TV has now, without taking one.
func (s *Sim) Screen() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return []byte(s.screen())
}
