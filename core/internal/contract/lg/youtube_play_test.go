//go:build linux || darwin

package lg

import (
	"fmt"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	lgsim "github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// rimokon youtube to its end: the simulated TV has YouTube's lounge too (sim/lg/lounge.go), and may ask
// who's watching first.

const (
	otherVideo    = "dQw4w9WgXcQ"
	pickAccount   = "waiting for the TV's YouTube app; if it asks who's watching, pick an account\n"
	notStarted    = "the TV's YouTube app didn't start the video; if it asks who's watching, pick an account and try again"
	elseMeanwhile = "YouTube on the TV was asked for something else meanwhile"
)

// lounged is the home with the TV's own lounge, and a tenth of the waits for YouTube: what it says once it takes
// a while comes after a second, and it gives up after nine.
func (h *home) lounged(env ...string) *home {
	return h.with(append([]string{noWOL, "RIMOKON_TEST_LOUNGE_URL=" + lgsim.LoungeURL(h.host), "RIMOKON_TEST_YOUTUBE_PACE=0.1"}, env...)...)
}

// inLounge is what the app's remotes did, and what it plays.
func (h *home) inLounge() lgsim.LoungeState {
	h.t.Helper()
	if l := h.state().Lounge; l != nil {
		return *l
	}
	return lgsim.LoungeState{}
}

// wantPlaying checks the video that YouTube plays, and where from.
func (h *home) wantPlaying(video string, start int) {
	h.t.Helper()
	if l := h.inLounge(); l.Video != video || l.Start != start || len(l.Picker) != 0 {
		h.t.Errorf("YouTube plays %q from %d, asking %q; want %q from %d", l.Video, l.Start, l.Picker, video, start)
	}
}

// wantNoKeys checks that no program pressed a key on the TV: an account is for the people there to choose.
func (h *home) wantNoKeys() {
	h.t.Helper()
	if keys := h.state().Keys; len(keys) != 0 {
		h.t.Errorf("pressed %q", keys)
	}
}

// failed checks a run that failed: what it printed, and why, whatever name the program gives itself.
func failed(t *testing.T, r *contract.Result, out, why string) {
	t.Helper()
	if _, said, _ := strings.Cut(r.Err, ": "); r.Code != 1 || r.Out != out || said != why+"\n" {
		t.Errorf("exit %d, stdout %q, stderr %q; want exit 1, stdout %q, and %q", r.Code, r.Out, r.Err, out, why)
	}
}

// waits waits until a run has said that it waits for an account.
func (h *home) waits(p *contract.Process) {
	h.t.Helper()
	h.Until("the hint about the accounts", func() bool { return strings.Contains(p.Out(), pickAccount) || p.Ended() })
	if p.Ended() {
		r := p.Wait()
		h.t.Fatalf("ended instead: exit %d, stdout %q, stderr %q", r.Code, r.Out, r.Err)
	}
}

func TestYouTubePlay(t *testing.T) {
	h := newTV(t)
	h.lounged().Rimokon("youtube", "https://youtu.be/"+baseYTVideo+"?t=42").Want(0, "", "")
	h.wantPlaying(baseYTVideo, 42)
	h.baseWantApp(baseYouTube)
	h.wantNoKeys()
	// Another one, in the app that runs
	h.input("https://www.youtube.com/watch?v="+otherVideo+"\n").lounged().Rimokon("youtube", "--stdin").Want(0, "", "")
	h.wantPlaying(otherVideo, 0)
	h.baseWantDIALLog("POST")
}

// On a real LG, YouTube sometimes asks who's watching first (#152). It plays the video behind that, and doesn't
// say so. Rimokon says what it waits for, presses nothing, and ends once an account is chosen, however that is.
func TestYouTubePlay_AsksWhosWatching(t *testing.T) {
	for name, choose := range map[string]func(*home){
		"with the TV's remote": func(h *home) { h.sim.Set(to{"remote": []string{"RIGHT", "ENTER"}}) },
		"with rimokon key":     func(h *home) { h.Rimokon("key", "right", "enter").Want(0, "", "") },
		"another way":          func(h *home) { h.sim.Set(to{"youtube_picker": []string{}}) },
	} {
		t.Run(name, func(t *testing.T) {
			h := newTV(t)
			h.sim.Set(to{"youtube_picker": []string{"RIGHT", "ENTER"}})
			p := h.lounged().start("youtube", baseYTVideo)
			h.waits(p)
			h.wantNoKeys()
			if l := h.inLounge(); l.Video != baseYTVideo || len(l.Picker) != 2 {
				t.Errorf("the lounge is %+v, want the video behind the accounts", l)
			}
			choose(h)
			p.Wait().Want(0, pickAccount, "")
			h.wantPlaying(baseYTVideo, 0)
			if l := h.inLounge(); l.Links != 1 {
				t.Errorf("%d links to the app, and a notice on the TV for each: want 1", l.Links)
			}
		})
	}
}

func TestYouTubePlay_NoAccountChosen(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"youtube_picker": []string{"RIGHT", "ENTER"}})
	failed(t, h.lounged().Rimokon("youtube", baseYTVideo), pickAccount, notStarted)
	h.wantNoKeys()
}

