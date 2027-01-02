//go:build linux || darwin

package rimokon

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/message"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// looks is what can be seen on a message's picture: its background, the colour of its text, and where that is.
type looks struct {
	ground, ink color.RGBA
	text        image.Rectangle
	img         image.Image
}

func look(t *testing.T, name string) looks {
	t.Helper()
	f, err := os.Open(name)
	must(t, err)
	defer f.Close()
	img, err := png.Decode(f)
	must(t, err)
	at := func(x, y int) color.RGBA { return color.RGBAModel.Convert(img.At(x, y)).(color.RGBA) }
	l := looks{ground: at(0, 0), img: img}
	seen := map[color.RGBA]int{}
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			if c := at(x, y); c != l.ground {
				l.text = l.text.Union(image.Rect(x, y, x+1, y+1))
				// The edges of letters are between the two colours; the most of them is the text's own
				if seen[c]++; seen[c] > seen[l.ink] {
					l.ink = c
				}
			}
		}
	}
	return l
}

// differs is how many pixels aren't the same in two pictures, for each hundred that have text in the first.
func (l looks) differs(from looks) int {
	text, other := 0, 0
	for y := range l.img.Bounds().Dy() {
		for x := range l.img.Bounds().Dx() {
			c := color.RGBAModel.Convert(l.img.At(x, y))
			if c != color.Color(l.ground) {
				text++
			}
			if c != color.RGBAModel.Convert(from.img.At(x, y)) {
				other++
			}
		}
	}
	return other * 100 / max(1, text)
}

// Each option of the command sets its own part of the picture that it saves.
func TestMessageOptionsSetThePicture(t *testing.T) {
	ffmpeg, err := message.FFmpeg(context.Background())
	contract.Need(t, err == nil, "message previews need FFmpeg")
	out, err := exec.Command(ffmpeg, "-hide_banner", "-filters").CombinedOutput()
	contract.Need(t, err == nil && strings.Contains(string(out), " Render ASS subtitles "), "message previews need FFmpeg with libass")
	h := contract.New(t)
	h.Stub("ffmpeg", "exec "+textfmt.ShellQuote(ffmpeg)+` "$@"`)
	save := func(options ...string) looks {
		t.Helper()
		name := h.Path("picture.png")
		os.Remove(name)
		h.Rimokon(append(append([]string{"message", "--save", name}, options...), "Dinner")...).Want(0, "Picture saved.\n", "")
		return look(t, name)
	}
	plum, mint := color.RGBA{0x3a, 0x12, 0x38, 255}, color.RGBA{0xbc, 0xdc, 0xcb, 255}
	usual := save()
	if usual.ground != mint || usual.ink != plum {
		t.Errorf("by itself: %v on %v, not plum on mint", usual.ink, usual.ground)
	}

	gold, navy := color.RGBA{0xff, 0xd7, 0x00, 255}, color.RGBA{0x10, 0x18, 0x20, 255}
	for _, tc := range []struct {
		options     []string
		ink, ground color.RGBA
	}{
		{[]string{"--color", "#FFD700", "--background", "#101820"}, gold, navy},
		{[]string{"--background=#101820", "--color=#ffd700"}, gold, navy},
		{[]string{"--color", "#101820"}, navy, mint},
		{[]string{"--background", "#FFD700"}, plum, gold},
	} {
		if got := save(tc.options...); got.ink != tc.ink || got.ground != tc.ground {
			t.Errorf("%q: %v on %v", tc.options, got.ink, got.ground)
		}
	}

	// A letter's height follows the size: 296, 222 and 160 pixels
	heights := map[string]float64{}
	for _, size := range []string{"small", "medium", "large"} {
		got := save("--size", size)
		heights[size] = float64(got.text.Dy())
		if got.ink != plum || got.ground != mint {
			t.Errorf("--size %s: %v on %v", size, got.ink, got.ground)
		}
	}
	for size, pixels := range map[string]float64{"medium": 222, "small": 160} {
		if got, want := heights[size]/heights["large"], pixels/296; math.Abs(got-want) > 0.02 {
			t.Errorf("--size %s is %.2f of large, not %.2f: %v", size, got, want, heights)
		}
	}
	if float64(usual.text.Dy()) != heights["large"] {
		t.Errorf("by itself it isn't large: %d, %v", usual.text.Dy(), heights)
	}

	font, err := filepath.Abs("../../message/fonts/BalooBhaijaan2-ExtraBold.ttf")
	must(t, err)
	if got := save("--font", font); got.differs(usual) < 20 || got.ink != plum {
		t.Errorf("--font FILE: %d %% of it isn't as the usual font, in %v", got.differs(usual), got.ink)
	}
	if got := save("--font", "rounded"); got.differs(usual) != 0 {
		t.Errorf("--font rounded isn't the usual one: %d %% differs", got.differs(usual))
	}
}

// A mistake in an option is said before anything is done: no picture, and nothing to the TV.
func TestMessageOptionMistakes(t *testing.T) {
	h, tv := dlnaMessageHome(t)
	h.ForbidTools("ffmpeg")
	refused := func(says string, args ...string) {
		t.Helper()
		if r := h.Rimokon(args...); r.Code != 2 || r.Out != "" || !strings.HasSuffix(r.Err, ": "+says+"\n") {
			t.Errorf("%q: %+v", args, r)
		}
	}
	for _, tc := range []struct {
		options []string
		says    string
	}{
		{[]string{"--size", "huge"}, "size must be small, medium or large"},
		{[]string{"--color", "red"}, "colours must be #RRGGBB"},
		{[]string{"--background", "#12345"}, "colours must be #RRGGBB"},
		{[]string{"--color", "#777777", "--background", "#888888"}, "choose text and background colours with at least 4.5:1 contrast"},
		{[]string{"--color", "#BCDCCB"}, "choose text and background colours with at least 4.5:1 contrast"}, // on itself
	} {
		for _, save := range []bool{true, false} {
			args := append([]string{"message"}, tc.options...)
			if save {
				args = append(args, "--save", h.Path("picture.png"))
			}
			refused(tc.says, append(args, "Dinner")...)
		}
	}
	refused("message needs non-empty text without control characters", "message", " ")
	if _, err := os.Stat(h.Path("picture.png")); !os.IsNotExist(err) {
		t.Error("there's a picture")
	}
	if st := tv.State(); len(st.Actions) != 0 {
		t.Errorf("the TV was asked: %v", st.Actions)
	}
}
