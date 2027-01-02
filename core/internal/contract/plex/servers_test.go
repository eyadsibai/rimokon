//go:build linux || darwin

package plex

import (
	"fmt"
	"net/http"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	sim "github.com/eyadsibai/rimokon/core/internal/sim/plex"
)

const recent = "attic:100                Dune (2021)  (155 min)\n"

func TestSeveralServers(t *testing.T) {
	p := newHome(t)
	p.mine("Attic")
	p.server(sim.ServerOptions{Name: "Anna's Films"})
	away := p.mine("Cellar")
	away.Close()
	out := p.signIn()
	list := "  attic                Attic  (yours)\n" +
		"  annas_films          Anna's Films  (shared by somebody)\n" +
		"  cellar               Cellar  (yours, off, or not connected to plex.tv)\n" +
		"Cast from one of them: rimokon plex use attic\n"
	if !strings.HasSuffix(out, "Signed in to Plex as viewer.\nYour servers:\n"+list) {
		t.Errorf("with several servers it printed %q", out)
	}
	p.absent(p.file("config.toml")) // it picks none by itself
	p.run("plex", "servers").Want(0, list, "")
	p.run("plex", "use").Want(2, "", program+"which server? rimokon plex use NAME (attic, annas_films, cellar)\n")
	p.run("plex", "use", "garage").Want(2, "", program+"no Plex server called 'garage' (known: attic, annas_films, cellar)\n")
	p.run("plex", "use", "cellar").Want(1, "", program+"Cellar doesn't answer, and plex.tv hasn't heard from it lately: is it on?\n")
	p.run("plex", "use", "anna").Want(0, "Added Anna's Films as the library annas_films (saved in "+p.file("config.toml")+"). Try: rimokon library recent\n", "")
	p.run("library", "recent").Want(0, "annas_films:100          Dune (2021)  (155 min)\n", "")
	want := []map[string]any{
		{"name": "attic", "title": "Attic", "owned": true, "owner": "", "online": true, "library": ""},
		{"name": "annas_films", "title": "Anna's Films", "owned": false, "owner": "somebody", "online": true, "library": "annas_films"},
		{"name": "cellar", "title": "Cellar", "owned": true, "owner": "", "online": false, "library": ""}}
	if got := p.rows("plex", "servers"); !reflect.DeepEqual(got, want) {
		t.Errorf("plex servers --json: %v, want %v", got, want)
	}
}

func TestUsingAServerByAnotherName(t *testing.T) {
	p := newHome(t)
	attic := p.mine("Attic")
	p.mine("Cellar")
	p.signIn()
	p.run("plex", "use", "attic", "--name", "No Good").Want(2, "", program+"a library's name is lowercase letters, digits and _, not 'No Good'\n")
	p.run("plex", "use", "attic", "--name", "films").WantMatch(0, "Added Attic as the library films .*\n", "")
	// Again, without a name: it's the library that it was
	p.run("plex", "use", "attic").WantMatch(0, "Added Attic as the library films .*\n", "")
	p.run("library", "list").Want(0, fmt.Sprintf("  %-14s %-9s %s\n", "films", "plex", attic.URL()), "")
}

// A name that another library has isn't taken from it.
func TestAServerNamedLikeALibrary(t *testing.T) {
	p := newHome(t)
	attic := p.mine("Attic")
	cellar := p.server(sim.ServerOptions{Name: "Cellar"})
	r := p.Input(cellar.Token(p.cloud.Viewer)+"\n").Run("rimokon", "library", "add", "plex", cellar.URL(), "--name", "attic")
	p.show(r.Out, r.Err)
	if r.Code != 0 {
		t.Fatalf("library add: exit %d, %q", r.Code, r.Err)
	}
	p.signIn()
	p.run("plex", "use", "attic").WantMatch(0, "Added Attic as the library attic_2 .*\n", "")
	p.run("library", "list").Want(0, fmt.Sprintf("  %-14s %-9s %s\n", "attic", "plex", cellar.URL())+
		fmt.Sprintf("  %-14s %-9s %s\n", "attic_2", "plex", attic.URL()), "")
}

// The server gets another address, or the account another key for it: the next command asks plex.tv, once, and goes on.
func TestAServerThatMoved(t *testing.T) {
	p := newHome(t)
	attic := p.mine("Attic")
	at := attic.URL()
	// plex.tv lists an address where nobody answers before the right one
	gone := fmt.Sprintf("http://127.0.0.1:%d", contract.FreePort(t))
	p.File("config/"+folder+"/config.toml", "", 0o600)
	p.signIn()
	conf := strings.ReplaceAll(p.read(p.file("config.toml")), at, gone)
	p.File("config/"+folder+"/config.toml", conf, 0o600)
	key := p.file("keys/library/attic.token")
	p.File("config/"+folder+"/keys/library/attic.token", strings.ReplaceAll(p.read(key), at, gone), 0o600)

	p.cloud.Forget()
	p.run("library", "recent").Want(0, recent, "")
	lists := func() (n int) {
		for _, r := range p.cloud.Asked() {
			if r.Path == "/api/v2/resources" {
				n++
			}
		}
		return n
	}
	if n := lists(); n != 1 {
		t.Errorf("plex.tv was asked %d times where the server is", n)
	}
	p.run("library", "recent").Want(0, recent, "")
	if n := lists(); n != 1 {
		t.Errorf("plex.tv was asked again (%d times): the address wasn't kept", n)
	}
	if got := p.read(p.file("config.toml")); got != conf {
		t.Errorf("the settings were changed: %s", got)
	}
	attic.Renew(p.cloud.Viewer)
	p.run("library", "search", "dune").Want(0, recent, "")
	if n := lists(); n != 2 {
		t.Errorf("plex.tv was asked %d times after the key was another one", n)
	}
}

