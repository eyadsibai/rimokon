//go:build linux || darwin

package web

import (
	"os"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/ownfile"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// An LG's YouTube may ask who's watching before it plays a video (#152). Every phone's page then says what
// the video waits for, its keys go on working, as an account may be chosen with them, and the phone that sent
// it hears that it plays.
func TestAVideoThatWaitsForAnAccount(t *testing.T) {
	w := newRemote(t)
	sim := contract.NewSim(t, func() (contract.Simulator, error) {
		return lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...)})
	})
	w.ConfigTOML("default='living'\n[tv.living]\nkind='lg'\nhost='" + sim.Host() + "'\n")
	equals(t, w.Rimokon("vol").Code, 0)                                    // a person pairs it: the page doesn't
	w.Home = w.Without(ownfile.OnPathVariable).With("RIMOKON_DLNA_PORT=0") // the real caster
	t.Cleanup(func() { w.Rimokon("cast", "quit") })
	w.Stub("tv-screen", "exit 1")
	must(t, os.MkdirAll(w.Path("config/rimokon/scenes"), 0o700))
	w.File("config/rimokon/scenes/evening", "youtube https://youtu.be/dQw4w9WgXcQ\nvol 21\n", 0o600)
	w.start(startWeb{env: []string{"RIMOKON_TEST_NO_WOL=1",
		"RIMOKON_TEST_LOUNGE_URL=" + lg.LoungeURL(sim.Host()), "RIMOKON_TEST_YOUTUBE_PACE=0.1"}})
	waits := func() any { return w.accepted("status", nil)["data"].(object)["video_waits"] }
	state := func() (s lg.State) { sim.State(&s); return s }
	lounge := func() lg.LoungeState { return *state().Lounge }
	for name, c := range map[string]struct {
		send func() object
		tv   string
	}{
		"a link":   {func() object { return w.api("link", object{"url": "https://youtu.be/dQw4w9WgXcQ?t=42"}) }, "living"},
		"a result": {func() object { return w.api("youtube", object{"id": "dQw4w9WgXcQ"}) }, "living"},
		"a scene":  {func() object { return w.api("scene", object{"name": "evening"}) }, ""}, // any of its lines may name a TV
	} {
		t.Run(name, func(t *testing.T) {
			w.t = t
			sim.Set(map[string]any{"clear": true})
			sim.Set(map[string]any{"youtube_picker": []string{"RIGHT", "ENTER"}})
			jsonEqual(t, waits(), nil)
			ended := make(chan object, 1)
			go func() { ended <- c.send() }()
			w.Until("the page to name the accounts", func() bool {
				if len(ended) != 0 {
					t.Fatalf("it ended before that: %v", <-ended)
				}
				return waits() != nil
			})
			jsonEqual(t, waits(), object{"for": "account", "tv": c.tv})
			for _, key := range []string{"right", "ok"} {
				jsonEqual(t, w.api("key", object{"key": key}), successful(nil))
			}
			jsonEqual(t, <-ended, successful(nil))
			jsonEqual(t, waits(), nil)
			if c.tv == "" && state().Volume != 21 {
				t.Errorf("the scene's next line left the volume at %d", state().Volume)
			}
			if l := lounge(); l.Video != "dQw4w9WgXcQ" || len(l.Picker) != 0 {
				t.Errorf("YouTube is %+v", l)
			}
		})
	}
	// On every TV at once: the caster's own line for the TV is where the page has it from
	t.Run("on all TVs", func(t *testing.T) {
		w.t = t
		sim.Set(map[string]any{"clear": true})
		sim.Set(map[string]any{"youtube_picker": []string{"RIGHT", "ENTER"}})
		jsonEqual(t, w.api("link", object{"url": "https://youtu.be/dQw4w9WgXcQ", "all": true}), successful(nil))
		w.Until("the page to name the accounts", func() bool { return waits() != nil })
		jsonEqual(t, waits(), object{"for": "account", "tv": "living"})
		for _, key := range []string{"right", "ok"} {
			jsonEqual(t, w.api("key", object{"key": key}), successful(nil))
		}
		w.Until("the video to play", func() bool { return waits() == nil })
		if l := lounge(); l.Video != "dQw4w9WgXcQ" || len(l.Picker) != 0 {
			t.Errorf("YouTube is %+v", l)
		}
	})
	// The settings may say which account
	t.Run("with youtube_account", func(t *testing.T) {
		w.t = t
		w.ConfigTOML("default='living'\n[tv.living]\nkind='lg'\nhost='" + sim.Host() + "'\nyoutube_account=2\n")
		sim.Set(map[string]any{"clear": true})
		sim.Set(map[string]any{"youtube_accounts": map[string]any{"accounts": 3}})
		jsonEqual(t, w.api("youtube", object{"id": "dQw4w9WgXcQ"}), successful(nil))
		if s := state(); s.Accounts.Chosen != "2" || s.Lounge.Video != "dQw4w9WgXcQ" {
			t.Errorf("%q is chosen, and YouTube is %+v", s.Accounts.Chosen, *s.Lounge)
		}
	})
}
