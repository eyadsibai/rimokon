//go:build linux || darwin

package mcp

import (
	"path/filepath"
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
	youtube := func() (l lg.LoungeState, keys []string) {
		var s lg.State
		sim.State(&s)
		return *s.Lounge, s.Keys
	}
	asked := func(video string) {
		t.Helper()
		sim.Set(object{"clear": true})
		sim.Set(object{"youtube_picker": []string{"RIGHT", "ENTER"}})
		said := c.ok("youtube_play", object{"video": video})
		for _, part := range []string{"asking who's watching", "choose an account there", "starts by itself"} {
			if !strings.Contains(said, part) {
				t.Errorf("the agent is told %q, without %q", said, part)
			}
		}
		if l, keys := youtube(); len(l.Picker) == 0 || len(keys) != 0 {
			t.Errorf("YouTube is %+v, and the TV got %q", l, keys)
		}
	}
	chosen := func(video string) {
		t.Helper()
		sim.Set(object{"remote": []string{"RIGHT", "ENTER"}})
		f.Until("the command to end", func() bool {
			found, err := filepath.Glob(f.Path("run/rimokon-lg/youtube-*"))
			must(t, err)
			return len(found) == 0
		})
		if l, _ := youtube(); l.Video != video || len(l.Picker) != 0 {
			t.Errorf("YouTube is %+v", l)
		}
	}

	asked("dQw4w9WgXcQ")
	c.ping() // what comes next isn't held up
	l, _ := youtube()
	f.Until("the app to be told again", func() bool { now, _ := youtube(); return len(now.Sent) > len(l.Sent) })
	chosen("dQw4w9WgXcQ")

	same(t, c.ok("youtube_play", object{"video": "C2Cq6MC0H5c"}), "done") // nobody is asked this time

	asked("aqz-KE-bpKQ")
	began := time.Now()
	c.p.CloseInput()
	if r := c.p.Wait(); r.Code != 0 || time.Since(began) > 3*time.Second {
		t.Errorf("exit %d after %v", r.Code, time.Since(began))
	}
	chosen("aqz-KE-bpKQ")
}
