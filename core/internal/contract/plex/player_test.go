//go:build linux || darwin

package plex

import (
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
	sim "github.com/eyadsibai/rimokon/core/internal/sim/plex"
)

// The Plex app on a TV: which one it is, and what Rimokon may ask it.

const (
	plexOnLG      = "cdp-30"        // Plex's app on an LG TV (shared/apps)
	plexOnSamsung = "3201512006963" // on a Samsung
	plexOnRoku    = "13535"         // and on a Roku
	prompt        = "Accept the pairing prompt on the TV...\n"
)

// room is an LG TV that has Plex.
type room struct {
	*lg.Sim
	p      *home
	name   string
	player *sim.Player
}

// rooms are LG TVs, by their names, paired with. Nothing is open on them.
func (p *home) rooms(names ...string) []*room {
	p.t.Helper()
	if len(names) > 1 && contract.OneLoopback() {
		p.t.Skip(contract.TwoSimulators)
	}
	p.Stub("avahi-resolve", "exit 1") // mDNS finds no TV
	settings, all := fmt.Sprintf("default = %q\n", names[0]), []*room{}
	for _, name := range names {
		tv, err := lg.Start(lg.Options{Host: contract.Loopback(p.t, append(slices.Clone(lg.Ports), sim.SearchPort)...), Name: name,
			ExtraApp: [2]string{plexOnLG, "Plex"}})
		if err != nil {
			p.t.Fatal(err)
		}
		p.t.Cleanup(func() { tv.Close() })
		all = append(all, &room{Sim: tv, p: p, name: name})
		settings += fmt.Sprintf("[tv.%s]\nkind = \"lg\"\nhost = %q\n", name, tv.Host())
	}
	p.ConfigTOML(settings)
	for _, r := range all {
		p.run("-t", r.name, "vol").Want(0, "12\n", prompt)
		r.set(map[string]any{"clear": true})
	}
	return all
}

func (r *room) set(how map[string]any) {
	r.p.t.Helper()
	if err := r.Set(how); err != nil {
		r.p.t.Fatal(err)
	}
}

// shows has the TV show Plex, with its app open and this account signed in to it.
func (r *room) shows(opts sim.PlayerOptions, servers ...*sim.Server) *sim.Player {
	r.p.t.Helper()
	r.set(map[string]any{"app": plexOnLG, "clear": true})
	return r.has(opts, servers...)
}

// has is the TV's Plex app.
func (r *room) has(opts sim.PlayerOptions, servers ...*sim.Server) *sim.Player {
	r.p.t.Helper()
	opts.Host, opts.Servers = r.Host(), servers
	if opts.Account == nil {
		opts.Account = r.p.cloud.Viewer
	}
	if opts.Name == "" {
		opts.Name = "Plex in the " + r.name
	}
	r.player = sim.StartPlayer(r.p.t, opts)
	if opts.Behind == nil { // what's passed on was asked of the server, with its key
		r.p.apps = append(r.p.apps, r.player)
	}
	return r.player
}

// bound is its player, tied to it.
func (r *room) bound(opts sim.PlayerOptions, servers ...*sim.Server) *sim.Player {
	r.p.t.Helper()
	app := r.shows(opts, servers...)
	r.p.run("plex", "bind", r.name, app.ID()).WantMatch(0, "(?s).*\nTied it to "+r.name+"\\. .*", "")
	app.Forget()
	return app
}

func (p *home) tied(tv string) string { return p.file("keys", tv+".plex-player") }

