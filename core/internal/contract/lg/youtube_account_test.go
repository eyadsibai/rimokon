//go:build linux || darwin

package lg

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	lgsim "github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// youtube_account in the TV's settings answers YouTube's question of who's watching (#152). The simulated LG has the
// question on its screen as a real one had it, and the keys work on it (sim/lg/accounts.go). No account was ever
// chosen on a real TV.

const chose2 = "chose account 2 in YouTube on the TV\n"

// whoSim is a TV that has shown a video, and asks who's watching now that it's over (a real one did that). question
// says what about it is other than three accounts. account is its youtube_account, "" for none.
func whoSim(t *testing.T, account string, question to) *home {
	t.Helper()
	h := newTV(t)
	if account != "" {
		h.tvs("living", tvSettings("living", "lg", h.host, "youtube_account = "+account))
	}
	h.lounged().Rimokon("youtube", otherVideo).Want(0, "", "") // (nobody is asked yet, and nothing said)
	h.wantNoKeys()
	if question["accounts"] == nil {
		question["accounts"] = 3
	}
	h.sim.Set(to{"youtube_accounts": question})
	return h
}

// wantChosen checks which account was chosen on the question, by which keys from Rimokon, and the video that
// plays now.
func (h *home) wantChosen(chosen, keys string) {
	h.t.Helper()
	s := h.state()
	if got := strings.Join(s.Keys, " "); s.Accounts.Chosen != chosen || got != keys {
		h.t.Errorf("%q is chosen with the keys %q, want %q with %q", s.Accounts.Chosen, got, chosen, keys)
	}
	h.wantPlaying(baseYTVideo, 0)
}

// wantLogged checks what the log has of youtube_account: the level and the words of one line, "" for none.
func (h *home) wantLogged(want string) {
	h.t.Helper()
	log, got := h.read("state/rimokon/rimokon.log"), ""
	for line := range strings.Lines(log) {
		if before, words, ours := strings.Cut(strings.TrimSuffix(line, "\n"), "lg: youtube_account: "); ours {
			got += strings.Fields(before)[2] + " " + words
		}
	}
	if got != want {
		h.t.Errorf("the log has %q, want %q:\n%s", got, want, log)
	}
}

func TestYouTubeAccount(t *testing.T) {
	for name, c := range map[string]struct {
		account      string
		question     to
		out          string
		chosen, keys string
	}{
		"the second":                {"2", to{}, chose2, "2", "RIGHT ENTER"},
		"the second, from the last": {"2", to{"kids": 2, "at": 3, "fades": 0.1}, chose2, "2", "LEFT LEFT LEFT RIGHT ENTER"},
		"a guest":                   {"'guest'", to{}, "chose \"Watch as guest\" in YouTube on the TV\n", "guest", "DOWN DOWN ENTER"},
	} {
		t.Run(name, func(t *testing.T) {
			h := whoSim(t, c.account, c.question)
			h.input("https://youtu.be/"+baseYTVideo+"\n").lounged().Rimokon("youtube", "--stdin").Want(0, c.out, "")
			h.wantChosen(c.chosen, c.keys)
			if sent := slices.DeleteFunc(h.inLounge().Sent, func(s lgsim.LoungeSent) bool { return s.Command != "setPlaylist" }); len(sent) != 2 {
				t.Errorf("the app was told %+v, want each video once", sent)
			}
			h.wantLogged("INFO " + strings.TrimSuffix(c.out, " in YouTube on the TV\n"))
		})
	}
}

// With any doubt nothing is pressed, and why is said with the hint, while the people there can still choose.
func TestYouTubeAccount_InDoubt(t *testing.T) {
	for name, c := range map[string]struct {
		account  string
		question to
		tv       to
		why      string
		keys     string
	}{
		"something plays": {"2", to{}, to{"youtube_plays": to{"videoId": otherVideo, "state": "1"}},
			"something plays on the TV already, so no account was chosen; ", ""},
		"YouTube doesn't say": {"'guest'", to{}, to{"youtube_plays": false},
			"the TV didn't say whether something plays, so no account was chosen; ", ""},
		"fewer accounts": {"5", to{"at": 3}, to{},
			"YouTube on the TV has only 3 accounts, and youtube_account is 5; ", "LEFT LEFT LEFT RIGHT RIGHT RIGHT"},
		"no screenshots": {"2", to{}, to{"errors": to{"ssap://tv/executeOneShot": "401 insufficient permissions"}},
			"the TV gives no screenshot, so Rimokon can't choose an account; ", ""},
		"the screen saver": {"2", to{"saver": true}, to{}, // their first key ends it
			"the TV's screen saver is on, so no account was chosen; ", ""},
		"no setting": {"", to{}, to{}, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			h := whoSim(t, c.account, c.question)
			h.sim.Set(c.tv)
			p := h.lounged().start("youtube", baseYTVideo)
			h.waits(p)
			h.sim.Set(to{"youtube_plays": nil, "remote": []string{"LEFT", "LEFT", "LEFT", "ENTER"}})
			p.Wait().Want(0, c.why+pickAccount, "")
			h.wantChosen("1", c.keys)
			if c.why != "" {
				c.why = "WARN " + strings.TrimSuffix(c.why, "; ")
			}
			h.wantLogged(c.why)
		})
	}
}

