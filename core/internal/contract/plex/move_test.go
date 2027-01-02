//go:build linux || darwin

package plex

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	sim "github.com/eyadsibai/rimokon/core/internal/sim/plex"
	rokusim "github.com/eyadsibai/rimokon/core/internal/sim/roku"
	"github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

// A film goes on at the same second in the Plex app of another TV.

const homeScreen = "com.webos.app.home"

// pair is a home with two TVs, whose Plex apps are tied to them. Dune plays in the living room, an hour and two minutes into it,
// and the bedroom shows its Home screen: Plex opens there when Rimokon opens it.
type pair struct {
	*home
	attic           *sim.Server
	living, bedroom *room
}

func newPair(t *testing.T) *pair {
	t.Helper()
	p := &pair{home: newHome(t)}
	p.attic = p.mine("Attic")
	p.attic.Add(sim.Item{Key: "7", Title: "Arrival", Length: 2 * time.Hour}, sim.Item{Key: "8", Title: "Gone with the Wind", Length: 4 * time.Hour, Parts: 2})
	rooms := p.rooms("living", "bedroom")
	p.living, p.bedroom = rooms[0], rooms[1]
	p.signIn()
	p.living.bound(sim.PlayerOptions{}, p.attic)
	p.bedroom.bound(sim.PlayerOptions{}, p.attic)
	p.bedroom.player.Close()
	p.bedroom.set(map[string]any{"app": homeScreen, "clear": true})
	p.bedroom.opensWhenShown()
	p.living.player.Plays(p.attic, "100", 3723*time.Second)
	p.attic.Forget()
	return p
}

