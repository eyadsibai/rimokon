//go:build linux || darwin

package still

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// A clip lasts as long as it's asked to, longer than a piece too, with silence. Its picture is as good in the first
// second as later, and FFmpeg read it once. Nothing else is left behind.
func TestClip(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		if os.Getenv("RIMOKON_CONTRACT_STRICT") != "" {
			t.Fatal("no ffmpeg (RIMOKON_CONTRACT_STRICT is set)")
		}
		t.Skip("no ffmpeg")
	}
	grain := image.NewGray(image.Rect(0, 0, 1280, 720)) // a detail in each pixel, as in a photo
	n := uint32(1)
	for i := range grain.Pix {
		n = n*1664525 + 1013904223
		grain.Pix[i] = uint8(96 + n>>26)
	}
	tools := t.TempDir()
	picture, err := os.Create(filepath.Join(tools, "picture.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(picture, grain); err != nil {
		t.Fatal(err)
	}
	picture.Close()
	// What each FFmpeg did goes to a file of its own, at level 40
	stub := filepath.Join(tools, "ffmpeg")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nFFREPORT="+textfmt.ShellQuote("file="+tools+"/report-")+"$$:level=40 exec "+textfmt.ShellQuote(ffmpeg)+` "$@"`+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, lasts := range []time.Duration{75 * time.Second, 11 * time.Minute} {
		t.Run(lasts.String(), func(t *testing.T) {
			dir := t.TempDir()
			if err := (Clip{FFmpeg: stub, Dir: dir, File: "a.mp4", Lasts: lasts, Input: []string{"-framerate", "2", "-i", picture.Name()}}).Make(t.Context()); err != nil {
				t.Fatal(err)
			}
			if left, _ := os.ReadDir(dir); len(left) != 1 || left[0].Name() != "a.mp4" {
				t.Errorf("it left %v", left)
			}
			clip := filepath.Join(dir, "a.mp4")
			said, err := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-show_entries", "stream=codec_name,duration", "-of", "csv=p=0", clip).Output()
			if err != nil {
				t.Fatal(err)
			}
			streams := strings.Fields(string(said))
			if len(streams) != 2 {
				t.Fatalf("its streams: %q", said)
			}
			for i, codec := range []string{"h264", "aac"} {
				name, duration, _ := strings.Cut(streams[i], ",")
				if seconds, _ := strconv.ParseFloat(duration, 64); name != codec || seconds < lasts.Seconds()-1 || seconds > lasts.Seconds()+1 {
					t.Errorf("stream %d is %s, not %s for %v", i, streams[i], codec, lasts)
				}
			}
			frame := func(second int) []byte {
				t.Helper()
				b, err := exec.CommandContext(t.Context(), ffmpeg, "-v", "error", "-ss", fmt.Sprint(second), "-i", clip, "-frames:v", "1",
					"-vf", "crop=320:180", "-pix_fmt", "gray", "-f", "rawvideo", "pipe:1").Output()
				if err != nil || len(b) != 320*180 {
					t.Fatalf("at %d s: %d bytes, %v", second, len(b), err)
				}
				return b
			}
			first := frame(0)
			for _, second := range []int{5, int(lasts.Seconds())/2 - 2, int(lasts.Seconds()) - 5} {
				off := 0
				for i, p := range frame(second) {
					off += max(int(p), int(first[i])) - min(int(p), int(first[i]))
				}
				if mean := float64(off) / float64(len(first)); mean > 0.1 {
					t.Errorf("the picture at %d s differs from the first by %.2f levels of 255", second, mean)
				}
			}
		})
	}
	reports, _ := filepath.Glob(filepath.Join(tools, "report-*"))
	encoded := 0
	for _, path := range reports {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if said := string(b); strings.Contains(said, " frames encoded") && !strings.Contains(said, "; 1 frames decoded") && !strings.Contains(said, "-stream_loop") {
			t.Errorf("the picture wasn't read once:\n%s", said)
		} else if strings.Contains(said, "; 1 frames decoded") {
			encoded++
		}
	}
	if encoded != 2 {
		t.Errorf("%d clips were encoded from one frame, not 2, in %d runs", encoded, len(reports))
	}
}
