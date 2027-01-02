package image

import (
	"bytes"
	"image"
	"math"
	"testing"
)

// Every colour that a JPEG can have, worked out one at a time, for some levels of brightness.
func TestAJPEGsColours(t *testing.T) {
	near := func(millionths int) byte { return byte(min(max(math.Floor(float64(millionths+500_000)/1e6), 0), 255)) }
	m := image.NewYCbCr(image.Rect(0, 0, 256, 256), image.YCbCrSubsampleRatio444)
	got, want := make([]byte, 256*256*3), make([]byte, 256*256*3)
	for _, level := range []byte{0, 1, 16, 77, 128, 200, 235, 254, 255} {
		for i := range 256 * 256 {
			m.Y[i], m.Cb[i], m.Cr[i] = level, byte(i), byte(i>>8)
			y, cb, cr := 1_000_000*int(level), i&255-128, i>>8-128
			want[3*i], want[3*i+1], want[3*i+2] = near(y+1_402_000*cr), near(y-344_136*cb-714_136*cr), near(y+1_772_000*cb)
		}
		jpegRGB(m, got)
		if !bytes.Equal(got, want) {
			for i := range got {
				if got[i] != want[i] {
					t.Fatalf("level %d, Cb %d, Cr %d, part %d: %d, want %d", level, i/3%256, i/3/256, i%3, got[i], want[i])
				}
			}
		}
	}
}

// Pixels that share a colour value, in each way that Go reads, in a picture whose sides aren't even.
func TestAJPEGsSharedColours(t *testing.T) {
	for _, ratio := range []image.YCbCrSubsampleRatio{image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio422, image.YCbCrSubsampleRatio420,
		image.YCbCrSubsampleRatio440, image.YCbCrSubsampleRatio411, image.YCbCrSubsampleRatio410} {
		whole := image.NewYCbCr(image.Rect(0, 0, 24, 16), ratio)
		for i := range whole.Y {
			whole.Y[i] = byte(i * 7)
		}
		for i := range whole.Cb {
			whole.Cb[i], whole.Cr[i] = byte(i*11), byte(i*29)
		}
		m := whole.SubImage(image.Rect(0, 0, 19, 13)).(*image.YCbCr) // as Go cuts a picture to its size
		got := make([]byte, 19*13*3)
		jpegRGB(m, got)
		one := image.NewYCbCr(image.Rect(0, 0, 1, 1), image.YCbCrSubsampleRatio444)
		for y := range 13 {
			for x := range 19 {
				c, want := m.YCbCrAt(x, y), make([]byte, 3)
				one.Y[0], one.Cb[0], one.Cr[0] = c.Y, c.Cb, c.Cr
				jpegRGB(one, want)
				if at := got[(y*19+x)*3:][:3]; !bytes.Equal(at, want) {
					t.Fatalf("%v at %d, %d: %v, want %v", ratio, x, y, at, want)
				}
			}
		}
	}
}

func BenchmarkJPEG(b *testing.B) {
	m := image.NewYCbCr(image.Rect(0, 0, 1920, 1080), image.YCbCrSubsampleRatio420)
	rgb := make([]byte, 1920*1080*3)
	for b.Loop() {
		jpegRGB(m, rgb)
	}
}
