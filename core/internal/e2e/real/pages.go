//go:build linux || darwin

package real

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// album is a folder with three photos, document a PDF of two pages: all drawn here.
func (r *runner) album() string    { return filepath.Join(r.root, "Pictures", "album") }
func (r *runner) document() string { return filepath.Join(r.root, "Pictures", "pages.pdf") }

// presentPages presents the photos, goes to the next, the next and back, and ends it; then the PDF.
// It says how long each page took, and takes a screenshot of each.
func presentPages(ctx context.Context, r *runner, diagnostic io.Writer) error {
	if err := r.need(r.tool("pdfinfo") && r.tool("pdftoppm"), "presenting a PDF needs pdfinfo and pdftoppm (poppler)"); err != nil {
		return err
	}
	if err := drawAlbum(r.album()); err != nil {
		return err
	}
	if err := os.WriteFile(r.document(), twoPages(), 0o600); err != nil {
		return err
	}
	r.sayNoShots(diagnostic)
	fmt.Fprintln(diagnostic, "e2e: each page has a red band at its top, a green one at its foot, an arrow up, and as many white squares as its number")
	if err := r.present(ctx, diagnostic, "photo", r.album(), []turn{{"", 1, 3}, {"next", 2, 3}, {"next", 3, 3}, {"prev", 2, 3}}); err != nil {
		return fmt.Errorf("the photos: %w", err)
	}
	if err := r.present(ctx, diagnostic, "pdf", r.document(), []turn{{"", 1, 2}, {"next", 2, 2}}); err != nil {
		return fmt.Errorf("the PDF: %w", err)
	}
	return nil
}

// turn is a word for present ("": its start), and the page it goes to.
type turn struct {
	word     string
	page, of int
}

func (r *runner) present(ctx context.Context, diagnostic io.Writer, name, source string, turns []turn) (err error) {
	var p *child
	seen := map[int]bool{}
	for _, t := range turns {
		from, says := time.Now(), fmt.Sprintf("Page %d/%d", t.page, t.of)
		if t.word == "" {
			p, err = r.foreground(ctx, 60*time.Second, says, "present", r.selection.TV.Name, source)
			if p != nil {
				defer func() { err = errors.Join(err, p.letGo()) }()
			}
		} else {
			var result Result
			if result, err = r.okWithin(ctx, 60*time.Second, "present", t.word); err == nil {
				err = expect(strings.TrimSpace(result.Out) == says, fmt.Sprintf("present %s said %q, not %q", t.word, strings.TrimSpace(result.Out), says))
			} else if ctx.Err() == nil {
				err = fmt.Errorf("%w%s", err, r.lastWords(p))
			}
		}
		if err != nil {
			return err
		}
		again := ""
		if seen[t.page] {
			again = " (shown before)"
		}
		shown := time.Now()
		fmt.Fprintf(diagnostic, "e2e: %s: %s%s after %.1f s\n", name, says, again, shown.Sub(from).Seconds())
		if !seen[t.page] {
			if err = r.keep(ctx, diagnostic, fmt.Sprintf("%s-%d", name, t.page), shown); err != nil {
				return err
			}
		}
		seen[t.page] = true
	}
	if err = r.Run(ctx, "present", "stop"); err != nil {
		return err
	}
	return r.ends(ctx, p, 30*time.Second, "after present stop")
}

// lastWords is what a command that has ended by itself said of why, as a page that the TV didn't take ends present.
func (r *runner) lastWords(p *child) string {
	select {
	case <-p.ended:
	case <-time.After(2 * time.Second):
		return ""
	}
	stderr, _ := p.stderr.text()
	return "; it had ended: " + r.diagnostic(Result{Out: p.output(), Err: stderr})
}

// drawAlbum draws an upright photo as a phone keeps it, lying on its side with a note in it (EXIF) of
// how to turn it; a wide one; and a PNG.
func drawAlbum(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	upright, wide, screen := drawPage(900, 1200, 1), drawPage(1800, 700, 2), drawPage(1280, 720, 3)
	var side, long, shot bytes.Buffer
	if err := errors.Join(jpeg.Encode(&side, onItsSide(upright), nil), jpeg.Encode(&long, wide, nil), png.Encode(&shot, screen)); err != nil {
		return err
	}
	for name, data := range map[string][]byte{"1-upright.jpg": turned(side.Bytes()), "2-wide.jpg": long.Bytes(), "3-screen.png": shot.Bytes()} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

var (
	red   = color.RGBA{200, 40, 40, 255}
	green = color.RGBA{40, 150, 70, 255}
	blue  = color.RGBA{40, 70, 130, 255}
	white = color.RGBA{255, 255, 255, 255}
)

// drawPage is a picture that shows whether it's upright, whole and the right one.
func drawPage(w, h, number int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fill := func(x0, y0, x1, y1 int, c color.Color) {
		draw.Draw(img, image.Rect(x0, y0, x1, y1), image.NewUniform(c), image.Point{}, draw.Src)
	}
	band, box := h/8, min(w, h)/12
	fill(0, 0, w, h, blue)
	fill(0, 0, w, band, red)
	fill(0, h-band, w, h, green)
	for y := range h / 3 { // the arrow's head, then its shaft
		half := y * min(w, h) / h / 2
		fill(w/2-half, band+box+y, w/2+half, band+box+y+1, white)
	}
	fill(w/2-box/2, band+box+h/3, w/2+box/2, h-band-3*box, white)
	for i := range number {
		x := w/2 + (2*i-number)*box
		fill(x+box/2, h-band-2*box, x+box/2+box, h-band-box, white)
	}
	return img
}

// onItsSide is a picture as a camera held upright keeps it: its top is at the left.
func onItsSide(img *image.RGBA) *image.RGBA {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	out := image.NewRGBA(image.Rect(0, 0, h, w))
	for y := range h {
		for x := range w {
			out.Set(y, w-1-x, img.At(x, y))
		}
	}
	return out
}

// turned is a JPEG with a note that it's to be turned right by a quarter: EXIF's orientation 6.
func turned(photo []byte) []byte {
	note := "\xff\xe1\x00\x22Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00"
	return slices.Concat(photo[:2], []byte(note), photo[2:])
}

// twoPages is a small PDF of an upright page and a wide one, drawn as the photos are.
func twoPages() []byte {
	var out bytes.Buffer
	var at []int
	object := func(text string) {
		at = append(at, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", len(at), text)
	}
	out.WriteString("%PDF-1.4\n")
	object("<< /Type /Catalog /Pages 2 0 R >>")
	object("<< /Type /Pages /Kids [3 0 R 5 0 R] /Count 2 >>")
	for i, size := range [][2]int{{595, 842}, {842, 595}} {
		w, h := size[0], size[1]
		draws := fmt.Sprintf("0.16 0.27 0.51 rg 0 0 %d %d re f 0.78 0.16 0.16 rg 0 %d %d 80 re f 0.16 0.59 0.27 rg 0 0 %d 80 re f 1 1 1 rg ", w, h, h-80, w, w)
		draws += fmt.Sprintf("%d %d m %d %d l %d %d l f %d %d 40 100 re f ", w/2, h-120, w/2-100, h-260, w/2+100, h-260, w/2-20, h-360)
		for n := range i + 1 {
			draws += fmt.Sprintf("%d 110 40 40 re f ", w/2+(2*n-i-1)*40+20)
		}
		object(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] /Resources << >> /Contents %d 0 R >>", w, h, len(at)+2))
		object(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(draws), draws))
	}
	table := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, offset := range at {
		fmt.Fprintf(&out, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, table)
	return out.Bytes()
}
