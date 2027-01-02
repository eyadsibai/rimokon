//go:build linux || darwin

package caster

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

// buggy is the caster's screen on a DLNA TV, in whose next look Rimokon has a fault once there is a bug.
type buggy struct {
	*dlnaScreen
	bug *atomic.Bool
}

func (b *buggy) look() looked {
	if b.bug.Load() {
		panic("a bug")
	}
	return b.dlnaScreen.look()
}

// What a broadcast ends by itself on a DLNA TV is its own video, as on a Cast device: somebody else's that
// came since plays on (#824).
func TestABroadcastLeavesAnothersVideoOnADLNATVAlone(t *testing.T) {
	type stage struct {
		*wall
		tv      *renderer
		bug     atomic.Bool
		fetches func() // the TV asks for the video that it was given, and ffmpeg breaks off
	}
	failed := func(s *stage) {
		s.until("b to be given up", func() bool { return text(s.row("b").Get("state")) == "error" })
	}
	broken := "echo part; exit 1"
	for what, c := range map[string]struct {
		starting  bool // it hasn't played yet
		src       string
		converter string
		end       func(s *stage)
	}{
		"the service ends": {end: func(s *stage) { s.End() }},
		"a fault":          {end: func(s *stage) { s.bug.Store(true); failed(s) }},
		"it never starts":  {starting: true, end: func(s *stage) { s.pass(61 * time.Second); failed(s) }},
		"its link is refused": {starting: true, src: "old.mp4", converter: broken, end: func(s *stage) {
			s.server.mu.Lock()
			s.server.relays = append(s.server.relays, &relay{why: &Error{"The link isn't allowed", "a link isn't allowed"}})
			s.server.mu.Unlock()
			s.fetches()
			failed(s)
		}},
		"there's no sound": {starting: true, src: computerSound, converter: `case "$*" in *demuxer=pulse*) echo "Demuxer pulse" ;; *) exit 1 ;; esac`,
			end: func(s *stage) { s.fetches(); failed(s) }},
	} {
		if c.src == computerSound && runtime.GOOS == "darwin" {
			continue // refused on a Mac
		}
		on := func(t *testing.T) *stage {
			w, to := newWall(t, "a dlna", "b dlna")
			if c.converter != "" {
				script(t, filepath.Join(w.dir, "bin"), "ffmpeg", c.converter)
			}
			w.queuePlayer.crash = func(string, any, []byte) {}
			w.finder.stands = func(_ context.Context, host string) []string { return []string{host, "127.0.0.1"} }
			s := &stage{wall: w, tv: newRenderer(t, w.finder)}
			if what == "a fault" {
				real := w.finder.dlna
				w.finder.dlna = func(ctx context.Context, host string, port int) (screen, error) {
					found, err := real(ctx, host, port)
					if d, ok := found.(*dlnaScreen); ok {
						d.unlessOver = func(play, _ func()) { play() }
						return &buggy{d, &s.bug}, err
					}
					return found, err
				}
			}
			want := "playing"
			if c.starting {
				want = "starting"
				s.tv.sim.SaysLoading("TRANSITIONING")
			}
			src := w.film("a.mp4")
			switch c.src {
			case "":
			case computerSound:
				src = computerSound
				to.Set("audio", true)
			default:
				src = w.film(c.src)
			}
			w.do("play", to, src)
			w.until("b to be "+want, func() bool {
				return text(w.row("b").Get("state")) == want && s.tv.sim.State().State == "PLAYING" && text(w.row("a").Get("state")) == "playing"
			})
			ours := s.tv.sim.State().URI
			s.fetches = func() {
				resp, err := http.Get(ours)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				io.Copy(io.Discard, resp.Body)
			}
			return s
		}
		t.Run(what+"/nobody else", func(t *testing.T) {
			s := on(t)
			c.end(s)
			if st := s.tv.sim.State(); st.State != "STOPPED" {
				t.Errorf("ours stays on the TV: %s, %q", st.State, st.Actions)
			}
		})
		t.Run(what+"/theirs", func(t *testing.T) {
			s := on(t)
			s.tv.takes()
			c.end(s)
			s.End() // and every part of it has ended
			if st := s.tv.sim.State(); st.State != "PLAYING" || st.URI != theirVideo {
				t.Errorf("theirs was stopped: %s, %q", st.State, st.Actions)
			}
		})
	}
	// Somebody's own stop goes to whatever is on, as before
	w, to := newWall(t, "a dlna", "b dlna")
	r := newRenderer(t, w.finder)
	w.do("play", to, w.film("a.mp4"))
	w.until("b to play", func() bool { return text(w.row("b").Get("state")) == "playing" })
	r.takes()
	w.do("stop", nil)
	if st := r.sim.State(); st.State != "STOPPED" {
		t.Errorf("the stop didn't go out: %s", st.State)
	}
}
