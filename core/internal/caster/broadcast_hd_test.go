package caster

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const inHDNow = "Converting it to 1080p for this Cast device…"

// converted is what ffmpeg was told for what's at this address, once it has been fetched.
func (w *wall) converted(url string) string {
	w.t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		w.t.Fatal(err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	ran, err := os.ReadFile(filepath.Join(w.dir, "ffmpeg.ran"))
	if err != nil {
		w.t.Fatal(err)
	}
	return string(ran)
}

// In a broadcast too a Cast device that refuses a video above 1080p, or takes it and can't play it, is given it in 1080p.
// The TVs that play it as it is keep that.
func TestACastDeviceInABroadcastThatDoesntPlay4K(t *testing.T) {
	for _, refused := range []bool{true, false} {
		t.Run(fmt.Sprintf("refused %t", refused), func(t *testing.T) {
			w, to := newWall(t, "old dlna", "cc chromecast cast", "ultra chromecast cast")
			w.finder.stands = func(context.Context, string) []string { return []string{"127.0.0.1"} }
			cc := w.tvs["cc"]
			if cc.stays = !refused; refused {
				cc.refuses = errors.New("LOAD_FAILED")
			}
			w.do("play", to, w.film("tall.mp4"))
			if !refused {
				w.states("old playing", "cc starting", "ultra playing")
				w.put(func() { cc.say, cc.stays = looked{state: "STOPPED", why: "ERROR"}, false })
			}
			w.states("old playing", "cc playing", "ultra playing")
			w.told("old", "load")
			w.told("cc", "load", "load")
			w.told("ultra", "load")
			for _, name := range []string{"old", "ultra"} {
				if h := w.last(name); !strings.Contains(h.url, "/file/") {
					t.Errorf("%s was given %s", name, h.url)
				}
			}
			h := w.last("cc")
			if !strings.Contains(h.url, "/stream/") || h.mime != "video/mp4" {
				t.Fatalf("cc was given %+v", h)
			}
			if ran := w.converted(h.url); !strings.Contains(ran, "1080") || strings.Count(ran, "\n") != 1 {
				t.Errorf("ffmpeg was told %q", ran)
			}
			w.pass(graceLoad + time.Second)

			// It's taken along like a TV with any other conversion
			w.do("seek", nil, "100")
			w.told("old", "seek 100")
			w.told("cc", "load")
			w.told("ultra", "seek 100")
			if to := w.last("cc").url; !strings.Contains(to, "?t=100&") {
				t.Error("cc was taken to", to)
			}
			w.states("cc playing")
			w.do("pause", nil)
			w.states("old paused", "cc paused", "ultra paused")
			w.do("stop", nil)
			w.told("cc", "pause", "stop")
		})
	}
}

// It's made once, however many need it, and tried once: a device that doesn't play that either has failed, and so has one
// that refuses a video that's no taller.
func TestCastDevicesThatRefuseIn1080pToo(t *testing.T) {
	w, to := newWall(t, "one chromecast cast", "two chromecast cast", "never chromecast cast", "old dlna")
	w.finder.stands = func(context.Context, string) []string { return []string{"127.0.0.1"} }
	no := errors.New("LOAD_FAILED")
	w.tvs["one"].refuses, w.tvs["two"].refuses, w.tvs["never"].refuse = no, no, no
	w.do("play", to, w.film("tall.mp4"))
	w.states("one playing", "two playing", "never error", "old playing")
	if a, b := w.last("one").url, w.last("two").url; a != b || !strings.Contains(a, "/stream/") {
		t.Errorf("they were given %s and %s", a, b)
	}
	w.told("never", "load", "load")
	if said := text(w.row("never").Get("message")); said != "The Cast device refused the video: LOAD_FAILED" {
		t.Error(said)
	}
	w.do("stop", nil)

	w.do("play", to, w.film("a.mp4"))
	w.states("one playing", "two playing", "never error", "old playing")
	w.told("never", "load")
}

// While it's got ready the device says so. What somebody has started on it meanwhile isn't replaced: this load wasn't asked for.
func TestABroadcastIn1080pLeavesAnothersCastAlone(t *testing.T) {
	w, to := newWall(t, "a chromecast cast", "b dlna")
	r := newReceiver(t, w.finder)
	made := w.finder.cast
	w.finder.cast = func(ctx context.Context, host string) (screen, string, error) {
		s, model, err := made(ctx, host)
		if err == nil {
			r.on.mu, r.on.says = &w.mu, &looked{state: "TRANSITIONING"}
		}
		return s, model, err
	}
	w.do("play", to, w.film("tall.mp4"))
	w.states("a starting", "b playing")
	r.set(map[string]any{"playing": map[string]any{"url": theirVideo}})
	script(t, filepath.Join(w.dir, "bin"), "ffprobe", `while [ ! -e '`+w.dir+`/go' ]; do sleep 0.01; done`+"\n"+probed)
	w.put(func() { r.on.says = &looked{state: "STOPPED", why: "ERROR"} })
	w.until("it to be converted", func() bool { return text(w.row("a").Get("message")) == inHDNow })
	w.states("a connecting", "b playing")
	if err := os.WriteFile(filepath.Join(w.dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w.states("a stopped", "b playing")
	if said := text(w.row("a").Get("message")); said != elsewhere {
		t.Errorf("it says %q", said)
	}
	r.theirs("the video in 1080p")
}
