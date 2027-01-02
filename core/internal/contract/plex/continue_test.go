//go:build linux || darwin

package plex

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/firetv"
	sim "github.com/eyadsibai/rimokon/core/internal/sim/plex"
	rokusim "github.com/eyadsibai/rimokon/core/internal/sim/roku"
)

// What was being watched, and the words of rimokon plex resume. (That it plays there is in contract/caster/plex_test.go.)

const nothingBegun = "nothing was begun that isn't finished\n"

// shows gives a server two episodes besides its film.
func shows(s *sim.Server) *sim.Server {
	s.Add(sim.Item{Key: "31", Type: "episode", Title: "Good News About Hell", Show: "Severance", Season: 1, Number: 1, Length: 57 * time.Minute},
		sim.Item{Key: "32", Type: "episode", Title: "Half Loop", Show: "Severance", Season: 1, Number: 2, Length: 53 * time.Minute})
	return s
}

func TestContinue(t *testing.T) {
	p := newHome(t)
	attic, cellar := shows(p.mine("Attic")), p.server(sim.ServerOptions{Name: "Cellar"})
	p.signIn()
	for _, name := range []string{"attic", "cellar"} {
		p.run("plex", "use", name).WantMatch(0, "Added .*\n", "")
	}
	p.run("plex", "continue").Want(0, nothingBegun, "")
	now := time.Now()
	attic.Watched("100", 3723900*time.Millisecond, now.Add(-2*time.Hour))
	attic.Next("32", now.Add(-3*time.Hour))
	// The same number on another server is another film, for this account alone
	cellar.Watched("100", 42*time.Second, now.Add(-time.Hour))
	cellar.WatchedBy(&sim.Account{ID: 2002, Name: "friend"}, "100", time.Hour, now)
	p.run("plex", "continue").Want(0, `  1  cellar:100               Dune (2021)  (at 0:42 of 2:35:00)
  2  attic:100                Dune (2021)  (at 1:02:03 of 2:35:00)
  3  attic:32                 Severance · S1E2 · Half Loop  (not begun yet, 53 min)
Go on with one of them: rimokon plex resume [TV] NUMBER
`, "")
	var got []any
	for _, row := range p.rows("plex", "continue") {
		got = append(got, row["id"], row["position"])
	}
	if want := []any{"cellar:100", 42.0, "attic:100", 3723.0, "attic:32", 0.0}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	// One that's away doesn't keep the other's back
	cellar.Close()
	r := p.run("plex", "continue")
	r.WantMatch(0, "(?s)  1  attic:100 .*", program+"cellar: .*\n")
}

func TestResumeHasNoSuchWords(t *testing.T) {
	p := newHome(t)
	attic := p.mine("Attic")
	const usage = program + "usage: rimokon plex resume [TV] [NUMBER|ID]   (see: rimokon plex continue)\n"
	p.run("plex", "continue", "1").Want(2, "", program+"usage: rimokon plex continue [--json]\n")
	p.run("plex", "resume", "1").Want(1, "", program+"no TV set up yet; run: rimokon setup\n")
	p.ConfigTOML("default = \"living\"\n[tv.living]\nkind = \"lg\"\nhost = \"127.0.0.9\"\n[tv.bedroom]\nkind = \"roku\"\nhost = \"127.0.0.10\"\n")
	p.run("plex", "resume", "1", "2").Want(2, "", usage)
	p.run("plex", "resume", "living", "bedroom", "1").Want(2, "", usage)
	p.run("-t", "living", "plex", "resume", "bedroom").Want(2, "", usage)
	p.run("plex", "resume", "--all").Want(2, "", usage)
	p.run("plex", "resume", "cinema", "1").WantMatch(2, "", program+".*cinema.*\n")
	// Nobody is there to ask which one, so it says so before it asks anybody
	p.run("plex", "resume", "living").Want(2, "", program+"say which one: rimokon plex resume living NUMBER   (see: rimokon plex continue)\n")
	p.run("plex", "resume", "living", "1").Want(1, "", program+"no Plex server is set up; sign in with: rimokon plex login\n")
	if got := p.cloud.Asked(); len(got) > 0 {
		t.Errorf("plex.tv was asked: %v", p.cloud.Paths())
	}
	p.signIn()
	p.run("plex", "resume", "living", "1").Want(1, "", program+"nothing was begun on Plex that isn't finished; cast something else: rimokon library recent\n")
	attic.Watched("100", time.Hour, time.Now())
	p.run("plex", "resume", "living", "2").Want(2, "", program+"the list has no number 2; see: rimokon plex continue\n")
	p.run("plex", "resume", "living", "0").Want(2, "", program+"the list has no number 0; see: rimokon plex continue\n")
	p.run("plex", "resume", "living", "attic:7").Want(2, "", program+"that isn't in the list of what you were watching (rimokon plex continue)\n")
	attic.Say("/hubs/continueWatching", sim.Fault{Status: http.StatusInternalServerError})
	p.run("plex", "resume", "living", "1").Want(1, "", program+"attic: "+attic.URL()+" answered HTTP 500\n")
	if log := p.read(p.Path("state", folder, "rimokon.log")); !strings.Contains(log, " plex resume: exit 1") {
		t.Errorf("the log lacks the command:\n%s", log)
	}
}

