//go:build linux || darwin

package plex

import (
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	sim "github.com/eyadsibai/rimokon/core/internal/sim/plex"
)

const notSignedIn = program + "Rimokon isn't signed in to Plex; sign in with: rimokon plex login\n"

// begin starts a sign-in, and gives the code that it shows.
func (p *home) begin() (*contract.Process, string) {
	p.t.Helper()
	run := p.Program("rimokon", "plex", "login")
	p.t.Cleanup(func() { p.show(run.Out(), run.Err()) })
	p.Until("plex.tv gave a code", func() bool { return len(p.cloud.Codes()) == 1 })
	code := p.cloud.Codes()[0]
	p.Until("the code is shown", func() bool { return strings.Contains(run.Out(), "\n    "+code+"\n") })
	return run, code
}

func asks(code string) string {
	return fmt.Sprintf("On your phone or computer, open https://plex.tv/link and type this code:\n\n    %s\n\n"+
		"Waiting for you there; the code is good for 15 minutes. Ctrl-C stops.\n", code)
}

func TestSigningIn(t *testing.T) {
	p := newHome(t)
	p.mine("Attic")
	run, code := p.begin()
	// Nobody has typed the code yet: it goes on asking, and has nothing to keep
	asked := len(p.cloud.Asked())
	p.Until("it asks again", func() bool { return len(p.cloud.Asked()) >= asked+2 })
	p.absent(p.file("keys/plex"))
	p.cloud.Link(code)
	where := p.file("config.toml")
	run.Wait().Want(0, asks(code)+"Signed in to Plex as viewer.\nAdded Attic as the library attic (saved in "+where+"). Try: rimokon library recent\n", "")

	a := p.account()
	if a.ID != "1001" || a.Client == "" || a.Token == "" {
		t.Error("the sign-in isn't saved whole")
	}
	// Each question has the proof with it, and who asks
	for _, r := range p.cloud.Asked() {
		if r.Header.Get("X-Plex-Client-Identifier") != a.Client || r.Header.Get("X-Plex-Product") != "Rimokon" {
			t.Errorf("%s %s says it's from %q, %q", r.Method, r.Path, r.Header.Get("X-Plex-Client-Identifier"), r.Header.Get("X-Plex-Product"))
		}
		if strings.HasPrefix(r.Path, "/api/v2/pins/") && !proof.MatchString(r.Query.Get("deviceJWT")) {
			t.Errorf("%s was asked without a proof", r.Path)
		}
	}
	p.run("library", "recent").Want(0, "attic:100                Dune (2021)  (155 min)\n", "")
	p.run("library", "list").Want(0, fmt.Sprintf("  %-14s %-9s %s\n", "attic", "plex", p.servers[0].URL()), "")
	log := p.read(p.Path("state", folder, "rimokon.log"))
	if !strings.Contains(log, " plex login: exit 0 in ") || strings.Contains(log, code) {
		t.Errorf("the log should name the command, and not the code:\n%s", log)
	}
}

func TestSigningInEnds(t *testing.T) {
	for name, one := range map[string]struct {
		how  func(p *home, run *contract.Process)
		code int
		says string
	}{
		"the code is too old": {func(p *home, _ *contract.Process) { p.cloud.Expire() }, 1,
			program + "nobody linked the code in time; try again with: rimokon plex login\n"},
		"Ctrl-C": {func(_ *home, run *contract.Process) { run.CtrlC() }, -int(syscall.SIGINT), program + "cancelled\n"},
		"plex.tv refuses it": {func(p *home, _ *contract.Process) {
			p.cloud.Say("/api/v2/pins/", sim.Fault{Status: http.StatusForbidden})
		}, 1,
			program + "plex.tv refused the sign-in (plex.tv answered HTTP 403); try again with: rimokon plex login\n"},
		"the clock is wrong": {func(p *home, _ *contract.Process) {
			p.cloud.Say("/api/v2/pins/", sim.Fault{Status: http.StatusUnprocessableEntity})
		}, 1, program + "plex.tv didn't accept Rimokon's proof; is this computer's clock right? Then try again with: rimokon plex login\n"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newHome(t)
			p.mine("Attic")
			run, code := p.begin()
			one.how(p, run)
			run.Wait().Want(one.code, asks(code), one.says)
			p.absent(p.file("keys/plex"))
			p.absent(p.file("config.toml"))
			p.run("plex", "servers").Want(1, "", notSignedIn)
		})
	}
}

