//go:build linux || darwin

package plex

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	sim "github.com/eyadsibai/rimokon/core/internal/sim/plex"
)

// The title and the place of what the Plex app on a TV plays, where that was switched on.

const plainStatus = "power:   Active\napp:     " + plexOnLG + "\nvolume:  12\n"

// playing is what status --json has for what plays: what the bar shows, and with --remote-controls what the phone page does.
func (p *home) playing(more ...string) any {
	p.t.Helper()
	r := p.run(append([]string{"status", "--json"}, more...)...)
	var got struct{ TV map[string]any }
	if err := json.Unmarshal([]byte(r.Out), &got); r.Code != 0 || err != nil {
		p.t.Fatalf("rimokon status --json: exit %d, %v\nstdout %q\nstderr %q", r.Code, err, r.Out, r.Err)
	}
	return got.TV["playing"]
}

func TestStatusSaysWhatPlexPlays(t *testing.T) {
	p := newHome(t)
	attic := shows(p.mine("Attic"))
	living := p.rooms("living")[0]
	p.signIn()
	app := living.bound(sim.PlayerOptions{}, attic)
	app.Plays(attic, "100", 3723*time.Second)
	// Nobody switched it on: nothing is asked
	p.run("status").Want(0, plainStatus, "")
	if got := p.playing(); got != nil || len(app.Asked()) > 0 {
		t.Errorf("status has %v, and the app was asked %q", got, app.Paths())
	}
	p.run("plex", "titles").Want(0, "off: what Plex plays on living isn't shown\n", "")
	p.run("plex", "titles", "living", "on").Want(0, "on: rimokon status, the bar and the phone page show what Plex plays on living, and where it is\n", "")
	p.cloud.Forget()
	p.run("status").WantMatch(0, plainStatus+`title:   Dune \(2021\)\nstate:   playing\nposition: 1:0\d:\d\d of 2:35:00\n`, "")
	app.Plays(attic, "32", 90*time.Second)
	app.Pauses()
	want := map[string]any{"app": plexOnLG, "title": "Severance · S1E2 · Half Loop", "channel": "", "state": "paused", "position": 90.0, "duration": 3180.0}
	if got := p.playing(); !reflect.DeepEqual(got, want) {
		t.Errorf("status has %v, want %v", got, want)
	}
	if got := p.playing("--remote-controls"); !reflect.DeepEqual(got, want) {
		t.Errorf("the phone page gets %v, want %v", got, want)
	}
	if got := app.Commands(); len(got) > 0 {
		t.Errorf("status told the app to %q", got)
	}
	// Another app is on the screen, whatever Plex still has
	living.set(map[string]any{"app": "netflix"})
	app.Forget()
	if got := p.playing(); got != nil || len(app.Asked()) > 0 {
		t.Errorf("behind another app: %v, and the app was asked %q", got, app.Paths())
	}
	living.set(map[string]any{"app": plexOnLG})
	// It was opened again, and listens somewhere else
	app.Close()
	app.MovesTo(0)
	app.Opens()
	if got := p.playing(); got != nil {
		t.Errorf("nothing plays, and status has %v", got)
	}
	app.Plays(attic, "100", time.Hour)
	if got, _ := p.playing().(map[string]any); got["title"] != "Dune (2021)" {
		t.Errorf("at another port: %v", got)
	}
	// The film's server is away: no title, and plex.tv isn't asked where it is
	attic.Close()
	if got, _ := p.playing().(map[string]any); got["title"] != "Plex" || got["position"] == nil {
		t.Errorf("without the server: %v", got)
	}
	if got := p.cloud.Paths(); len(got) > 0 {
		t.Errorf("plex.tv was asked %q", got)
	}
	p.run("plex", "titles", "off").Want(0, "off: what Plex plays on living isn't shown\n", "")
	if got := p.playing(); got != nil {
		t.Errorf("after it was switched off: %v", got)
	}
}

// An app that doesn't answer costs status no more than a moment, and nothing else of it.
func TestStatusWithAPlexAppThatHangs(t *testing.T) {
	p := newHome(t)
	attic := p.mine("Attic")
	living := p.rooms("living")[0]
	p.signIn()
	app := living.bound(sim.PlayerOptions{}, attic)
	app.Plays(attic, "100", time.Hour)
	p.run("plex", "titles", "living", "on").WantMatch(0, "on: .*\n", "")
	for _, path := range []string{"/resources", "/player/timeline/poll"} {
		app.Say(path, sim.Fault{Hold: true})
		began := time.Now()
		p.run("status").Want(0, plainStatus, "")
		if took := time.Since(began); took > 10*time.Second {
			t.Errorf("status took %s", took)
		}
		app.Mend(path)
	}
	p.run("status").WantMatch(0, "(?s).*title:   Dune .*", "")
}

// The app on a TV isn't asked for another person than the one who tied it: it's let go with their sign-in.
func TestAnotherAccountLetsTheAppGo(t *testing.T) {
	p := newHome(t)
	attic := p.mine("Attic")
	living := p.rooms("living")[0]
	p.signIn()
	living.bound(sim.PlayerOptions{}, attic)
	if out := p.signIn(); strings.Contains(out, "leaves") { // the same account again
		t.Errorf("signing in again printed %q", out)
	}
	p.run("plex", "titles", "living", "on").WantMatch(0, "on: .*\n", "")
	friend := &sim.Account{ID: 2002, Name: "friend"}
	p.cloud.LinkAtOnce(friend)
	r := p.run("plex", "login")
	if r.Code != 0 || !strings.Contains(r.Out, "Signed in to Plex as friend.\nRimokon leaves the Plex app alone now on: living.\n") {
		t.Errorf("another account's sign-in: exit %d\nstdout %q\nstderr %q", r.Code, r.Out, r.Err)
	}
	p.absent(p.tied("living"))
	p.run("plex", "titles", "living", "on").Want(1, "", program+"Rimokon doesn't know the Plex app on living yet; first: rimokon plex bind living\n")
}