// A TV that takes no video from Rimokon: its Plex app is opened, and that's said to be all.
func TestResumeThatOnlyOpensPlex(t *testing.T) {
	resume := func(t *testing.T, p *home, attic *sim.Server) {
		t.Helper()
		p.signIn()
		attic.Watched("100", 3723*time.Second, time.Now())
		p.run("plex", "resume", "bedroom", "1").Want(0,
			"Only opened Plex on bedroom: that TV takes no video from Rimokon. Go on there with Dune (2021), at 1:02:03.\n", "")
		for _, r := range attic.Asked() {
			if strings.HasPrefix(r.Path, "/library/parts/") || r.Path == "/playQueues" {
				t.Errorf("the server was asked for %s", r.Path)
			}
		}
	}
	t.Run("a Roku", func(t *testing.T) {
		p := newHome(t)
		attic := p.mine("Attic")
		tv, err := rokusim.Start(rokusim.Options{Host: contract.Loopback(t), Port: rokusim.FreePort, SSDPPort: rokusim.FreePort})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { tv.Close() })
		p.ConfigTOML(fmt.Sprintf("[tv.bedroom]\nkind = \"roku\"\nhost = %q\napi_port = %d\n", tv.Host(), tv.Port()))
		resume(t, p, attic)
		if got := tv.State(); got.App != "13535" || len(got.Launches) != 1 {
			t.Errorf("the TV shows %q after %v", got.App, got.Launches)
		}
	})
	// (it says what the app plays by itself, as an Android TV with network debugging does)
	t.Run("a Fire TV", func(t *testing.T) {
		p := newHome(t)
		attic := p.mine("Attic")
		const plex = "com.plexapp.android"
		tv, err := firetv.Start(firetv.Options{Host: contract.Loopback(t), Port: firetv.FreePort, DIALPort: firetv.FreePort, SSDPPort: firetv.FreePort,
			TV: map[string]any{"prompt": firetv.Allowed, "apps": []firetv.App{{Package: plex, Activity: ".MainActivity", Categories: []string{"android.intent.category.LEANBACK_LAUNCHER"}}}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { tv.Close() })
		p.ConfigTOML(fmt.Sprintf("[tv.bedroom]\nkind = \"firetv\"\nhost = %q\napi_port = %d\n", tv.Host(), tv.Port()))
		p.run("-t", "bedroom", "pair").WantMatch(0, "(?s).*", "")
		resume(t, p, attic)
		if got := tv.State(); got.App != plex || len(got.Launches) != 1 {
			t.Errorf("the TV shows %q after %v", got.App, got.Launches)
		}
		if err := tv.Set(map[string]any{"playing": map[string]any{"package": plex, "title": "Dune", "state": 3, "position": 3723}}); err != nil {
			t.Fatal(err)
		}
		if out := p.run("-t", "bedroom", "status", "--json").Out; !strings.Contains(out, `"title": "Dune"`) && !strings.Contains(out, `"title":"Dune"`) {
			t.Errorf("the status has no title: %s", out)
		}
	})
}
