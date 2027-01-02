//go:build linux || darwin

package caster

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
	"github.com/eyadsibai/rimokon/core/internal/sim/simtest"
)

// What a WAV stream's header says: a little more than is left, where that's known, as the TV stops there.
func TestHowMuchSoundAWAVStreamHolds(t *testing.T) {
	for _, c := range []struct{ length, at, want float64 }{
		{100, 0, 102}, {100, 40, 62}, {99.6, 0, 101}, {1.2, 0, 3},
		{100, 100, wavHolds}, {100, 300, wavHolds}, // that isn't its length
		{0, 0, wavHolds}, {0, 50, wavHolds}, {5 * 3600, 0, wavHolds}, {5 * 3600, 2 * 3600, wavHolds},
		{5 * 3600, 3 * 3600, 2*3600 + 2},
	} {
		convert := Target{WAV: true}.sound(c.length)
		if got := convert.holds(c.at); got != c.want {
			t.Errorf("%g s from %g on: it holds %g, not %g", c.length, c.at, got, c.want)
		}
		rate, lasts, ok := simkit.WAVLength(convert.wavFrom(c.at, nil).head)
		if want := time.Duration(c.want) * time.Second; !ok || rate != wavRate || lasts != want {
			t.Errorf("%g s from %g on: its header says %s at %d bytes a second", c.length, c.at, lasts, rate)
		}
	}
	if size := uint64(wavHolds) * wavRate; size >= 1<<31 {
		t.Errorf("%d bytes are more than the real LG takes a header for", size)
	}
}

// It has as much sound as its header says, or less, and says when there was more.
func TestAWAVStreamIsNoLongerThanItSays(t *testing.T) {
	defer func(was float64) { wavHolds = was }(wavHolds)
	wavHolds = 3
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	for _, c := range []struct {
		name   string
		length float64
		makes  int // bytes
		want   int
		cut    bool
	}{
		{"shorter", 0.5, wavRate / 2, 44 + wavRate/2, false},
		{"as long as it holds", 0, 3 * wavRate, 44 + 3*wavRate, false},
		{"longer", 0, 3*wavRate + 4, 44 + 3*wavRate, true},
		{"longer than it was said to be", 0.5, 3 * wavRate, 44 + 2*wavRate, true},
		{"no sound", 0, 0, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			script(t, bin, "ffmpeg", fmt.Sprintf("[ %[1]d = 0 ] || exec head -c %[1]d /dev/zero", c.makes)) // (a Mac's head takes no 0)
			var got bytes.Buffer
			_, err := Target{WAV: true}.sound(c.length, "a.opus").run(t.Context(), os.Environ(), &got, 0, func(string, string) {})
			if want := map[bool]error{true: errCut}[c.cut]; err != want {
				t.Errorf("it ended with %v, not %v", err, want)
			}
			if got.Len() != c.want {
				t.Errorf("it has %d bytes, not %d", got.Len(), c.want)
			}
		})
	}
}

// Real ffmpeg makes what the header says.
func TestAWAVStreamFromFFmpegIsWAV(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("no " + tool)
		}
	}
	song := filepath.Join(t.TempDir(), "a.ogg")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=d=3", "-c:a", "libvorbis", song).CombinedOutput(); err != nil {
		t.Skipf("this ffmpeg can't make the song: %v %s", err, out)
	}
	var made bytes.Buffer
	if _, err := (Target{WAV: true}).sound(3, song).run(t.Context(), os.Environ(), &made, 1, func(_, line string) { t.Log(line) }); err != nil {
		t.Fatal(err)
	}
	if got := float64(made.Len()-44) / wavRate; got < 1.9 || got > 2.1 {
		t.Errorf("2 s of sound are %g s", got)
	}
	out, err := os.Create(filepath.Join(t.TempDir(), "a.wav"))
	if err != nil {
		t.Fatal(err)
	}
	out.Write(made.Bytes())
	out.Close()
	said, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_name,sample_rate,channels", "-of", "csv=p=0", out.Name()).Output()
	if err != nil || strings.TrimSpace(string(said)) != "pcm_s16le,48000,2" {
		t.Errorf("ffprobe says %q, %v", said, err)
	}
}

// Sound that's longer than its stream goes on in another, from where that ended, and the queue then goes on:
// on one TV, and in a broadcast, whose TVs go on each by itself.
func TestSoundGoesOnInAnotherStream(t *testing.T) {
	const length = 5
	for _, group := range []bool{false, true} {
		t.Run(map[bool]string{false: "on one TV", true: "in a broadcast"}[group], func(t *testing.T) {
			simtest.Alone(t)
			defer func(was float64) { wavHolds = was }(wavHolds)
			wavHolds = 3
			sim, err := lg.Start(lg.Options{DLNA: true, Sound: &lg.Sound{Takes: 50 * time.Millisecond}})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { sim.Close() })
			k := newTable(t)
			bin := filepath.Join(k.dir, "bin")
			script(t, bin, "ffprobe", fmt.Sprintf(`echo '{"streams":[{"index":0,"codec_type":"audio","codec_name":"opus"}],"format":{"format_name":"ogg","duration":"%d"}}'`, length))
			script(t, bin, "ffmpeg", fmt.Sprintf(`at=0
while [ $# -gt 0 ]; do [ "$1" = -ss ] && at=${2%%.*}; shift; done
echo "$at" >>'%s/from'
exec head -c $(((%d - at) * %d)) /dev/zero`, k.dir, length, wavRate))
			k.finder.dlna = func(ctx context.Context, host string, port int) (screen, error) {
				p, err := dlna.FindPlayer(ctx, host, port)
				if err != nil {
					return nil, err
				}
				return &dlnaScreen{p: p}, nil
			}
			k.finder.stands = func(_ context.Context, host string) []string { return []string{host, "127.0.0.1"} }
			k.finder.kind = func(string) string { return "lg" }
			began := time.Now() // the caster's clock goes faster, as it wouldn't believe the first end for 8 s
			k.now = func() time.Time { return k.clock.Add(time.Since(began) * hurry) }
			k.server.now, k.nap = k.now, func(d time.Duration) { time.Sleep(d / hurry) }
			k.pace.look = time.Second / hurry
			to := jsonv.NewObject().Set("host", sim.Host()).Set("tv", "a")
			if group {
				to = jsonv.NewObject().Set("group", []any{jsonv.NewObject().Set("name", "a").Set("kind", "lg").Set("host", sim.Host()).Set("via", "dlna")})
			}
			k.do("play", to, k.film("a.opus"))
			for end := time.Now().Add(30 * time.Second); ; time.Sleep(time.Second / hurry) {
				for len(k.posted) > 0 {
					(<-k.posted)()
				}
				k.Poll()
				st := k.Status().State
				if state := text(st.Get("state")); state == "idle" {
					break
				} else if state == "error" || state == "stopped" || time.Now().After(end) {
					t.Fatalf("it's %s (%s)", state, text(st.Get("message")))
				}
			}
			from, _ := os.ReadFile(filepath.Join(k.dir, "from"))
			if got := strings.Fields(string(from)); !slices.Equal(got, []string{"0", "3"}) {
				t.Errorf("its conversions are from %q, not 0 and 3", got)
			}
			loads := slices.DeleteFunc(sim.State().DLNA.Actions, func(a string) bool { return a != "SetAVTransportURI" && a != "Play" })
			if got := strings.Join(loads, " "); got != "SetAVTransportURI Play SetAVTransportURI Play" {
				t.Errorf("the TV was sent %s", got)
			}
		})
	}
}