// plex.tv doesn't know a token yet that it gave a moment ago: another one is fetched, without waiting for anybody.
func TestSigningInWithATokenThatIsRefusedAtFirst(t *testing.T) {
	p := newHome(t)
	p.mine("Attic")
	p.cloud.Say("/api/v2/resources", sim.Fault{Status: http.StatusUnauthorized, Times: 1})
	if out := p.signIn(); !strings.Contains(out, "Added Attic as the library attic ") {
		t.Errorf("it printed %q", out)
	}
}

// What goes away for a moment while the person types the code is no reason to give up.
func TestSigningInSurvivesATrouble(t *testing.T) {
	p := newHome(t)
	p.mine("Attic")
	p.cloud.Say("/api/v2/pins/", sim.Fault{Status: http.StatusBadGateway, Times: 2})
	run, code := p.begin()
	p.cloud.Link(code)
	r := run.Wait()
	if r.Code != 0 || !strings.Contains(r.Out, "Signed in to Plex as viewer.\n") {
		t.Errorf("exit %d\nstdout %q\nstderr %q", r.Code, r.Out, r.Err)
	}
	polls := 0
	for _, r := range p.cloud.Asked() {
		if strings.HasPrefix(r.Path, "/api/v2/pins/") {
			polls++
		}
	}
	if polls < 3 {
		t.Errorf("plex.tv was asked about the code %d times, and two of them failed", polls)
	}
}

func TestPlexTVIsAway(t *testing.T) {
	p := newHome(t)
	p.mine("Attic")
	p.signIn()
	p.cloud.Close()
	const away = program + "can't reach plex\\.tv \\([^)]+\\)\n"
	p.run("plex", "login").WantMatch(1, "", away)
	p.run("plex", "servers").WantMatch(1, "", away)
	p.run("plex", "use", "attic").WantMatch(1, "", away)
	// Neither the sign-in nor the library is gone with it
	p.run("library", "recent").Want(0, "attic:100                Dune (2021)  (155 min)\n", "")
}

func TestSigningInHasNoSuchWords(t *testing.T) {
	p := newHome(t)
	p.run("plex", "login", "viewer").Want(2, "", program+"usage: rimokon plex login\n")
	p.run("plex", "logout", "now").Want(2, "", program+"usage: rimokon plex logout\n")
	p.run("plex", "servers", "all").Want(2, "", program+"usage: rimokon plex servers [--json]\n")
	p.run("plex", "dance").Want(2, "", program+"unknown command 'dance' (rimokon plex --help)\n")
	if got := p.cloud.Asked(); len(got) > 0 {
		t.Errorf("plex.tv was asked for a mistake: %v", p.cloud.Paths())
	}
	for _, words := range [][]string{{"plex"}, {"plex", "--help"}, {"plex", "help"}, {"help", "plex"}} {
		p.run(words...).WantMatch(0, `(?s)  rimokon plex login .*`+regexp.QuoteMeta("rimokon plex logout")+`.*`, "")
	}
}

