//go:build linux || darwin

package lg

import (
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	lgsim "github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// What only these hold of rimokon tv ytsearch, tv youtube and tv close; last_youtube_test.go has the rest, as
// rimokon youtube and rimokon close.

const (
	baseYTVideo        = "jNQXAC9IVRw"
	baseWakeNotice     = "the TV is off: turning it on\n"
	baseDialCloseError = "rimokon: close failed: 403 access denied\n"
)

func baseSearchLaunch(query string) lgsim.Launch {
	return lgsim.Launch{
		ID:     baseYouTube,
		Params: map[string]any{"contentTarget": "https://www.youtube.com/tv?launch=search&q=" + query},
	}
}

func TestLGYouTubeSearch_StartsAndRepeats(t *testing.T) {
	h := newTV(t)
	h.yt().Rimokon("tv", "ytsearch", "--on-tv", "nature", "documentary").Want(0, searched, "")
	h.baseWantApp(baseYouTube)
	h.wantSearch("nature documentary")
	launch := baseSearchLaunch("nature%20documentary")
	h.baseWantLaunches(launch, launch)
}

func (h *home) baseWakeForYouTube(p *contract.Process) {
	h.t.Helper()
	h.Within(30*time.Second, "the TV's wake notice", func() bool {
		return strings.Contains(p.Out(), "\n") || p.Ended()
	})
	first, _, _ := strings.Cut(p.Out(), "\n")
	if first+"\n" != baseWakeNotice {
		h.t.Fatalf("first line before waking: %q, stderr %q", first, p.Err())
	}
	h.sim.Set(to{"power": "on"})
}

func (h *home) baseDIAL(method string) (int, string) {
	h.t.Helper()
	req, err := http.NewRequest(method, "http://"+net.JoinHostPort(h.host, "36866")+"/apps/YouTube", nil)
	if err != nil {
		h.t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		h.t.Fatal(err)
	}
	if resp.StatusCode >= 400 {
		h.t.Fatalf("DIAL %s: %s: %s", method, resp.Status, body)
	}
	return resp.StatusCode, string(body)
}

func (h *home) baseDIALPreviouslyOpenedOverSSAP() {
	h.t.Helper()
	h.Rimokon("tv", "app", "youtube").Want(0, "launched YouTube\n", "")
	h.Rimokon("tv", "app", "netflix").Want(0, "launched Netflix\n", "")
	_, xml := h.baseDIAL(http.MethodGet)
	for _, fragment := range []string{"<state>running</state>", "<additionalData></additionalData>"} {
		if !strings.Contains(xml, fragment) {
			h.t.Errorf("DIAL XML %q lacks %q", xml, fragment)
		}
	}
}

// Playing next contacts YouTube's lounge service. The sealed test stops at DIAL's screen ID.
func (h *home) baseStopAfterDIALScreen(p *contract.Process) *contract.Result {
	h.t.Helper()
	h.Within(40*time.Second, "a screen id from DIAL", func() bool {
		return h.state().DIAL.Screen != "" || p.Ended()
	})
	ended := p.Ended()
	if !ended {
		p.CtrlC()
	}
	r := p.Wait()
	if ended {
		h.t.Fatalf("rimokon tv youtube ended before the test stopped it: exit %d, stdout %q, stderr %q", r.Code, r.Out, r.Err)
	}
	return r
}

func (h *home) baseWantDIALLog(want ...string) {
	h.t.Helper()
	if got := h.state().DIAL.Log; !slices.Equal(got, want) {
		h.t.Errorf("DIAL log %v, want %v", got, want)
	}
}

func (h *home) baseWantYouTubeRunning(want bool) {
	h.t.Helper()
	if got := slices.Contains(h.state().Running, baseYouTube); got != want {
		h.t.Errorf("YouTube running: %v, want %v", got, want)
	}
}

func TestLGDIAL_CloseInTheBackground(t *testing.T) {
	h := newTV(t)
	h.baseDIAL(http.MethodPost)
	h.Rimokon("tv", "app", "netflix").Want(0, "launched Netflix\n", "")
	h.Rimokon("tv", "close", "youtube").Want(0, "closed YouTube\n", "")
	h.baseWantApp("netflix")
	h.baseWantDIALLog("POST", "DELETE")
}

// YouTube quit between the last running-state poll and DELETE. The 404 on
// that stop is equivalent to a successful stop, and a fresh POST is needed.
func TestLGDIAL_RelaunchesAfterStopRace(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"dial_reattach": false, "dial_stop_race": true})
	h.baseDIALPreviouslyOpenedOverSSAP()
	h.baseStopAfterDIALScreen(h.with(noWOL).start("tv", "youtube", baseYTVideo))
	h.baseWantApp(baseYouTube)
	h.baseWantDIALLog("POST", "DELETE", "POST")
	h.baseWantYouTubeRunning(true)
}

// The pairing key wasn't used for more than a week, so only DIAL can say that the TV's on. It fails twice first.
func TestLGDIAL_DIALFailureDoesNotWakeATVThatsOn(t *testing.T) {
	h := newTV(t)
	h.withMAC()
	old := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(h.Path(key), old, old); err != nil {
		t.Fatal(err)
	}
	h.sim.Set(to{"dial_errors": 2})
	r := h.baseStopAfterDIALScreen(h.with(noWOL).start("tv", "youtube", baseYTVideo))
	if strings.Contains(r.Out, "the TV is off") {
		t.Errorf("TV that's on reported off: stdout %q", r.Out)
	}
	h.baseWantDIALLog("POST")
}