func TestBind(t *testing.T) {
	p := newHome(t)
	attic := p.mine("Attic")
	living := p.rooms("living")[0]
	p.run("plex", "bind", "living").Want(1, "", program+"Rimokon isn't signed in to Plex; sign in with: rimokon plex login\n")
	p.signIn()
	p.run("plex", "bind", "living").Want(1, "", program+"no Plex app answers on living. "+
		"Open Plex there, sign in to it, and let others control it, if its settings have that; then try again\n")
	app := living.shows(sim.PlayerOptions{Name: "Big Screen"}, attic)
	is := "Plex on living: Big Screen (Plex for LG, " + app.ID() + "); "
	// Nobody is there to say that it's the one
	p.run("plex", "bind").Want(2, is+"nothing plays\n", program+"if that's the one on living: rimokon plex bind living "+app.ID()+"\n")
	p.absent(p.tied("living"))
	app.Plays(attic, "100", 3723*time.Second)
	app.Pauses()
	p.run("plex", "bind", "living", "Small Screen").Want(2, is+"it plays Dune (2021), at 1:02:03, paused\n",
		program+"none of them is that one; say its ID, which is in the brackets: rimokon plex bind living ID\n")
	const tied = "Tied it to living. rimokon move now takes along what it plays, at the same second.\n" +
		"To have the title and the place in rimokon status, the bar and the phone page: rimokon plex titles living on\n"
	p.run("plex", "bind", "living", "big screen").WantMatch(0, `.*it plays Dune \(2021\), at 1:02:03, paused\n`+tied, "")
	st, err := os.Stat(p.tied("living"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("which app it is was kept as %v, %v", st, err)
	}
	if got := app.Commands(); len(got) > 0 {
		t.Errorf("asking which one it is told it to %q", got)
	}
	// It goes with the TV, with a word, and with the sign-in
	p.run("plex", "unbind", "living").Want(0, "Rimokon leaves the Plex app on living alone now.\n", "")
	p.run("plex", "unbind").Want(0, "No Plex app is tied to living.\n", "")
	p.absent(p.tied("living"))
	p.run("-t", "living", "plex", "bind", app.ID()).WantMatch(0, "(?s).*"+tied, "")
	p.run("plex", "logout").WantMatch(0, "(?s)Signed out of Plex.*\nRimokon leaves the Plex app alone now on: living\\.\n.*", "")
	p.absent(p.tied("living"))
	p.signIn()
	p.run("plex", "bind", "living", app.ID()).WantMatch(0, "(?s).*"+tied, "")
	p.run("forget", "living").WantMatch(0, "(?s).*", "")
	p.absent(p.tied("living"))
	// The words that aren't any
	for _, words := range [][]string{{"bind", "living", "a", "b"}, {"bind", "--all"}, {"unbind", "living", "now"}, {"titles", "living", "now"}} {
		p.run(append([]string{"plex"}, words...)...).WantMatch(2, "", program+".*\n")
	}
}

// Somebody at a terminal is asked. Enter says yes.
func TestBindAsks(t *testing.T) {
	p := newHome(t)
	attic := p.mine("Attic")
	living := p.rooms("living")[0]
	p.signIn()
	app := living.shows(sim.PlayerOptions{}, attic)
	app.Plays(attic, "100", time.Hour)
	for answer, want := range map[string]int{"n\n": 1, "\n": 0} {
		tm := p.With("TERM=xterm").Terminal("plex", "bind", "living")
		tm.WaitFor("Is that the Plex app on living? [Y/n] ")
		tm.Type(answer)
		tm.WantEnd(want)
		p.show(tm.Screen())
		if _, err := os.Stat(p.tied("living")); (err == nil) != (want == 0) {
			t.Errorf("after %q: %v, on a screen with %q", answer, err, tm.Screen())
		}
		os.Remove(p.tied("living"))
	}
}

// The app is found at the TV's own address, in plex.tv's list, or by a server that passes on what it's told. What's at another
// address isn't on this TV.
func TestBindFindsTheApp(t *testing.T) {
	for _, c := range []struct {
		name  string
		opts  sim.PlayerOptions
		there func(p *home, attic *sim.Server, app *sim.Player)
		found bool
	}{
		{"it hears a search", sim.PlayerOptions{}, nil, true},
		{"plex.tv lists it", sim.PlayerOptions{Silent: true}, func(p *home, _ *sim.Server, app *sim.Player) { p.cloud.Lists(app) }, true},
		{"nobody knows it", sim.PlayerOptions{Silent: true}, nil, false},
		{"it doesn't say what it plays", sim.PlayerOptions{Can: "playback,navigation"}, nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newHome(t)
			attic := p.mine("Attic")
			living := p.rooms("living")[0]
			p.signIn()
			app := living.shows(c.opts, attic)
			if c.there != nil {
				c.there(p, attic, app)
			}
			r := p.run("plex", "bind", "living", app.ID())
			if got := strings.Contains(r.Out, "Tied it to living."); got != c.found || (r.Code == 0) != c.found {
				t.Errorf("exit %d\nstdout %q\nstderr %q", r.Code, r.Out, r.Err)
			}
		})
	}
	t.Run("a server passes it on", func(t *testing.T) {
		p := newHome(t)
		attic := p.mine("Attic")
		living := p.rooms("living")[0]
		p.signIn()
		other := sim.StartPlayer(t, sim.PlayerOptions{Host: "127.0.0.9", Name: "Elsewhere", Behind: attic, Account: p.cloud.Viewer})
		app := living.shows(sim.PlayerOptions{Behind: attic}, attic)
		app.Plays(attic, "100", time.Hour)
		r := p.run("plex", "bind", "living", app.ID())
		r.WantMatch(0, "(?s)Plex on living: Plex in the living .*; it plays Dune \\(2021\\), at 1:0\\d:\\d\\d\nTied it to living\\..*", "")
		if strings.Contains(r.Out, "Elsewhere") || len(other.Asked()) > 0 {
			t.Errorf("another TV's app was offered: %q, asked %v", r.Out, other.Paths())
		}
	})
}

// One app is on one TV.
func TestBindOneAppToOneTV(t *testing.T) {
	p := newHome(t)
	attic := p.mine("Attic")
	living := p.rooms("living")[0]
	p.signIn()
	app := living.bound(sim.PlayerOptions{}, attic)
	p.ConfigTOML(p.read(p.file("config.toml")) + fmt.Sprintf("[tv.den]\nkind = \"roku\"\nhost = %q\n", living.Host()))
	p.run("plex", "bind", "den", app.ID()).WantMatch(1, ".*\n",
		program+"that Plex app is tied to living; if it's on den now, first: rimokon plex unbind living\n")
	p.absent(p.tied("den"))
	p.run("plex", "unbind", "living").WantMatch(0, ".*\n", "")
	p.run("plex", "bind", "den", app.ID()).WantMatch(0, "(?s).*\nTied it to den\\..*", "")
}

// What's odd about an answer is said, and nothing is tied.
func TestBindAnOddApp(t *testing.T) {
	p := newHome(t)
	attic := p.mine("Attic")
	living := p.rooms("living")[0]
	p.signIn()
	app := living.shows(sim.PlayerOptions{}, attic)
	for _, c := range []struct {
		name string
		path string
		how  sim.Fault
		want string
	}{
		{"it refuses", "/resources", sim.Fault{Status: http.StatusForbidden}, "its Plex app answered HTTP 403"},
		{"it answers a web page", "/resources", sim.Fault{Status: http.StatusOK, Body: "<html><body>Hello</body></html>"}, "its Plex app answered something else than it should"},
		{"it breaks off", "/resources", sim.Fault{Cut: true}, "its Plex app doesn't answer"},
	} {
		app.Say(c.path, c.how)
		p.run("plex", "bind", "living", app.ID()).WantMatch(1, "", program+"no Plex app answers on living \\("+c.want+".*\\)\\. Open Plex there, .*\n")
		app.Mend(c.path)
		p.absent(p.tied("living"))
	}
}