// Signing out takes everything that came with the sign-in, and says what it can't take.
func TestSigningOut(t *testing.T) {
	p := newHome(t)
	attic, cellar := p.mine("Attic"), p.server(sim.ServerOptions{Name: "Cellar"})
	p.signIn()
	p.run("plex", "use", "attic").WantMatch(0, "Added Attic as the library attic .*\n", "")
	p.run("plex", "use", "cellar").WantMatch(0, "Added Cellar as the library cellar .*\n", "")
	// One with a key of its own isn't the account's
	r := p.With("RIMOKON_TEST_PLEX_URL="+p.cloud.URL()).Input(attic.Token(p.cloud.Viewer)+"\n").Run("rimokon", "library", "add", "plex", attic.URL(), "--name", "own")
	p.show(r.Out, r.Err)
	if r.Code != 0 {
		t.Fatalf("library add: exit %d, %q", r.Code, r.Err)
	}
	p.run("plex", "logout").Want(0, "Signed out of Plex.\nRemoved what came with it: attic, cellar.\n"+
		"Your Plex account still lists Rimokon as a device. Remove it there too: app.plex.tv, Settings, Authorized Devices.\n", "")
	p.absent(p.file("keys/plex"))
	p.absent(p.file("keys/library/attic.token"))
	p.absent(p.file("keys/library/cellar.token"))
	p.run("library", "list").Want(0, fmt.Sprintf("  %-14s %-9s %s\n", "own", "plex", attic.URL()), "")
	p.run("library", "recent").Want(0, "own:100                  Dune (2021)  (155 min)\n", "")
	p.run("plex", "logout").Want(0, "Rimokon isn't signed in to Plex.\n", "")
	p.run("plex", "servers").Want(1, "", notSignedIn)
	if len(cellar.Asked()) == 0 {
		t.Error("the other server was never used")
	}
}

// readOnly has nobody change a file or a folder, until the test ends.
func (p *home) readOnly(path string) {
	p.t.Helper()
	if os.Geteuid() == 0 {
		p.t.Skip("root can change it")
	}
	st, err := os.Stat(path)
	if err == nil {
		err = os.Chmod(path, st.Mode()&0o500)
	}
	if err != nil {
		p.t.Fatal(err)
	}
	p.t.Cleanup(func() { os.Chmod(path, st.Mode()) })
}

// readOnlySettings is what's said of a library that only the person can take out of the settings, as a dotfiles manager has them.
func (p *home) readOnlySettings(library string) string {
	return "couldn't remove the library " + library + " from the settings: your config (" + p.file("config.toml") +
		") is read-only (e.g. managed by home-manager) and sets this; edit it there\n"
}

// What can't go is said. The log doesn't say which library it was: one is called after its server, which often has a person's name.
func TestSigningOutWhatCantGo(t *testing.T) {
	const signedOut = "Signed out of Plex.\nYour Plex account still lists Rimokon as a device. Remove it there too: app.plex.tv, Settings, Authorized Devices.\n"
	for name, c := range map[string]struct {
		path string
		says func(p *home) string
		gone bool // its key
	}{
		"the settings": {"config.toml", func(p *home) string { return p.readOnlySettings("annas_films") }, true},
		"its key": {"keys/library", func(p *home) string {
			return "couldn't remove the key of the library annas_films (" + p.file("keys/library/annas_films.token") + "): Permission denied\n"
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			p := newHome(t)
			p.mine("Annas Films")
			p.signIn()
			p.readOnly(p.file(c.path))
			p.run("plex", "logout").Want(1, signedOut, program+c.says(p))
			if _, err := os.Lstat(p.file("keys/library/annas_films.token")); os.IsNotExist(err) != c.gone {
				t.Errorf("the library's key: %v", err)
			}
			p.absent(p.file("keys/plex"))
			if log := p.read(p.Path("state", folder, "rimokon.log")); strings.Contains(log, "annas") || strings.Count(log, "ERROR") != 1 {
				t.Errorf("the log has the library's name, or not the one error:\n%s", log)
			}
		})
	}
}

// The person takes Rimokon off the account's devices: then it says to sign in again, and a new sign-in mends the library.
func TestPlexEndsTheSignIn(t *testing.T) {
	p := newHome(t)
	p.mine("Attic")
	p.signIn()
	p.cloud.Revoke()
	const over = "Plex ended Rimokon's sign-in; sign in again with: rimokon plex login\n"
	p.run("plex", "servers").Want(1, "", program+over)
	p.run("library", "recent").Want(1, "", program+"attic: "+over)
	before := p.account()
	p.signIn()
	if after := p.account(); after.Client == before.Client || after.Key == before.Key {
		t.Error("a new sign-in has the old one's name or key")
	}
	p.run("library", "recent").Want(0, "attic:100                Dune (2021)  (155 min)\n", "")
}