func TestAServerThatIsGone(t *testing.T) {
	p := newHome(t)
	attic := p.mine("Attic")
	p.signIn()
	// It's switched off: the library says so, whatever plex.tv has
	attic.Close()
	p.run("library", "recent").WantMatch(1, "", program+"attic: Attic doesn't answer, and plex\\.tv hasn't heard from it lately: is it on\\?\n")
	// It isn't the account's any more
	attic.Unshare(p.cloud.Viewer)
	p.run("library", "recent").Want(1, "", program+"attic: your Plex account can't reach the server of the library attic any more: "+
		"it's gone, or nobody shares it with you now\n")
	p.run("plex", "servers").Want(0, "your account has no Plex server, and nobody shares one with it\n", "")
}

// The server's answer is no, though plex.tv's key for it is the same: that's said, and plex.tv isn't asked on and on. The same is
// said of a key that plex.tv gave a moment ago: for a server that's being set up, and for one that has another key now.
func TestAServerThatRefusesItsKey(t *testing.T) {
	p := newHome(t)
	attic := p.mine("Attic")
	p.signIn()
	const says = "the server of the library attic refuses the key that plex.tv has for it; " +
		"try again in a few minutes, or sign in again with: rimokon plex login\n"
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		attic.Say("/library/sections", sim.Fault{Status: status})
		p.cloud.Forget()
		p.run("library", "recent").Want(1, "", program+"attic: "+says)
		if got := len(p.cloud.Asked()); got != 1 {
			t.Errorf("plex.tv was asked %d times after HTTP %d", got, status)
		}
		p.run("plex", "use", "attic").Want(1, "", program+says)
		attic.Renew(p.cloud.Viewer)
		p.run("library", "recent").Want(1, "", program+"attic: "+says)
	}
}

// A server that only speaks without encryption isn't sent a key through the network: loopback is the only exception.
func TestAServerWithoutEncryption(t *testing.T) {
	p := newHome(t)
	attic := p.mine("Attic")
	attic.Listed(sim.Connection{URI: "http://192.0.2.7:32400", Address: "192.0.2.7", Port: 32400, Local: true})
	p.signedIn()
	p.run("plex", "use", "attic").Want(1, "", program+"Attic can be reached only without encryption, so Rimokon doesn't send it your key. "+
		"Turn on secure connections there (Settings, Network), or give its address yourself: rimokon library add plex URL\n")
	if got := attic.Asked(); len(got) > 0 {
		t.Errorf("the server was asked for %v", attic.Paths())
	}
}

// Plex's own certificates are for names with an address in them. Nobody has to answer for such a name; the certificate is
// still checked. (A Mac checks certificates with its own keychain, where a test can't put one.)
func TestAServerOverHTTPS(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux reads its authorities from SSL_CERT_FILE")
	}
	for name, known := range map[string]bool{"by its certificate": true, "somebody else at its address": false} {
		t.Run(name, func(t *testing.T) {
			ca := sim.NewCA(t)
			p := newHome(t)
			attic := p.server(sim.ServerOptions{Name: "Attic", Owner: p.cloud.Viewer, CA: ca})
			attic.Listed(sim.At(attic.Direct()))
			p.File("ca.pem", string(ca.PEM()), 0o600)
			p.Home = p.With("no_proxy=127.0.0.1,.plex.direct", "NO_PROXY=127.0.0.1,.plex.direct")
			if known {
				p.Home = p.With("SSL_CERT_FILE=" + p.Path("ca.pem"))
				p.signIn() // it checks the library there too
				if conf := p.read(p.file("config.toml")); !strings.Contains(conf, attic.Direct()) {
					t.Errorf("the settings have another address: %s", conf)
				}
				return
			}
			const says = program + "Attic doesn't answer at any address that plex.tv has for it; you're signed in, so try again with: rimokon plex use attic\n"
			if r := p.signedIn(); r.Err != says || len(attic.Asked()) > 0 {
				t.Errorf("stderr %q, and the server was asked for %q", r.Err, attic.Paths())
			}
			p.absent(p.file("config.toml"))
		})
	}
}

// The sign-in ends while a server is being set up with it: that server's key isn't saved any more.
func TestTheSignInEndsWhileAServerIsSetUp(t *testing.T) {
	for name, one := range map[string]struct {
		meanwhile func(p *home)
		says      string
	}{
		"signed out": {func(p *home) {
			p.run("plex", "logout").WantMatch(0, "Signed out of Plex\\.\n.*\n", "")
		}, notSignedIn},
		"somebody else signed in": {func(p *home) {
			p.cloud.LinkAtOnce(&sim.Account{ID: 2002, Name: "friend"})
			p.run("plex", "login").WantMatch(0, "(?s).*Signed in to Plex as friend\\.\n.*", "")
		}, program + "somebody signed in to Plex again meanwhile; try again\n"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newHome(t)
			attic := p.mine("Attic")
			p.mine("Cellar") // of two, the sign-in sets up none by itself
			p.signIn()
			answer := make(chan struct{})
			attic.Say("/identity", sim.Fault{Until: answer, Times: 1})
			use := p.Program("rimokon", "plex", "use", "attic")
			p.Until("the server is asked", func() bool { return len(attic.Asked()) > 0 })
			one.meanwhile(p)
			close(answer)
			r := use.Wait()
			p.show(r.Out, r.Err)
			r.Want(1, "", one.says)
			p.absent(p.file("keys/library/attic.token"))
			p.absent(p.file("config.toml"))
		})
	}
}
