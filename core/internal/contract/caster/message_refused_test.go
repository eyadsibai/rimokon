//go:build linux || darwin

package caster

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// youtubeIn has the YouTube app of a simulated Cast device play what YouTube's lounge is told to, and the
// caster take this for the lounge.
func (f *fixture) youtubeIn(device *contract.Sim) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		switch video := r.PostForm.Get("req0_videoId"); {
		case strings.HasSuffix(r.URL.Path, "/get_lounge_token_batch"):
			io.WriteString(w, `{"screens": [{"loungeToken": "token"}]}`)
		case video != "":
			device.Set(object{"playing": object{"url": video, "in_app": true}})
		default:
			io.WriteString(w, "40\n[[0,[\"c\",\"SID1\",\"\",8]],\n[1,[\"S\",\"GS1\"]]]\n")
		}
	}))
	f.t.Cleanup(srv.Close)
	f.Home = f.Home.With("RIMOKON_TEST_LOUNGE_URL="+srv.URL, "NO_PROXY=127.0.0.1,"+device.Host(), "no_proxy=127.0.0.1,"+device.Host())
}

// A live stream can't be paused, and a Cast device's YouTube app can't be brought back at its place. So the
// message says that and how to end them, rather than to wait or to use --over, and both play on.
func TestMessageOverWhatCantBePaused(t *testing.T) {
	refused := func(f *fixture, what string, on func() []any) {
		f.t.Helper()
		before := on()
		for _, args := range [][]string{{"message", "--over", "Dinner"}, {"message", "Dinner"}} {
			f.Rimokon(args...).Want(1, "", "rimokon: what's playing is "+what+" and can't be paused for a message. To end it: rimokon cast stop\n")
		}
		equal(f.t, on(), before)
		equal(f.t, f.status()["state"], "playing")
	}
	t.Run("a live stream", func(t *testing.T) {
		atOnce(t)
		f := newMediaLinks(t)
		f.oneLink("/media.mp4", object{"is_live": true, "duration": nil})
		equal(t, f.status()["live"], true)
		refused(f.fixture, "live", func() []any {
			st := f.tv.State()
			return []any{st.URI, st.State, f.actions()}
		})
	})
	t.Run("a Cast device's YouTube app", func(t *testing.T) {
		atOnce(t)
		f, device := newCastFixture(t)
		f.youtubeIn(device)
		f.ok("play", youtubeLink)
		f.until(object{"state": "playing", "mode": "app"})
		refused(f, "in the TV's own YouTube app", func() []any {
			st := deviceState(device)
			return []any{st["app_name"], obj(st["media"])["content"], obj(st["media"])["state"], mediaMessageTypes(device)}
		})
	})
}

// A film that's still being got ready, or that the TV is still loading, has no place yet to go on from: it's
// worth waiting for, and starts as if nobody had asked.
func TestMessageOverAFilmThatsStillStarting(t *testing.T) {
	for _, tc := range []struct {
		state      string
		holds, end func(f *fixture)
	}{
		{"preparing", func(f *fixture) { f.setPlan(object{"hold": []string{"ffprobe"}}) },
			func(f *fixture) { f.File("tools/go-ffprobe", "", 0o600) }},
		{"starting", func(f *fixture) { f.tv.SaysLoading("TRANSITIONING") }, func(f *fixture) { f.tv.SaysLoading("") }},
	} {
		t.Run(tc.state, func(t *testing.T) {
			atOnce(t)
			f := newFixture(t)
			tc.holds(f)
			film := f.video("film.mp4", nil, nil)
			f.ok("play", film)
			if tc.state == "preparing" {
				f.Until("the film being looked at", func() bool { _, err := os.Stat(f.Path("tools/held-ffprobe")); return err == nil })
			}
			f.until(object{"state": tc.state})
			f.Rimokon("message", "--over", "Dinner").Want(1, "", "rimokon: wait for a film that can be resumed before using --over\n")
			equal(t, f.status()["state"], tc.state)
			tc.end(f)
			f.until(object{"state": "playing", "src": film})
			equal(t, f.actions(), []string{"Stop", "SetAVTransportURI", "Play"})
		})
	}
}

// A film that waits, as one does after somebody has sent another video over the message, has nothing on the TV that
// a message could interrupt: that's shown as on any TV, the app from before comes back, and the film waits on.
func TestMessageWhileAFilmWaits(t *testing.T) {
	const before = "youtube.leanback.v4"
	tv := filmOn(t, "lg")
	p := tv.showMessage()
	tv.theirs()
	tv.Rimokon("message", "--clear").Want(0, "", "")
	p.Wait()
	waits := object{"state": "paused", "waiting": true, "src": tv.film}
	at := tv.until(waits)["position"]
	must(t, tv.sim.Set(object{"app": before}))
	p = tv.Start("message", "--for", "1m", "Dinner")
	tv.Within(25*time.Second, "the message", func() bool { return p.Ended() || strings.Contains(p.Out(), "Showing message") })
	if p.Ended() {
		t.Fatalf("%+v", p.Wait())
	}
	tv.Rimokon("message", "--clear").Want(0, "", "")
	if r := p.Wait(); r.Code != 0 || r.Err != "" {
		t.Errorf("%+v", r)
	}
	if opened := tv.sim.State().Launches; len(opened) != 1 || opened[0].ID != before {
		t.Errorf("the app from before wasn't opened again: %v", opened)
	}
	equal(t, tv.until(waits)["position"], at)
	tv.ok("resume")
	tv.goesOn()
}