// opensWhenShown has Plex be open once it's on the TV's screen.
func (r *room) opensWhenShown() {
	ctx := r.p.t.Context()
	go func() {
		for ctx.Err() == nil {
			if r.State().App == plexOnLG {
				r.player.Opens()
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
}

func (p *pair) move(more ...string) *contract.Result {
	p.t.Helper()
	return p.run(append([]string{"-t", "=living", "move", "=bedroom"}, more...)...)
}

// is checks what a TV's Plex app does now.
func (r *room) is(state, key string) time.Duration {
	r.p.t.Helper()
	got, _, film, at := r.player.State()
	if got != state || film != key {
		r.p.t.Errorf("%s: Plex is %s with %q, want %s with %q", r.name, got, film, state, key)
	}
	return at
}

// told checks what its Plex app was told.
func (r *room) told(want ...string) {
	r.p.t.Helper()
	if got := r.player.Commands(); !slices.Equal(got, want) {
		r.p.t.Errorf("the Plex app in the %s was told %q, want %q", r.name, got, want)
	}
}

const moving = "Moving playback from living to bedroom…\n"

// starts is the same move, to do something to while it runs.
func (p *pair) starts(more ...string) *contract.Process {
	p.t.Helper()
	return p.Program("rimokon", append([]string{"-t", "=living", "move", "=bedroom"}, more...)...)
}

var started = regexp.MustCompile(`^playMedia 100 (\d+)$`)

// went checks that Dune went on in the bedroom at the millisecond that the living room was paused at.
func (p *pair) went() {
	p.t.Helper()
	left := p.living.is("paused", "100")
	told := p.bedroom.player.Commands()
	m := started.FindStringSubmatch(strings.Join(told[:min(1, len(told))], ""))
	if m == nil || m[1] != fmt.Sprint(left.Milliseconds()) {
		p.t.Errorf("the living room was left at %s, and the bedroom told %q", left, told)
	}
	if at := p.bedroom.is("playing", "100"); at < left-time.Second || at > left+30*time.Second {
		p.t.Errorf("left at %s, and it's at %s in the bedroom", left, at)
	}
}

func TestMoveTheFilm(t *testing.T) {
	p := newPair(t)
	p.move().WantMatch(0, moving+`Dune \(2021\) goes on at 1:0\d:\d\d on bedroom\. living is paused\.\n`, "")
	p.went()
	p.living.told("pause")
	if got := p.living.State(); got.App != plexOnLG || got.Power != "Active" || len(got.Media) > 0 {
		t.Errorf("living shows %s, is %s, and was told %q", got.App, got.Power, got.Media)
	}
	if !slices.Contains(p.attic.Paths(), "POST /playQueues") {
		t.Errorf("the server was asked %q", p.attic.Paths())
	}
	// And back, where the same film is still paused. This time the TV that it leaves is turned off.
	p.bedroom.player.Pauses()
	left := p.bedroom.is("paused", "100")
	r := p.run("-t", "=bedroom", "move", "=living", "--off")
	r.WantMatch(0, `Moving playback from bedroom to living…\nDune \(2021\) goes on at 1:0\d:\d\d on living\. bedroom is off\.\n`, "")
	p.living.told("pause", fmt.Sprintf("playMedia 100 %d", left.Milliseconds()))
	if got := p.bedroom.State(); got.Power != "off" {
		t.Errorf("bedroom is %s", got.Power)
	}
	if told := p.bedroom.player.Commands(); len(told) != 1 {
		t.Errorf("bedroom was told %q", told)
	}
}

// Apps that do it in another way still get there: none of it is known of an app before it's asked.
func TestMoveTheFilmToOtherApps(t *testing.T) {
	for name, c := range map[string]struct {
		how   func(p *pair)
		there []string // what the second one is told after the film
		here  []string // the first one
	}{
		"its first answer says that nothing plays": {func(p *pair) { p.living.player.StaleAtFirst(); p.bedroom.player.StaleAtFirst() }, nil, []string{"pause"}},
		"one button for pause and play":            {func(p *pair) { p.living.player.Toggles() }, nil, []string{"pause"}},
		"it's slow to pause":                       {func(p *pair) { p.living.player.PausesLate(3 * time.Second) }, nil, []string{"pause"}},
		"it was paused already":                    {func(p *pair) { p.living.player.Pauses() }, nil, nil},
		"it's slow to start":                       {func(p *pair) { p.bedroom.player.TakesToStart(6 * time.Second) }, nil, []string{"pause"}},
		"it starts at the beginning":               {func(p *pair) { p.bedroom.player.IgnoresThePlace() }, []string{"seekTo"}, []string{"pause"}},
		"it answers late": {func(p *pair) {
			p.bedroom.player.Say("/player/playback/playMedia", sim.Fault{After: 6 * time.Second, Times: 1})
		}, nil, []string{"pause"}},
		"its server saves late": {func(p *pair) { p.attic.SavesLate(20 * time.Second) }, nil, []string{"pause"}},
		"it still says that it couldn't play the film before": {func(p *pair) {
			p.bedroom.player.Opens()
			p.bedroom.set(map[string]any{"app": plexOnLG, "clear": true})
			p.bedroom.player.Failed(p.attic, "7")
			p.bedroom.player.SaysItLate(time.Second)
		}, nil, []string{"pause"}},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPair(t)
			c.how(p)
			p.move().WantMatch(0, moving+`Dune \(2021\) goes on at 1:0\d:\d\d on bedroom\. living is paused\.\n`, "")
			p.went()
			p.living.told(c.here...)
			told := p.bedroom.player.Commands()[1:]
			for i, want := range c.there {
				if i >= len(told) || !strings.HasPrefix(told[i], want) {
					t.Errorf("after the film, the bedroom was told %q, want %q", told, c.there)
					break
				}
			}
			if len(told) != len(c.there) {
				t.Errorf("after the film, the bedroom was told %q, want %q", told, c.there)
			}
		})
	}
}

// mediaKeys is what a rimokon mpris that runs on this computer hears: the TVs that somebody gave a play, a pause or a stop.
func (p *home) mediaKeys() func() []string {
	p.t.Helper()
	dir := p.Path("run", "cast")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		p.t.Fatal(err)
	}
	at := &net.UnixAddr{Name: filepath.Join(dir, "mpris.sock"), Net: "unixgram"}
	keys, err := net.ListenUnixgram("unixgram", at)
	if err != nil {
		p.t.Fatal(err)
	}
	p.t.Cleanup(func() { keys.Close() })
	return func() (tvs []string) {
		p.t.Helper()
		end, err := net.DialUnix("unixgram", nil, at) // what comes last says that it's all
		if err != nil {
			p.t.Fatal(err)
		}
		defer end.Close()
		if _, err := end.Write([]byte("{}")); err != nil {
			p.t.Fatal(err)
		}
		keys.SetReadDeadline(time.Now().Add(20 * time.Second))
		for b := make([]byte, 1<<16); ; {
			n, err := keys.Read(b)
			var said struct{ Pressed *struct{ TV string } }
			if err = cmp.Or(err, json.Unmarshal(b[:n], &said)); err != nil {
				p.t.Fatal(err)
			}
			if said.Pressed == nil {
				return tvs
			}
			tvs = append(tvs, said.Pressed.TV)
		}
	}
}

