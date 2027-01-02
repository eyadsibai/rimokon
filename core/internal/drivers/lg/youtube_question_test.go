package lg

import (
	"bytes"
	"fmt"
	stdimage "image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/image"
	lgsim "github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// The pictures here are the simulated LG's, which draws the question after a real one's eleven screenshots (#152). Those
// show somebody's TV at home, so they aren't here. The recogniser was tried on them on 2 January 2027. In seven it found
// the question, with the ring on the right tile. In the one that was taken before the sign was back it didn't, and
// in the three without a ring it found the gear and the button for a guest, each for what it is.

// shown is a picture as a TV's screenshot has it: after a JPEG.
func shown(t *testing.T, img stdimage.Image) *image.Shot {
	t.Helper()
	var file bytes.Buffer
	if err := jpeg.Encode(&file, img, nil); err != nil {
		t.Fatal(err)
	}
	return decoded(t, file.Bytes())
}

func decoded(t *testing.T, file []byte) *image.Shot {
	t.Helper()
	shot, err := image.Decode(file)
	if err != nil {
		t.Fatal(err)
	}
	return shot
}

// rows are the questions that the tests go through: one to six accounts, none of them a child's, or the first or the
// last, and eight that all have one picture, which YouTube has for those without one.
func rows() (rows []lgsim.Accounts) {
	for accounts := 1; accounts <= 6; accounts++ {
		for _, kids := range []int{0, 1, accounts} {
			if kids != 1 || accounts > 1 {
				rows = append(rows, lgsim.Accounts{Accounts: accounts, Kids: kids})
			}
		}
	}
	return append(rows, lgsim.Accounts{Accounts: 8, Alike: true})
}

func rowName(a lgsim.Accounts) string {
	return fmt.Sprintf("%d accounts, number %d a child's, alike %v", a.Accounts, a.Kids, a.Alike)
}

// readAt is the question with the ring on one of its row after the other.
func readAt(t *testing.T, row lgsim.Accounts) (read []question) {
	t.Helper()
	for at := range row.Accounts + 1 {
		row.At = at
		q, sure := readQuestion(decoded(t, row.Picture()))
		if !sure {
			t.Fatalf("with the ring on %d it isn't found", at+1)
		}
		read = append(read, q)
	}
	return read
}

// The question is found with each number of accounts, wherever its ring is, and where there are tiles around it.
// From one picture to another it's told how far the ring went, or that it can't be told, and never anything wrong.
func TestQuestionIsRead(t *testing.T) {
	for _, row := range rows() {
		t.Run(rowName(row), func(t *testing.T) {
			t.Parallel()
			read := readAt(t, row)
			for at, q := range read {
				if q.account != (at < row.Accounts) {
					t.Errorf("with the ring on %d: an account %v", at+1, q.account)
				}
				for n, p := range q.places {
					if want := at+n >= 0 && at+n <= row.Accounts; p.taken != want {
						t.Errorf("with the ring on %d: a tile on place %d: %v", at+1, at+n+1, p.taken)
					}
				}
				want := taken
				if at == 0 {
					if want = empty; row.Accounts >= 4 { // the row begins so far to the left that it can't be seen
						want = offScreen
					}
				}
				if q.left != want {
					t.Errorf("with the ring on %d: its left is %d, want %d", at+1, q.left, want)
				}
			}
			for from, q := range read {
				for to, next := range read {
					by, sure := q.moved(next)
					if near := abs(to-from) <= 1; sure != near || sure && by != to-from {
						t.Errorf("from %d to %d: moved %d (%v)", from+1, to+1, by, sure)
					}
					if q.same(next) != (from == to) {
						t.Errorf("%d and %d: the same %v", from+1, to+1, q.same(next))
					}
				}
			}
		})
	}
}

// Where DOWN goes is found from wherever the ring was, and taken for nothing else: an account's gear is that account's.
func TestBelowTheRow(t *testing.T) {
	for _, row := range rows() {
		t.Run(rowName(row), func(t *testing.T) {
			t.Parallel()
			read := readAt(t, row)
			for at := range read {
				row.At = at
				gear := at < row.Accounts
				for _, keys := range [][]string{{}, {"DOWN"}, {"DOWN", "DOWN"}} {
					shot := decoded(t, row.After(keys...).Picture())
					want, wantSure := theGuest, len(keys) > 0
					if gear && len(keys) == 1 {
						want = theGear
					}
					if got, sure := read[at].below(shot); sure != wantSure || sure && got != want {
						t.Errorf("from %d, after %q: %d (%v), want %d", at+1, keys, got, sure, want)
					}
					if _, asks := readQuestion(shot); asks != (len(keys) == 0) {
						t.Errorf("from %d, after %q: a ring %v", at+1, keys, asks)
					}
					for other, q := range read {
						if got, sure := q.below(shot); other != at && sure && (len(keys) == 0 || got != theGuest) {
							t.Errorf("from %d, after %q on %d: %d", other+1, keys, at+1, got)
						}
					}
				}
			}
		})
	}
}

func box4(x0, y0, x1, y1 int) stdimage.Rectangle { return stdimage.Rect(x0, y0, x1, y1) }

func paint(img draw.Image, r stdimage.Rectangle, c color.Color) {
	draw.Draw(img, r, stdimage.NewUniform(c), stdimage.Point{}, draw.Src)
}

var (
	black = color.RGBA{0, 0, 0, 255}
	white = color.RGBA{245, 245, 245, 255}
	red   = color.RGBA{255, 0, 30, 255}
	dark  = color.RGBA{14, 12, 15, 255}
)

func plain(c color.Color) *stdimage.RGBA {
	img := stdimage.NewRGBA(box4(0, 0, whoWidth, whoHeight))
	paint(img, img.Bounds(), c)
	return img
}

// asked is the question of three accounts, with the ring on one of its row.
func asked(t *testing.T, at int) *stdimage.RGBA {
	t.Helper()
	return decoded(t, lgsim.Accounts{Accounts: 3, At: at}.Picture()).RGBA()
}

// Nothing that lacks a part of the question is taken for it, nor is a picture of it that isn't whole: on its way in or
// out, or with something over it.
func TestNotTheQuestion(t *testing.T) {
	// with paints a part of the question over
	with := func(at int, c color.Color, parts ...stdimage.Rectangle) *stdimage.RGBA {
		img := asked(t, at)
		for _, r := range parts {
			paint(img, r, c)
		}
		return img
	}
	shifted := func(dx, dy int) *stdimage.RGBA {
		img := plain(dark)
		draw.Draw(img, img.Bounds(), asked(t, 1), stdimage.Pt(dx, dy), draw.Src)
		return img
	}
	dim := func(by float64) *stdimage.RGBA {
		img := asked(t, 1)
		for i := range img.Pix {
			if i%4 != 3 {
				img.Pix[i] = uint8(by * float64(img.Pix[i]))
			}
		}
		return img
	}
	// Something like YouTube's own pages: its sign, rows of pictures, and a row of channels that are round
	home := func(channels bool) *stdimage.RGBA {
		img := plain(dark)
		draw.Draw(img, box4(400, 60, 560, 110), asked(t, 1), stdimage.Pt(400, 60), draw.Src)
		for row := range 2 {
			for col := range 4 {
				paint(img, box4(110+col*210, 150+row*190, 300+col*210, 260+row*190), color.RGBA{uint8(60 + 40*col), uint8(90 + 30*row), 120, 255})
				paint(img, box4(110+col*210, 270+row*190, 260+col*210, 282+row*190), white)
			}
		}
		if channels {
			draw.Draw(img, box4(0, 145, 960, 365), asked(t, 1), stdimage.Pt(0, 145), draw.Src)
		}
		return img
	}
	both := func() *stdimage.RGBA { // a ring around two
		img := asked(t, 1)
		draw.Draw(img, box4(640, 150, 960, 440), asked(t, 3), stdimage.Pt(640, 150), draw.Src)
		return img
	}
	onScreen := func(question map[string]any, keys ...string) *stdimage.RGBA {
		sim, err := lgsim.Start(lgsim.Options{})
		if err != nil {
			t.Fatal(err)
		}
		defer sim.Close()
		if err := sim.Set(map[string]any{"app": youtubeApp, "youtube_accounts": question, "remote": keys}); err != nil {
			t.Fatal(err)
		}
		return decoded(t, sim.Screen()).RGBA()
	}
	second, sure := readQuestion(shown(t, asked(t, 1)))
	if !sure {
		t.Fatal("the question itself isn't found")
	}
	for what, img := range map[string]stdimage.Image{
		"black":                           plain(black),
		"white":                           plain(white),
		"red":                             plain(red),
		"YouTube's home page":             home(false),
		"a row of round channels":         home(true),
		"without the sign":                with(1, dark, box4(430, 70, 465, 97)),
		"without the sign's word":         with(1, dark, box4(465, 70, 530, 97)),
		"with the sign on its way in":     onScreen(map[string]any{"kids": 2, "fades": 1000}, "RIGHT"),
		"more red by the sign":            with(1, red, box4(400, 74, 420, 94)),
		"without a button for a guest":    onScreen(map[string]any{"accounts": 3, "no_guest": true}, "RIGHT"),
		"half a button for a guest":       with(1, dark, box4(500, 450, 545, 495)),
		"without the ring":                with(1, dark, box4(300, 155, 476, 332)),
		"a part of the ring":              with(1, dark, box4(300, 155, 340, 190)),
		"without a name":                  with(1, dark, box4(300, 336, 476, 362)),
		"without the button for settings": with(1, dark, box4(360, 400, 420, 445)),
		"no plus on a white tile":         with(3, white, box4(705, 210, 775, 278)),
		"two rings":                       both(),
		"the gear chosen":                 onScreen(map[string]any{"accounts": 3, "at": 2}, "DOWN"),
		"something beside the ring":       with(1, white, box4(476, 200, 480, 240)),
		"a subtitle":                      with(1, white, box4(200, 440, 760, 500)),
		"a bar over the tiles":            with(1, color.RGBA{60, 60, 60, 255}, box4(0, 250, 960, 300)),
		"a list beside it":                with(1, color.RGBA{230, 230, 230, 255}, box4(0, 0, 420, 540)),
		"a little to the left":            shifted(12, 0),
		"a little higher":                 shifted(0, 5),
		"on its way in":                   dim(0.5),
		"a larger screenshot":             stdimage.NewRGBA(box4(0, 0, 1920, 1080)),
	} {
		if q, sure := readQuestion(shown(t, img)); sure {
			t.Errorf("%s was taken for the question, with the ring at %.0f", what, q.ring)
		}
		if at, sure := second.below(shown(t, img)); sure {
			t.Errorf("%s was taken for what's under the row: %d", what, at)
		}
	}
	for at := range 4 {
		if _, sure := readQuestion(shown(t, asked(t, at))); !sure {
			t.Errorf("the question itself isn't found, with the ring on %d", at+1)
		}
	}
	// What YouTube shows over it for some seconds when a remote links itself (the real one's picture 6)
	notice := asked(t, 0)
	paint(notice, box4(700, 36, 924, 101), color.RGBA{24, 24, 24, 255})
	paint(notice, box4(760, 54, 912, 64), white)
	if q, sure := readQuestion(shown(t, notice)); !sure || !q.account {
		t.Error("with a notice at the top right it isn't found")
	}
}

// Nor is the gear, or the button for a guest, found where a part of it is missing, or something is there that isn't.
func TestNotBelowTheRow(t *testing.T) {
	first, sure := readQuestion(shown(t, asked(t, 0)))
	if !sure {
		t.Fatal("the question itself isn't found")
	}
	gear, guest := []string{"DOWN"}, []string{"DOWN", "DOWN"}
	with := func(keys []string, c color.Color, parts ...stdimage.Rectangle) *stdimage.RGBA {
		img := decoded(t, lgsim.Accounts{Accounts: 3}.After(keys...).Picture()).RGBA()
		for _, r := range parts {
			paint(img, r, c)
		}
		return img
	}
	light := color.RGBA{241, 241, 241, 255}
	ring := func(keys []string) *stdimage.RGBA { // as well as a white button
		img := with(keys, dark)
		draw.Draw(img, box4(300, 150, 480, 335), asked(t, 1), stdimage.Pt(300, 150), draw.Src)
		return img
	}
	for what, img := range map[string]stdimage.Image{
		"the gear without YouTube's sign":   with(gear, dark, box4(430, 70, 530, 97)),
		"the gear without a tile":           with(gear, dark, box4(313, 176, 463, 361)),
		"the gear without the button":       with(gear, dark, box4(415, 450, 545, 495)),
		"a white round without a gear":      with(gear, light, box4(203, 413, 224, 434)),
		"half a gear":                       with(gear, dark, box4(190, 400, 212, 445)),
		"the gear and a ring":               ring(gear),
		"the gear and the button":           with(gear, light, box4(421, 456, 539, 465), box4(421, 484, 539, 491)),
		"the button without YouTube's sign": with(guest, dark, box4(430, 70, 530, 97)),
		"the button without a tile":         with(guest, dark, box4(138, 176, 288, 361)),
		"a white bar without a text":        with(guest, light, box4(440, 460, 520, 486)),
		"half a button":                     with(guest, dark, box4(500, 450, 545, 495)),
		"a light page under it":             with(guest, light, box4(0, 492, 960, 540)),
		"the button and a ring":             ring(guest),
		"another picture on a tile":         with(guest, light, box4(330, 200, 440, 300)),
	} {
		if at, sure := first.below(shown(t, img)); sure {
			t.Errorf("%s: taken for %d", what, at)
		}
	}
	for want, keys := range map[under][]string{theGear: gear, theGuest: guest} {
		if at, sure := first.below(shown(t, with(keys, dark))); !sure || at != want {
			t.Errorf("after %q: %d (%v)", keys, at, sure)
		}
	}
}

// Nor is a scene of a video: here the question's own page without its row, with heaps of round and square spots in
// that place.
func TestNoSceneIsTheQuestion(t *testing.T) {
	random := rand.New(rand.NewPCG(152, 2027))
	for i := range 60 {
		img := asked(t, 0)
		paint(img, box4(0, 110, 960, 445), dark)
		shade := func(least int) uint8 { return uint8(least + random.IntN(256-least)) }
		for range 14 {
			c := color.RGBA{shade(0), shade(0), shade(0), 255}
			x, y, r := random.IntN(960), 110+random.IntN(335), 10+random.IntN(90)
			if i%2 == 0 { // light rings as large as the real one, and light letters under them
				x, y, r, c = 130+random.IntN(700), 240+random.IntN(8), 82+random.IntN(8), color.RGBA{shade(200), shade(200), shade(200), 255}
				paint(img, box4(x-30, 343, x+30, 355), c)
			}
			if random.IntN(3) == 0 {
				paint(img, box4(x-r, max(y-r/2, 110), x+r, min(y+r/2, 445)), c)
				continue
			}
			for at := range 500 {
				turn := 2 * math.Pi * float64(at) / 500
				for in := range 4 + random.IntN(3) {
					img.Set(x+int(float64(r-in)*math.Cos(turn)), y+int(float64(r-in)*math.Sin(turn)), c)
				}
			}
		}
		if q, sure := readQuestion(shown(t, img)); sure {
			t.Errorf("scene %d was taken for the question, with the ring at %.0f", i, q.ring)
		}
	}
}
