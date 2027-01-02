//go:build linux || darwin

package mcp

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// An LG's YouTube may ask who's watching before it plays a video (#152), and only the people there can choose an
// account. The agent is told so while there's still time to. Rimokon goes on trying meanwhile, also when the app
// is closed, and presses nothing.
func TestYouTubePlayNamesTheAccounts(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	sim := realLG(t, f, "living")
	c := f.launch(f.With("RIMOKON_TEST_NO_WOL=1",
		"RIMOKON_TEST_LOUNGE_URL="+lg.LoungeURL(sim.Host()), "RIMOKON_TEST_YOUTUBE_PACE=0.1"))
	state := func() (s lg.State) { sim.State(&s); return s }
	youtube := func() (l lg.LoungeState, keys []string) { return *state().Lounge, state().Keys }
	asked := func(tool string, args object) {
		t.Helper()
		sim.Set(object{"clear": true})
		sim.Set(object{"youtube_picker": []string{"RIGHT", "ENTER"}})
		said := c.ok(tool, args)
		for _, part := range []string{"asking who's watching", "choose an account there", "starts by itself"} {
			if !strings.Contains(said, part) {
				t.Errorf("the agent is told %q, without %q", said, part)
			}
		}
		if l, keys := youtube(); len(l.Picker) == 0 || len(keys) != 0 {
			t.Errorf("YouTube is %+v, and the TV got %q", l, keys)
		}
	}
	ended := func() int { // the commands that saw their video play
		log, _ := os.ReadFile(f.Path("state/rimokon/rimokon.log")) // not there before the first line
		return strings.Count(string(log), "youtube: exit 0 in ")
	}
	chosen := func(video string) {
		t.Helper()
		before := ended()
		sim.Set(object{"remote": []string{"RIGHT", "ENTER"}})
		f.Until("the command to end", func() bool { return ended() > before })
		if l, _ := youtube(); l.Video != video || len(l.Picker) != 0 {
			t.Errorf("YouTube is %+v", l)
		}
	}

	asked("youtube_play", object{"video": "dQw4w9WgXcQ"})
	c.ping() // what comes next isn't held up
	l, _ := youtube()
	f.Until("the app to be told again", func() bool { now, _ := youtube(); return len(now.Sent) > len(l.Sent) })
	chosen("dQw4w9WgXcQ")

	same(t, c.ok("youtube_play", object{"video": "C2Cq6MC0H5c"}), "done") // nobody is asked this time

	// In a scene too. Its next line comes once the video plays
	must(t, os.MkdirAll(f.Path("config/rimokon/scenes"), 0o700))
	f.File("config/rimokon/scenes/evening", "youtube dQw4w9WgXcQ\nvol 21\n", 0o600)
	asked("run_scene", object{"name": "evening"})
	if got := state().Volume; got == 21 {
		t.Error("the scene went on without its video")
	}
	chosen("dQw4w9WgXcQ")
	f.Until("the scene's next line", func() bool { return state().Volume == 21 })

	asked("youtube_play", object{"video": "aqz-KE-bpKQ"})
	began := time.Now()
	c.p.CloseInput()
	if r := c.p.Wait(); r.Code != 0 || time.Since(began) > 3*time.Second {
		t.Errorf("exit %d after %v", r.Code, time.Since(began))
	}
	chosen("aqz-KE-bpKQ")
}

// With an account in the TV's settings the agent has nobody to ask, and is told which was chosen.
func TestYouTubePlayChoosesTheAccount(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	sim := realLG(t, f, "living")
	f.ConfigTOML("default = 'living'\n[tv.living]\nkind = 'lg'\nhost = '" + sim.Host() + "'\nyoutube_account = 'guest'\n")
	sim.Set(object{"youtube_accounts": object{"accounts": 3}})
	c := f.launch(f.With("RIMOKON_TEST_NO_WOL=1",
		"RIMOKON_TEST_LOUNGE_URL="+lg.LoungeURL(sim.Host()), "RIMOKON_TEST_YOUTUBE_PACE=0.1"))
	same(t, c.ok("youtube_play", object{"video": "dQw4w9WgXcQ"}), `chose "Watch as guest" in YouTube on the TV`)
	var s lg.State
	if sim.State(&s); s.Accounts.Chosen != "guest" || s.Lounge.Video != "dQw4w9WgXcQ" {
		t.Errorf("%q is chosen, and YouTube is %+v", s.Accounts.Chosen, *s.Lounge)
	}
}