// What goes away while it waits is said, and not put back: a viewer who closed YouTube, or went to another
// app, doesn't want it again.
func TestYouTubePlay_TheTVGoes(t *testing.T) {
	for name, c := range map[string]struct {
		do   func(*home)
		why  string
		app  string   // on the screen in the end
		dial []string // what DIAL was asked, and nothing since
	}{
		"off": {func(h *home) { h.sim.Set(to{"power": "off"}) },
			"the TV stopped answering before the video started; is it on?", "", []string{"POST"}},
		"YouTube closed": {func(h *home) { h.Rimokon("close", "youtube").Want(0, "closed YouTube\nback to Live TV\n", "") },
			"YouTube was closed on the TV before the video started", liveTV, []string{"POST", "DELETE"}},
		"another app": {func(h *home) { h.Rimokon("app", "netflix").Want(0, "launched Netflix\n", "") },
			"you left YouTube on the TV, so the video wasn't sent again", "netflix", []string{"POST"}},
	} {
		t.Run(name, func(t *testing.T) {
			h := newTV(t)
			h.sim.Set(to{"youtube_picker": []string{"RIGHT", "ENTER"}})
			p := h.lounged().start("youtube", baseYTVideo)
			h.waits(p)
			c.do(h)
			began := time.Now()
			failed(t, p.Wait(), pickAccount, c.why)
			if took := time.Since(began); took > 7*time.Second { // it gives up after nine
				t.Errorf("it took %v to see it", took)
			}
			if c.app != "" {
				h.baseWantApp(c.app)
			}
			h.baseWantDIALLog(c.dial...)
		})
	}
}

// YouTube that can't be reached is no account that wasn't chosen.
func TestYouTubePlay_NoYouTube(t *testing.T) {
	t.Run("from this computer", func(t *testing.T) {
		h := newTV(t)
		r := h.lounged("RIMOKON_TEST_LOUNGE_URL=http://"+h.host+":9/lounge").Rimokon("youtube", baseYTVideo)
		failed(t, r, "", fmt.Sprintf(
			"can't reach YouTube to tell the TV what to play (<urlopen error [Errno %d] Connection refused>); is this computer online?", int(syscall.ECONNREFUSED)))
	})
	t.Run("from the TV", func(t *testing.T) {
		h := newTV(t)
		h.sim.Set(to{"youtube_online": false})
		failed(t, h.lounged().Rimokon("youtube", baseYTVideo), "", "YouTube doesn't find the TV's app; is the TV online?")
	})
	t.Run("for a while", func(t *testing.T) {
		h := newTV(t)
		h.sim.Set(to{"youtube_online": false})
		p := h.lounged().start("youtube", baseYTVideo)
		h.Until("YouTube on the TV", func() bool { return h.state().App == baseYouTube || p.Ended() })
		h.sim.Set(to{"youtube_online": true})
		p.Wait().Want(0, "", "")
		h.wantPlaying(baseYTVideo, 0)
	})
}

// The video that was asked for last is the one that the TV gets, whichever account is chosen and when. The
// command for the one before ends, and says why.
func TestYouTubePlay_AnotherVideoMeanwhile(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"youtube_picker": []string{"RIGHT", "ENTER"}})
	first := h.lounged().start("youtube", baseYTVideo)
	h.waits(first)
	second := h.lounged().start("youtube", otherVideo)
	failed(t, first.Wait(), pickAccount, elseMeanwhile)
	h.waits(second)
	h.sim.Set(to{"remote": []string{"RIGHT", "ENTER"}})
	second.Wait().Want(0, pickAccount, "")
	h.wantPlaying(otherVideo, 0)
	h.wantNoKeys()
}

// Nor does it come back over a video that played at once, whose own command has ended by then.
func TestYouTubePlay_AnotherVideoPlaysMeanwhile(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"youtube_picker": []string{"RIGHT", "ENTER"}})
	first := h.lounged().start("youtube", baseYTVideo)
	h.waits(first)
	second := h.lounged().start("youtube", otherVideo)
	h.Until("the second video in the app", func() bool { return h.inLounge().Video == otherVideo })
	h.sim.Set(to{"remote": []string{"RIGHT", "ENTER"}})
	if r := second.Wait(); r.Code != 0 {
		t.Errorf("the second: exit %d, stderr %q", r.Code, r.Err)
	}
	failed(t, first.Wait(), pickAccount, elseMeanwhile)
	h.wantPlaying(otherVideo, 0)
}

// A search on the TV takes its place as well: the video mustn't start over the results.
func TestYouTubePlay_ASearchMeanwhile(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"youtube_picker": []string{"RIGHT", "ENTER"}})
	video := h.lounged().start("youtube", baseYTVideo)
	h.waits(video)
	h.Rimokon("youtube", "search", "--on-tv", "rain").Want(0, searched, "")
	told := len(h.inLounge().Sent)
	failed(t, video.Wait(), pickAccount, elseMeanwhile)
	h.wantSearch("rain")
	if sent := h.inLounge().Sent; len(sent) != told {
		t.Errorf("after the search the app was told %+v", sent[told:])
	}
}

// With its link to the app gone meanwhile, the video looks for that before it tells a new one.
func TestYouTubePlay_ASearchWhileItLinksAgain(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"youtube_picker": []string{"RIGHT", "ENTER"}})
	video := h.lounged().start("youtube", baseYTVideo)
	h.waits(video)
	h.sim.Set(to{"youtube_online": false})
	told := len(h.inLounge().Sent)
	h.Rimokon("youtube", "search", "--on-tv", "rain").Want(0, searched, "")
	h.sim.Set(to{"youtube_online": true})
	failed(t, video.Wait(), pickAccount, elseMeanwhile)
	if sent := h.inLounge().Sent; len(sent) != told {
		t.Errorf("after the search the app was told %+v", sent[told:])
	}
}