// What a call on this computer paused plays on after it (#190), unless somebody had their say meanwhile. Who moves the film has: the
// living room mustn't play on beside the bedroom then.
func TestMoveTheFilmThatACallPaused(t *testing.T) {
	p := newPair(t)
	p.living.player.Pauses()
	heard := p.mediaKeys()
	p.move().WantMatch(0, moving+`Dune \(2021\) goes on at 1:0\d:\d\d on bedroom\. living is paused\.\n`, "")
	p.went()
	if got := heard(); !slices.Equal(got, []string{"living"}) {
		t.Errorf("the media keys' program heard of a key for %q, want living alone", got)
	}
}

// Whatever goes wrong in the bedroom, the living room plays on, and isn't turned off.
func TestMoveTheFilmFails(t *testing.T) {
	for name, c := range map[string]struct {
		how  func(p *pair)
		want string
		ends string // what the bedroom has at the end
	}{
		"its app doesn't know the server": {func(p *pair) { p.bedroom.player.SignIn(p.cloud.Viewer) },
			"bedroom didn't take the film: its Plex app refused: Did not find a server!", "stopped"},
		"it names the film in its refusal": {func(p *pair) {
			p.bedroom.player.Say("/player/playback/playMedia", sim.Fault{Status: http.StatusInternalServerError, Body: `<Response code="500" status="Dune is too much"/>`})
		}, "bedroom didn't take the film: its Plex app refused: Dune is too much", "stopped"},
		"somebody else is signed in there": {func(p *pair) { p.bedroom.player.SignIn(&sim.Account{ID: 2002, Name: "friend"}, p.attic) },
			"bedroom didn't start the film", "stopped"},
		"it says yes, and plays nothing": {func(p *pair) { p.bedroom.player.PlaysNothing() }, "bedroom didn't start the film", "stopped"},
		"it can't play the film":         {func(p *pair) { p.bedroom.player.CantPlay() }, "bedroom couldn't play the film", "stopped"},
		"it plays something else":        {func(p *pair) { p.bedroom.player.PlaysInstead("7") }, "bedroom plays something else now", "playing"},
		"its clock stands still":         {func(p *pair) { p.bedroom.player.StandsStill() }, "bedroom didn't start the film at its place", "stopped"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPair(t)
			c.how(p)
			instead := ". To cast the film to bedroom instead: rimokon plex resume bedroom"
			if c.ends != "stopped" { // somebody else uses that TV
				instead = ""
			}
			p.move("--off").Want(1, moving, program+c.want+"; living goes on"+instead+"\n")
			p.living.is("playing", "100")
			p.living.told("pause", "play")
			if got, _, _, _ := p.bedroom.player.State(); got != c.ends {
				t.Errorf("the bedroom is left %s, want %s", got, c.ends)
			}
			if got := p.living.State().Power; got != "Active" {
				t.Errorf("living is %s", got)
			}
		})
	}
}

