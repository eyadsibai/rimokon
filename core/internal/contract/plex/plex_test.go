//go:build linux || darwin

// Package plex is rimokon plex's contract, against a simulated plex.tv with Plex servers and the Plex apps of TVs
// (internal/sim/plex): signing in with a code, the servers that the account reaches, what was being watched, the app on a TV and
// a film that moves from one to another, and signing out.
//
// After each test nothing that plex.tv or a server gave as a key may be anywhere but in the keys folder: not in what was
// printed, the log or the settings, not in an address that was asked for, and not in what a TV's app was told. No server was asked
// for its owner's pages.
package plex

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	sim "github.com/eyadsibai/rimokon/core/internal/sim/plex"
)

func TestMain(m *testing.M) { contract.Main(m, nil) }

const (
	folder  = "rimokon"   // the settings' and the log's, in a scratch home
	program = "rimokon: " // what its errors start with
)

// private are names and titles: none is ever in the log.
var private = []string{"Attic", "Cellar", "Dune", "Severance", "viewer", "friend"}

// home is a scratch home whose plex.tv is the simulated one.
type home struct {
	*contract.Home
	t       *testing.T
	cloud   *sim.Cloud
	servers []*sim.Server
	apps    []*sim.Player // those on the TVs that Rimokon asks itself

	mu    sync.Mutex
	shown []string
}

func newHome(t *testing.T, opts ...sim.CloudOptions) *home {
	t.Helper()
	t.Parallel()
	cloud := sim.StartCloud(t, opts...)
	p := &home{t: t, cloud: cloud, Home: contract.New(t).With("no_proxy=127.0.0.1", "NO_PROXY=127.0.0.1", "RIMOKON_TEST_PLEX_URL="+cloud.URL())}
	t.Cleanup(p.nothingLeaked)
	return p
}

// server is one more that the account reaches.
func (p *home) server(opts sim.ServerOptions) *sim.Server {
	p.t.Helper()
	s := p.cloud.Server(opts)
	s.Add(sim.Item{Key: "100", Title: "Dune", Year: 2021, Length: 155 * time.Minute, Added: 1714566000})
	p.servers = append(p.servers, s)
	return s
}

// mine is a server of the account's own.
func (p *home) mine(name string) *sim.Server {
	p.t.Helper()
	return p.server(sim.ServerOptions{Name: name, Owner: p.cloud.Viewer})
}

func (p *home) show(text ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.shown = append(p.shown, text...)
}

func (p *home) run(args ...string) *contract.Result {
	p.t.Helper()
	r := p.Run("rimokon", args...)
	p.show(r.Out, r.Err)
	return r
}

func (p *home) file(elem ...string) string {
	return p.Path(append([]string{"config", folder}, elem...)...)
}

func (p *home) read(path string) string {
	p.t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		p.t.Fatal(err)
	}
	return string(b)
}

func (p *home) absent(path string) {
	p.t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		p.t.Errorf("%s should be gone (%v)", path, err)
	}
}

// signIn signs in, with somebody who links the code at once, without anything to complain of.
func (p *home) signIn() string {
	p.t.Helper()
	r := p.signedIn()
	if r.Err != "" {
		p.t.Fatalf("rimokon plex login: stderr %q", r.Err)
	}
	return r.Out
}

func (p *home) signedIn() *contract.Result {
	p.t.Helper()
	p.cloud.LinkAtOnce(p.cloud.Viewer)
	r := p.run("plex", "login")
	if r.Code != 0 || !strings.Contains(r.Out, "Signed in to Plex as viewer.\n") {
		p.t.Fatalf("rimokon plex login: exit %d\nstdout %q\nstderr %q", r.Code, r.Out, r.Err)
	}
	return r
}

// rows are what a list prints with --json.
func (p *home) rows(args ...string) []map[string]any {
	p.t.Helper()
	r := p.run(append(args, "--json")...)
	var rows []map[string]any
	if err := json.Unmarshal([]byte(r.Out), &rows); r.Code != 0 || r.Err != "" || err != nil {
		p.t.Fatalf("rimokon %s --json: exit %d, %v\nstdout %q\nstderr %q", strings.Join(args, " "), r.Code, err, r.Out, r.Err)
	}
	return rows
}

var proof = regexp.MustCompile(`eyJ[0-9A-Za-z_-]+\.`)

func (p *home) nothingLeaked() {
	t := p.t
	secrets := p.cloud.Secrets()
	if key := p.seed(); key != "" {
		secrets = append(secrets, key)
	}
	clean := func(what, text string) {
		for _, secret := range secrets {
			if strings.Contains(text, secret) {
				t.Errorf("a key is in %s", what)
				return
			}
		}
		if proof.MatchString(text) {
			t.Errorf("a token or a proof is in %s", what)
		}
	}
	for _, text := range p.shown {
		clean("what was printed", text)
	}
	for _, r := range p.cloud.Asked() {
		for name, values := range r.Query {
			if name != "deviceJWT" { // the documentation has the proof there, and nowhere else
				clean("an address at plex.tv ("+name+")", strings.Join(values, " "))
			}
		}
	}
	for _, s := range p.servers {
		for _, r := range s.Asked() {
			for _, values := range r.Query {
				clean("an address at the server", strings.Join(values, " "))
			}
		}
		if pages := s.OwnersPages(); len(pages) > 0 {
			t.Errorf("a server was asked for its owner's pages: %q", pages)
		}
	}
	for _, app := range p.apps {
		for _, r := range app.Asked() {
			clean("what a TV's app was told", fmt.Sprint(r.Path, r.Query, r.Header, r.Body))
		}
	}
	logs := ""
	err := filepath.WalkDir(p.Dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !strings.HasPrefix(path, p.file("keys")+"/") {
			clean(path, string(b))
		} else if st, err := d.Info(); err != nil || st.Mode().Perm() != 0o600 {
			t.Errorf("%s can be read by others (%v)", path, st.Mode())
		}
		if strings.HasPrefix(path, p.Path("state", folder)+"/") && strings.Contains(d.Name(), ".log") {
			logs += string(b)
		}
		return nil
	})
	if err != nil {
		t.Errorf("looking through the home: %v", err)
	}
	if len(p.shown) > 0 && !strings.Contains(logs, " rimokon ") {
		t.Errorf("the log has no line of a command: %q", logs)
	}
	for _, word := range private {
		if strings.Contains(logs, word) {
			t.Errorf("%q is in the log", word)
		}
	}
	for _, code := range p.cloud.Codes() {
		if strings.Trim(code, "0123456789") != "" && strings.Contains(logs, code) { // (one of digits alone may be there by chance)
			t.Errorf("the code %s is in the log", code)
		}
	}
}

// account is what's saved of the sign-in.
type account struct{ Client, Key, Kid, Token, ID string }

func (p *home) account() (a account) {
	p.t.Helper()
	if err := json.Unmarshal([]byte(p.read(p.file("keys/plex/account.json"))), &a); err != nil {
		p.t.Fatal(err)
	}
	return a
}

// seed is the saved key that Rimokon proves itself with, "" when it isn't signed in.
func (p *home) seed() string {
	b, err := os.ReadFile(p.file("keys/plex/account.json"))
	if err != nil {
		return ""
	}
	var a account
	json.Unmarshal(b, &a)
	return a.Key
}