// A week later the token is over: two commands at once exchange it, and neither fails.
func TestATokenThatIsOver(t *testing.T) {
	p := newHome(t)
	p.mine("Attic")
	p.signIn()
	before := p.account()
	p.cloud.TokensExpire()
	one, two := p.Program("rimokon", "plex", "servers"), p.Program("rimokon", "plex", "servers")
	for _, run := range []*contract.Process{one, two} {
		r := run.Wait()
		p.show(r.Out, r.Err)
		r.Want(0, "  attic                Attic  (yours, the library attic)\n", "")
	}
	after := p.account()
	if after.Token == before.Token || after.Client != before.Client {
		t.Error("the new token isn't saved, or the sign-in isn't the same any more")
	}
	tokens := 0
	for _, path := range p.cloud.Paths() {
		if path == "POST /api/v2/auth/token" {
			tokens++
		}
	}
	if tokens != 1 {
		t.Errorf("the token was exchanged %d times", tokens)
	}
}

// Another account signs in: what came with the first one goes, as its keys aren't this one's.
func TestAnotherAccount(t *testing.T) {
	p := newHome(t)
	friend := &sim.Account{ID: 2002, Name: "friend"}
	attic := p.mine("Attic")
	shared := p.server(sim.ServerOptions{Name: "Cellar"})
	shared.Share(friend)
	p.signIn()
	p.run("plex", "use", "attic").WantMatch(0, "Added Attic as the library attic .*\n", "")
	p.run("plex", "use", "cellar").WantMatch(0, "Added Cellar as the library cellar .*\n", "")
	p.cloud.LinkAtOnce(friend)
	r := p.run("plex", "login")
	r.WantMatch(0, "(?s).*\nSigned in to Plex as friend\\.\nRemoved the library attic: this account doesn't reach its server\\.\n"+
		"Added Cellar as the library cellar .*\n", "")
	attic.Forget()
	shared.Forget()
	p.run("library", "recent").Want(0, "cellar:100               Dune (2021)  (155 min)\n", "")
	if len(attic.Asked()) > 0 {
		t.Error("the other account's server was asked")
	}
	for _, r := range shared.Asked() {
		if r.Header.Get("X-Plex-Token") != shared.Token(friend) {
			t.Errorf("%s was asked with another key than the new account's", r.Path)
		}
	}
}

// The libraries of the first account are in settings that only the person can change: that's said of each, and no key stays.
func TestAnotherAccountWithReadOnlySettings(t *testing.T) {
	p := newHome(t)
	p.mine("Attic")
	p.mine("Cellar")
	p.signIn()
	p.run("plex", "use", "attic").WantMatch(0, "Added Attic as the library attic .*\n", "")
	p.run("plex", "use", "cellar").WantMatch(0, "Added Cellar as the library cellar .*\n", "")
	p.readOnly(p.file("config.toml"))
	p.cloud.LinkAtOnce(&sim.Account{ID: 2002, Name: "friend"})
	p.run("plex", "login").WantMatch(1, "(?s).*\nSigned in to Plex as friend\\.\n",
		regexp.QuoteMeta(program+p.readOnlySettings("attic")+p.readOnlySettings("cellar")))
	p.absent(p.file("keys/library/attic.token"))
	p.absent(p.file("keys/library/cellar.token"))
}

// What a sign-in says while it waits is there at once, also where its output is a pipe.
func TestTheCodeIsShownBeforeTheWait(t *testing.T) {
	p := newHome(t)
	run, _ := p.begin()
	if run.Ended() || run.Lasted() > 20*time.Second {
		t.Error("the sign-in didn't wait")
	}
	run.CtrlC()
	run.Wait()
}