// The film's server makes no play queue for the bedroom's app: that's known before anything is paused.
func TestMoveTheFilmWithoutAQueue(t *testing.T) {
	p := newPair(t)
	p.attic.Say("/playQueues", sim.Fault{Status: http.StatusForbidden})
	p.move().Want(1, moving, program+"the film's server made no list for bedroom to play (the server of the library attic refuses the key that plex.tv has for it; "+
		"try again in a few minutes, or sign in again with: rimokon plex login), so nothing was moved\n")
	p.living.is("playing", "100")
	p.living.told()
	p.bedroom.told()
}

// A TV that goes away once it was told may play the film: the other one waits, and the person hears how to go on.
func TestMoveTheFilmToATVThatGoesAway(t *testing.T) {
	p := newPair(t)
	p.bedroom.player.Say("/player/playback/playMedia", sim.Fault{Hold: true})
	run := p.starts("--off")
	p.Until("the film is sent", func() bool { return slices.Contains(p.bedroom.player.Paths(), "/player/playback/playMedia") })
	p.bedroom.player.Close()
	r := run.Wait()
	p.show(r.Out, r.Err)
	r.Want(1, moving, program+"bedroom was told to play the film and hasn't answered since, so living stays paused. To go on there: rimokon -t =living play\n")
	p.living.is("paused", "100")
	p.living.told("pause")
	if got := p.living.State().Power; got != "Active" {
		t.Errorf("living is %s", got)
	}
}

// Somebody watches Plex in the bedroom already, or paused it there: neither TV is told anything.
func TestMoveTheFilmToATakenTV(t *testing.T) {
	for _, state := range []string{"playing", "paused"} {
		t.Run(state, func(t *testing.T) {
			p := newPair(t)
			p.bedroom.player.Opens()
			p.bedroom.set(map[string]any{"app": plexOnLG, "clear": true})
			p.bedroom.player.Plays(p.attic, "7", time.Minute)
			if state == "paused" {
				p.bedroom.player.Pauses()
			}
			p.move().Want(1, moving, program+"bedroom already has something on in Plex; stop it first\n")
			p.living.is("playing", "100")
			p.bedroom.is(state, "7")
			p.living.told()
			p.bedroom.told()
		})
	}
}

// What plays isn't known for certain, or has no place that's the same everywhere: Plex is opened, and that's said to be all. No app
// is told anything then.
func TestMoveOnlyOpensPlex(t *testing.T) {
	for name, c := range map[string]struct {
		how  func(p *pair)
		want string // why, in the message
	}{
		"not signed in": {func(p *pair) { p.run("plex", "logout") }, `Rimokon isn't signed in to Plex \(rimokon plex login\)`},
		"its app isn't known": {func(p *pair) { p.run("plex", "unbind", "living") },
			`Rimokon doesn't know the Plex app on living \(rimokon plex bind living\)`},
		"another app answers there": {func(p *pair) {
			p.living.player.Close()
			was := p.living.player.Port()
			p.living.has(sim.PlayerOptions{Port: was, Name: "Another"}, p.attic)
			p.living.player.Plays(p.attic, "7", time.Minute)
		}, `living can't be asked what it plays: another Plex app answers there than the one that was tied to this TV; tie it again with: rimokon plex bind`},
		"nothing plays": {func(p *pair) { p.living.player.Close(); p.living.player.Opens() }, `nothing plays in it on living`},
		"a film in two files": {func(p *pair) { p.living.player.Plays(p.attic, "8", time.Hour) },
			`the film is in several files, where a place in it isn't the same everywhere`},
		"a server that isn't here": {func(p *pair) { p.living.player.Plays(p.mine("Cellar"), "100", time.Hour) },
			`the film's Plex server isn't set up here; see: rimokon plex servers`},
		"a server that's away": {func(p *pair) { p.attic.Close() }, `the film's server doesn't answer: .*`},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPair(t)
			c.how(p)
			told := len(p.living.player.Commands())
			r := p.move()
			r.WantMatch(0, moving+"Only opened Plex on bedroom: "+c.want+`\. Find the film in its own list of what to continue watching, `+
				`or cast it: rimokon plex resume bedroom\. living is paused\.\n`, "")
			if got := p.living.player.Commands()[told:]; len(got) > 0 {
				t.Errorf("the living room's app was told %q", got)
			}
			if got := p.bedroom.player.Commands(); len(got) > 0 {
				t.Errorf("the bedroom's app was told %q", got)
			}
			if got := p.living.State().Media; !slices.Equal(got, []string{"pause"}) {
				t.Errorf("living was told %q", got)
			}
		})
	}
}