// YouTube that DIAL starts doesn't ask, and goes on with the account that was used last: nothing is pressed, whatever
// the setting says. Only the log's details tell of it.
func TestYouTubeAccount_NotAsked(t *testing.T) {
	h := newTV(t)
	h.tvs("living", tvSettings("living", "lg", h.host, "youtube_account = 3"))
	h.sim.Set(to{"youtube_accounts": to{"accounts": 3, "opened": true}})
	h.lounged().with("RIMOKON_DEBUG=1").Rimokon("youtube", baseYTVideo).Want(0, "", "")
	h.wantChosen("", "")
	h.baseWantDIALLog("POST")
	h.wantLogged("DEBUG YouTube on the TV doesn't ask who's watching, or not in the way that Rimokon knows")
}

// A TV that goes off while an account is being chosen isn't turned on again, and gets no other key.
func TestYouTubeAccount_TheTVGoesOff(t *testing.T) {
	h := whoSim(t, "3", to{"slow": 0.2})
	p := h.lounged().start("youtube", baseYTVideo)
	h.Until("the first key", func() bool { return len(h.state().Keys) != 0 || p.Ended() })
	h.sim.Set(to{"power": "off"})
	failed(t, p.Wait(), pickAccount, "the TV stopped answering before the video started; is it on?")
	if s := h.state(); s.Power != "off" || !slices.Equal(s.Keys, []string{"RIGHT"}) {
		t.Errorf("the TV is %q, and got %q", s.Power, s.Keys)
	}
}

// A screenshot that never comes doesn't hold up the end of a video that plays by then.
func TestYouTubeAccount_TheScreenshotHangs(t *testing.T) {
	h := whoSim(t, "", to{})
	var asked atomic.Bool
	hang := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		asked.Store(true)
		<-hang
	}))
	defer srv.Close()
	defer close(hang)
	h.sim.Set(to{"answers": to{"ssap://tv/executeOneShot": to{"imageUri": srv.URL + "/capture.jpg"}}})
	p := h.lounged().start("youtube", baseYTVideo)
	h.waits(p)
	h.Until("a screenshot to be fetched", func() bool { return asked.Load() || p.Ended() })
	began := time.Now()
	h.sim.Set(to{"remote": []string{"ENTER"}})
	p.Wait().Want(0, pickAccount, "")
	if took := time.Since(began); took > 3*time.Second {
		t.Errorf("it ended only after %v", took)
	}
}

// Two videos at once, from two programs: the last one plays, and the account is chosen once.
func TestYouTubeAccount_TwoVideos(t *testing.T) {
	h := whoSim(t, "3", to{"slow": 0.05})
	first := h.lounged().start("youtube", otherVideo)
	h.Until("the first key", func() bool { return len(h.state().Keys) != 0 || first.Ended() })
	second := h.lounged().Rimokon("youtube", baseYTVideo)
	if r := first.Wait(); r.Code != 0 && !strings.HasSuffix(r.Err, elseMeanwhile+"\n") {
		t.Errorf("the first: exit %d, %q, %q", r.Code, r.Out, r.Err)
	}
	if second.Code != 0 {
		t.Errorf("the second: exit %d, %q, %q", second.Code, second.Out, second.Err)
	}
	s := h.state()
	if oks := strings.Count(strings.Join(s.Keys, " "), "ENTER"); s.Accounts.Chosen != "3" || oks != 1 {
		t.Errorf("%q is chosen, with the keys %q", s.Accounts.Chosen, s.Keys)
	}
	h.wantPlaying(baseYTVideo, 0)
}

// A setting that can't be meant is said before anything is done on the TV.
func TestYouTubeAccount_NotOne(t *testing.T) {
	h := newTV(t)
	h.tvs("living", tvSettings("living", "lg", h.host, "youtube_account = 'Anna'"))
	r := h.lounged().Rimokon("youtube", baseYTVideo)
	if r.Code == 0 || !strings.Contains(r.Err, "youtube_account") || strings.Contains(r.Err, "Anna") {
		t.Errorf("exit %d, %q, %q", r.Code, r.Out, r.Err)
	}
	h.baseWantDIALLog()
}