// The living room goes on to another film while the bedroom's app opens.
func TestMoveTheFilmThatIsOver(t *testing.T) {
	p := newPair(t)
	p.bedroom.player.Say("/resources", sim.Fault{Hold: true, Times: 1})
	run := p.starts()
	p.Until("the bedroom's app is asked", func() bool { return slices.Contains(p.bedroom.player.Paths(), "/resources") })
	p.living.player.Plays(p.attic, "7", 0)
	r := run.Wait()
	p.show(r.Out, r.Err)
	r.Want(1, moving, program+"living went on to something else meanwhile, so nothing was moved; living is as it was\n")
	p.living.is("playing", "7")
	p.living.told()
	p.bedroom.told()
}

// Ctrl-C puts the living room back.
func TestMoveTheFilmStopped(t *testing.T) {
	p := newPair(t)
	p.bedroom.player.TakesToStart(time.Minute)
	run := p.starts()
	p.Until("the film loads in the bedroom", func() bool { return len(p.bedroom.player.Commands()) > 0 })
	run.CtrlC()
	r := run.Wait()
	p.show(r.Out, r.Err)
	r.Want(-int(syscall.SIGINT), moving, "rimokon: stopped; living goes on\n")
	p.living.is("playing", "100")
	p.bedroom.is("stopped", "")
}

// The living room's app pauses long after it was told, when the move was given up already. It has to go on then too.
func TestMoveTheFilmThatPausesTooLate(t *testing.T) {
	for name, c := range map[string]struct {
		after time.Duration
		stop  bool
		code  int
		says  string
	}{
		"it never said that it's paused": {10 * time.Second, false, 1, program + "living didn't say that it's paused, so nothing was moved; living goes on\n"},
		"Ctrl-C before it's paused":      {3 * time.Second, true, -int(syscall.SIGINT), "rimokon: stopped; living goes on\n"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPair(t)
			p.living.player.PausesLate(c.after)
			run := p.starts()
			p.Until("the living room's app is told to pause", func() bool { return len(p.living.player.Commands()) > 0 })
			if c.stop {
				run.CtrlC()
			}
			r := run.Wait()
			p.show(r.Out, r.Err)
			r.Want(c.code, moving, c.says)
			p.living.told("pause", "play")
			p.living.is("playing", "100")
			p.bedroom.told()
		})
	}
}

// The living room's app is closed just when it's told to pause: nobody knows then what it does.
func TestMoveTheFilmFromAnAppThatCloses(t *testing.T) {
	p := newPair(t)
	p.living.player.Say("/player/playback/pause", sim.Fault{Hold: true})
	run := p.starts("--off")
	p.Until("the living room's app is told to pause", func() bool { return slices.Contains(p.living.player.Paths(), "/player/playback/pause") })
	p.living.player.Close()
	r := run.Wait()
	p.show(r.Out, r.Err)
	r.Want(1, moving, program+"living didn't say that it's paused, so nothing was moved; "+
		"living doesn't say how it is now. If the film is paused there, go on with: rimokon -t =living play\n")
	p.bedroom.told()
	if got := p.living.State().Power; got != "Active" {
		t.Errorf("living is %s", got)
	}
}

// The app listens at another port since it was opened again.
func TestMoveToAnAppAtAnotherPort(t *testing.T) {
	p := newPair(t)
	p.bedroom.player.MovesTo(0)
	p.move().WantMatch(0, moving+`Dune .* on bedroom\. living is paused\.\n`, "")
	p.went()
}

// toRoku is a home with an LG TV whose Plex plays Dune, and a Roku TV called den: its app is another, and it takes no video from
// Rimokon.
func toRoku(t *testing.T) (p *home, living *room, den *rokusim.Sim) {
	t.Helper()
	p = newHome(t)
	if contract.OneLoopback() {
		t.Skip(contract.TwoSimulators)
	}
	attic := p.mine("Attic")
	living = p.rooms("living")[0]
	den, err := rokusim.Start(rokusim.Options{Host: contract.Loopback(t, rokusim.DefaultPort, sim.SearchPort)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { den.Close() })
	p.ConfigTOML(p.read(p.file("config.toml")) + fmt.Sprintf("[tv.den]\nkind = \"roku\"\nhost = %q\n", den.Host()))
	p.signIn()
	living.bound(sim.PlayerOptions{}, attic).Plays(attic, "100", 3723*time.Second)
	return p, living, den
}

// inDen is Den's Plex app, which understands that much of a remote control ("": all), tied to it.
func (p *home) inDen(den *rokusim.Sim, can string) *sim.Player {
	p.t.Helper()
	app := sim.StartPlayer(p.t, sim.PlayerOptions{Host: den.Host(), Name: "Den", Product: "Plex for Roku", Can: can, Account: p.cloud.Viewer, Servers: p.servers})
	p.apps = append(p.apps, app)
	p.run("plex", "bind", "den", app.ID()).WantMatch(0, "(?s).*", "")
	return app
}

const toDen = "Moving playback from living to den…\n"

func TestMoveTheFilmToARoku(t *testing.T) {
	p, living, den := toRoku(t)
	p.run("-t", "=living", "move", "=den").WantMatch(0, toDen+`Only opened Plex on den: Rimokon doesn't know the Plex app on den \(rimokon plex bind den\), `+
		`and that TV takes no video from Rimokon\. Find the film in its own list of what to continue watching\. living is paused\.\n`, "")
	app := p.inDen(den, "")
	living.player.Plays(p.servers[0], "100", 3723*time.Second)
	p.run("-t", "=living", "move", "=den").WantMatch(0, toDen+`Dune \(2021\) goes on at 1:0\d:\d\d on den\. living is paused\.\n`, "")
	if state, _, key, _ := app.State(); state != "playing" || key != "100" || den.State().App != plexOnRoku {
		t.Errorf("den's app is %s with %q, and the TV shows %q", state, key, den.State().App)
	}
	app.SignIn(p.cloud.Viewer) // it reaches none of the servers any more, and no cast is an other way to this TV
	app.Close()
	app.Opens()
	living.player.Plays(p.servers[0], "100", 3723*time.Second)
	p.run("-t", "=living", "move", "=den").Want(1, toDen, program+"den didn't take the film: its Plex app refused: Did not find a server!; living goes on\n")
}

// Plex opens on the second TV although its startup volume can't be set there (#789), and a line says so: also when the film goes on
// in it, and only once when a move opens it twice, as it does for an app that can't be told to play.
func TestMoveTheFilmWithoutTheStartupVolume(t *testing.T) {
	unset := func(tv string) string {
		return program + tv + `: warning: opened Plex, but couldn't set its startup volume \(20\): `
	}
	startup := func(p *home, tv, app string) {
		p.ConfigTOML(p.read(p.file("config.toml")) + fmt.Sprintf("[volume_limits]\ntimezone = 'UTC'\n[volume_limits.tv.%s]\napp_startup = {%q = 20}\n", tv, app))
	}
	t.Run("the film goes on", func(t *testing.T) {
		p := newPair(t)
		startup(p.home, "bedroom", plexOnLG)
		p.bedroom.set(map[string]any{"errors": map[string]any{"ssap://audio/setVolume": "401 denied"}})
		p.move().WantMatch(0, moving+`Dune \(2021\) goes on at 1:0\d:\d\d on bedroom\. living is paused\.\n`, unset("bedroom")+`.*401 denied.*\n`)
		p.went()
		if log := p.read(p.Path("state", folder, "rimokon.log")); !strings.Contains(log, " rimokon WARN [") {
			t.Errorf("the log has no warning of it: %q", log)
		}
	})
	t.Run("only Plex opens", func(t *testing.T) {
		p, _, den := toRoku(t)
		startup(p, "den", plexOnRoku)
		p.inDen(den, "timeline")
		p.run("-t", "=living", "move", "=den").WantMatch(0, toDen+`Only opened Plex on den: the Plex app on den can't be told to play something, `+
			`and that TV takes no video from Rimokon\. .*\n`, unset("den")+`the TV doesn't take a volume as a number\n`)
		if got := den.State().App; got != plexOnRoku {
			t.Errorf("the TV shows %q", got)
		}
	})
}

// A Samsung TV doesn't say which app is on its screen. The Plex app that's tied to it says what it plays all the same: for a move
// from there and to there, and for the status.
func TestMoveTheFilmOnASamsung(t *testing.T) {
	p := newHome(t)
	if contract.OneLoopback() {
		t.Skip(contract.TwoSimulators)
	}
	attic := p.mine("Attic")
	attic.Add(sim.Item{Key: "8", Title: "Gone with the Wind", Length: 4 * time.Hour, Parts: 2})
	living := p.rooms("living")[0]
	den, err := samsung.Start(samsung.Options{Host: contract.Loopback(t, append(slices.Clone(samsung.Ports), sim.SearchPort)...)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { den.Close() })
	p.ConfigTOML(p.read(p.file("config.toml")) + fmt.Sprintf("[tv.den]\nkind = \"samsung\"\nhost = %q\n", den.Host()))
	p.run("-t", "den", "pair").Want(0, "Accept the prompt on the TV...\npaired.\n", "")
	p.signIn()
	living.bound(sim.PlayerOptions{}, attic)
	app := sim.StartPlayer(t, sim.PlayerOptions{Host: den.Host(), Name: "Den", Product: "Plex for Samsung", Account: p.cloud.Viewer, Servers: []*sim.Server{attic}})
	p.apps = append(p.apps, app)
	p.run("plex", "bind", "den", app.ID()).WantMatch(0, `(?s).*Tied it to den\. .*`, "")
	p.run("plex", "titles", "den", "on").WantMatch(0, "on: .*\n", "")

	const from = "Moving playback from den to living…\n"
	move := func() *contract.Result { t.Helper(); return p.run("-t", "=den", "move", "=living") }
	move().WantMatch(1, from, program+`.+\. Its Plex app has no film to move either: nothing plays in it on den\n`)
	app.Plays(attic, "8", time.Hour)
	move().Want(1, from, program+"what Plex plays on den can't be moved: the film is in several files, where a place in it isn't the same everywhere\n")
	app.Plays(attic, "100", 3723*time.Second)
	p.run("-t", "den", "status").WantMatch(0, `(?s).*title:   Dune \(2021\)\nstate:   playing\nposition: 1:0\d:\d\d of 2:35:00\n`, "")
	move().WantMatch(0, from+`Dune \(2021\) goes on at 1:0\d:\d\d on living\. den is paused\.\n`, "")
	living.is("playing", "100")
	if state, _, key, _ := app.State(); state != "paused" || key != "100" || !slices.Equal(app.Commands(), []string{"pause"}) {
		t.Errorf("den's app is %s with %q, and was told %q", state, key, app.Commands())
	}
	// and back, with Plex closed there
	app.Close()
	go func() {
		for t.Context().Err() == nil && den.State().App != plexOnSamsung {
			time.Sleep(20 * time.Millisecond)
		}
		app.Opens()
	}()
	p.run("-t", "=living", "move", "=den").WantMatch(0, `Moving playback from living to den…\nDune \(2021\) goes on at 1:0\d:\d\d on den\. living is paused\.\n`, "")
	if state, _, key, _ := app.State(); state != "playing" || key != "100" {
		t.Errorf("den's app is %s with %q", state, key)
	}
	living.is("paused", "100")
}
