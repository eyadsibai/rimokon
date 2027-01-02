//go:build linux || darwin

package plex

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	sim "github.com/eyadsibai/rimokon/core/internal/sim/plex"
)

// atHome is a scratch home whose plex.tv is a simulated one.
func atHome(t *testing.T) *sim.Cloud {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	cloud := sim.StartCloud(t)
	t.Setenv(naming.Variable("RIMOKON_TEST_PLEX_URL"), cloud.URL())
	return cloud
}

// signIn signs in as the viewer, and keeps it.
func signIn(t *testing.T, cloud *sim.Cloud) *Account {
	t.Helper()
	cloud.LinkAtOnce(cloud.Viewer)
	defer cloud.LinkAtOnce(nil)
	s, err := Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	a, _, err := s.Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	return a
}

// wantError is an error with this in it, and nothing of plex.tv's address, a code's proof or a token.
func wantError(t *testing.T, err error, text string, cloud *sim.Cloud) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), text) {
		t.Errorf("the error is %v, want %q in it", err, text)
		return
	}
	said := err.Error()
	if e := (*Error)(nil); errors.As(err, &e) {
		said += " " + e.ForLog()
	}
	for _, secret := range append(cloud.Secrets(), cloud.URL(), "deviceJWT", "eyJ") {
		if strings.Contains(said, secret) {
			t.Errorf("the error has a secret or an address in it: %s", said)
		}
	}
}

func TestSigningIn(t *testing.T) {
	cloud := atHome(t)
	if _, err := Load(); !errors.Is(err, ErrSignedOut) {
		t.Errorf("without a sign-in, Load says %v", err)
	}
	s, err := Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if left := time.Until(s.Until); len(s.Code) != 4 || left < 10*time.Minute || left > 15*time.Minute {
		t.Errorf("the code is %q, for %s", s.Code, left)
	}
	done := make(chan error, 1)
	go func() {
		a, name, err := s.Wait(t.Context())
		if err == nil && (name != "viewer" || a.ID != "1001" || !strings.HasPrefix(a.Token, "eyJ")) {
			err = errors.New("signed in as " + name + ", " + a.ID)
		}
		if err == nil {
			err = a.Save()
		}
		done <- err
	}()
	for !slices.Contains(cloud.Paths(), "/api/v2/pins/564964751") { // it asks before anybody has typed the code
		time.Sleep(time.Millisecond)
	}
	if !cloud.Link(s.Code) {
		t.Fatal("plex.tv doesn't know the code")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	a, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(file()); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the sign-in's file is %v (%v)", st.Mode(), err)
	}
	for _, r := range cloud.Asked() {
		if got := r.Header; got.Get("X-Plex-Product") != "Rimokon" || got.Get("X-Plex-Client-Identifier") != a.Client || got.Get("X-Plex-Device-Name") != "Rimokon" {
			t.Errorf("%s was asked by %q", r.Path, got)
		}
		if strings.Contains(r.Query.Encode(), a.Token) {
			t.Errorf("%s has the token in its address", r.Path)
		}
	}
	if gone, err := Forget(); !gone || err != nil {
		t.Errorf("Forget: %v, %v", gone, err)
	}
	if _, err := os.Stat(filepath.Dir(file())); !os.IsNotExist(err) {
		t.Errorf("its folder is still there (%v)", err)
	}
	if gone, err := Forget(); gone || err != nil {
		t.Errorf("Forget again: %v, %v", gone, err)
	}
}

func TestACodeThatComesToNothing(t *testing.T) {
	cloud := atHome(t)
	begin := func() *SignIn {
		t.Helper()
		s, err := Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := begin()
	cloud.Expire()
	_, _, err := s.Wait(t.Context())
	wantError(t, err, "nobody linked the code in time", cloud)

	s = begin()
	s.Until = time.Now() // as plex.tv keeps a code longer than it says
	_, _, err = s.Wait(t.Context())
	wantError(t, err, "nobody linked the code in time", cloud)

	s = begin()
	stopped, stop := context.WithCancel(t.Context())
	stop()
	if _, _, err = s.Wait(stopped); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped, Wait says %v", err)
	}

	for status, want := range map[int]string{422: "clock", 403: "refused the sign-in"} {
		s = begin()
		at := "/api/v2/pins/" + string(s.id)
		cloud.Say(at, sim.Fault{Status: status})
		_, _, err = s.Wait(t.Context())
		wantError(t, err, want, cloud)
	}
	for fault, want := range map[*sim.Fault]string{{Status: 429}: "too many questions", {Status: 500}: "HTTP 500", {Cut: true}: "can't reach plex.tv",
		{Body: "<html>"}: "something else", {Body: `{"id": 1}`}: "gave no code", {Status: 302, Redirect: "http://127.0.0.1:1/"}: "HTTP 302"} {
		cloud.Say("/api/v2/pins", *fault)
		_, err := Begin(t.Context())
		wantError(t, err, want, cloud)
	}
	if _, err := Load(); !errors.Is(err, ErrSignedOut) {
		t.Errorf("something was saved: %v", err)
	}
	cloud.Close()
	_, err = Begin(t.Context())
	wantError(t, err, "can't reach plex.tv", cloud)
}

// What goes wrong for a moment while it waits is no end: the person is still typing.
func TestPlexHicksWhileItWaits(t *testing.T) {
	cloud := atHome(t)
	s, err := Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	cloud.Link(s.Code)
	cloud.Say("/api/v2/pins/"+string(s.id), sim.Fault{Status: 503, Times: 1})
	cloud.Say("/api/v2/user", sim.Fault{Status: 503}) // whose it is can't be said: no reason to start over
	a, name, err := s.Wait(t.Context())
	if err != nil || name != "" || a.ID != "" || !strings.HasPrefix(a.Token, "eyJ") {
		t.Errorf("signed in as %q, %q: %v", name, a.ID, err)
	}
}

// A token of the old sort, which never ends, is exchanged for one that does.
func TestTheOldSortOfTokenIsExchanged(t *testing.T) {
	cloud := atHome(t)
	cloud.OldTokens()
	a := signIn(t, cloud)
	if !strings.HasPrefix(a.Token, "eyJ") {
		t.Fatal("it kept the old sort of token")
	}
	if _, err := a.Servers(t.Context()); err != nil {
		t.Error(err)
	}
	cloud.Say("/api/v2/auth/jwk", sim.Fault{Status: 400})
	cloud.LinkAtOnce(cloud.Viewer)
	s, err := Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = s.Wait(t.Context())
	wantError(t, err, "old sort of sign-in", cloud)
}

func TestTheTokenIsRenewed(t *testing.T) {
	cloud := atHome(t)
	a := signIn(t, cloud)
	first := a.Token
	cloud.TokensExpire()
	other, err := Load() // another command, at the same time
	if err != nil {
		t.Fatal(err)
	}
	cloud.Forget()
	errs := make(chan error, 2)
	for _, one := range []*Account{a, other} {
		go func() { _, err := one.Servers(t.Context()); errs <- err }()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	saved, err := Load()
	if err != nil || a.Token == first || a.Token != other.Token || a.Token != saved.Token {
		t.Errorf("the token wasn't renewed once for all (%v)", err)
	}
	if n := strings.Count(strings.Join(cloud.Paths(), "\n"), "/api/v2/auth/token"); n != 1 {
		t.Errorf("it was exchanged %d times", n)
	}

	// Before it's a week old it's exchanged without being refused first
	a.Since = time.Now().Add(-fresh - time.Hour)
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	cloud.Forget()
	if _, err := a.Servers(t.Context()); err != nil || cloud.Paths()[0] != "/api/v2/auth/nonce" || time.Since(a.Since) > time.Minute {
		t.Errorf("an old token: %v, %q", err, cloud.Paths())
	}
	// And when that doesn't work, it's still used
	a.Since = time.Now().Add(-fresh - time.Hour)
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	cloud.Say("/api/v2/auth/nonce", sim.Fault{Status: 500})
	if _, err := a.Servers(t.Context()); err != nil {
		t.Errorf("a token that's still good wasn't used: %v", err)
	}
	cloud.Mend("/api/v2/auth/nonce")

	cloud.Revoke() // the person took Rimokon off the account's devices
	_, err = a.Servers(t.Context())
	wantError(t, err, "Plex ended Rimokon's sign-in; sign in again with: rimokon plex login", cloud)
	if _, err := Forget(); err != nil {
		t.Fatal(err)
	}
	if _, err = a.Servers(t.Context()); !errors.Is(err, ErrSignedOut) {
		t.Errorf("signed out meanwhile: %v", err)
	}
}

func TestADamagedSignIn(t *testing.T) {
	atHome(t)
	for _, text := range []string{"", "{", `{"client": "x", "token": "y"}`} {
		if err := config.WritePrivate(file(), []byte(text)); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "sign in again") {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func TestTheServers(t *testing.T) {
	cloud := atHome(t)
	home := cloud.Server(sim.ServerOptions{Name: "Home", Owner: cloud.Viewer})
	twin := cloud.Server(sim.ServerOptions{Name: "Home", ID: "zzz"})
	cinema := cloud.Server(sim.ServerOptions{Name: "Sam's Cinema \x1b[31m(4K)"})
	gone := cloud.Server(sim.ServerOptions{Name: "Attic"})
	gone.Close()
	other := cloud.Server(sim.ServerOptions{Name: "Not shared"})
	other.Unshare(cloud.Viewer)
	a := signIn(t, cloud)
	all, err := a.Servers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range all {
		got = append(got, strings.Join([]string{s.Alias, s.Name, s.Owner, map[bool]string{true: "own"}[s.Owned], map[bool]string{true: "away"}[s.Away]}, "|"))
	}
	want := []string{"home|Home||own|", "home_2|Home|somebody||", "sams_cinema_31m_4k|Sam's Cinema [31m(4K)|somebody||", "attic|Attic|somebody||away"}
	if !slices.Equal(got, want) {
		t.Errorf("the servers are %q, want %q", got, want)
	}
	for want, id := range map[string]string{"home": home.ID(), "home_2": twin.ID(), "sam": cinema.ID()} {
		if s, err := Pick(all, want); err != nil || s.ID != id || s.Token == "" {
			t.Errorf("Pick(%s) is %s, %v", want, s.Name, err)
		}
	}
	for _, want := range []string{"", "barn"} {
		if _, err := Pick(all, want); err == nil || !strings.Contains(err.Error(), "home_2") || !err.(*Error).Wrong {
			t.Errorf("Pick(%q) says %v", want, err)
		}
	}
	if s, err := Pick(all[:1], ""); err != nil || s.ID != home.ID() {
		t.Errorf("the only one isn't picked: %v", err)
	}
	if _, err := Pick(nil, ""); err == nil || !strings.Contains(err.Error(), "no server") {
		t.Errorf("no server at all: %v", err)
	}
	if b, _ := json.Marshal(all[0].String()); strings.Contains(string(b), all[0].Token) {
		t.Error("a server printed shows its token")
	}
}

// Where a server is: in the home before elsewhere, and Plex's relay last; only where it's really that server, and only
// over an address that a token may be sent to.
func TestReachingAServer(t *testing.T) {
	cloud := atHome(t)
	home, other := cloud.Server(sim.ServerOptions{Name: "Home"}), cloud.Server(sim.ServerOptions{Name: "Other"})
	a := signIn(t, cloud)
	near := sim.At(home.URL())
	far := near
	far.Local = false
	relay := far
	relay.Relay = true
	named := sim.At(strings.Replace(home.URL(), "127.0.0.1", "localhost", 1))
	dead, wrong, open := sim.At("http://127.0.0.1:1"), sim.At(other.URL()), sim.At("http://192.0.2.7:32400")
	reach := func() (string, error) {
		t.Helper()
		all, err := a.Servers(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		s, err := Pick(all, "home")
		if err != nil {
			t.Fatal(err)
		}
		at, _, err := s.Reach(t.Context())
		return at, err
	}
	for _, c := range []struct {
		name string
		at   []sim.Connection
		want string
	}{
		{"the only one", []sim.Connection{near}, home.URL()},
		{"one in the home after a dead one and another's", []sim.Connection{dead, wrong, open, near}, home.URL()},
		{"one in the home, though one outside is first", []sim.Connection{{URI: home.URL()}, named}, named.URI},
		{"outside, when the one in the home is dead", []sim.Connection{dead, far}, home.URL()},
		{"the relay, when nothing else answers", []sim.Connection{dead, relay}, home.URL()},
	} {
		home.Listed(c.at...)
		if at, err := reach(); err != nil || at != c.want {
			t.Errorf("%s: %q (%v), want %q", c.name, at, err, c.want)
		}
	}
	home.Listed(relay, named)
	if at, err := reach(); err != nil || at != named.URI {
		t.Errorf("with the relay and a way in the home: %q, %v", at, err)
	}
	home.Listed(dead, wrong)
	_, err := reach()
	wantError(t, err, "Home doesn't answer at any address", cloud)
	home.Listed(open)
	_, err = reach()
	wantError(t, err, "only without encryption", cloud)
	home.Listed(near)
	home.Close()
	_, err = reach()
	wantError(t, err, "is it on?", cloud)
	for _, s := range []*sim.Server{home, other} {
		for _, r := range s.Asked() {
			if r.Header.Get("X-Plex-Token") != "" || r.Path != "/identity" {
				t.Errorf("a server was asked %s with the token %q before it was known to be the right one", r.Path, r.Header.Get("X-Plex-Token"))
			}
		}
	}
}

func TestWhereATokenMayGo(t *testing.T) {
	for address, want := range map[string]string{"https://10-0-0-5.abc.plex.direct:32400/": "https://10-0-0-5.abc.plex.direct:32400",
		"https://plex.example.com/library": "https://plex.example.com/library", "http://127.0.0.1:32400": "http://127.0.0.1:32400",
		"http://localhost:32400": "http://localhost:32400", "http://[::1]:32400": "http://[::1]:32400",
		"http://192.168.1.10:32400": "", "http://plex.local:32400": "", "ftp://127.0.0.1": "", "https://": "", "": "", "https://u:p@h": "",
		"https://h/?x=1": "", "https://h/#x": "", "https://h /": "", "http://127.0.0.1.example.com": ""} {
		if at, ok := MaySend(address); ok != (want != "") || ok && at != want {
			t.Errorf("MaySend(%q) is %q, %v, want %q", address, at, ok, want)
		}
	}
}

// A plex.direct name has its address in it, so no router has to answer for it.
func TestAPlexDirectName(t *testing.T) {
	for addr, want := range map[string]string{
		"192-168-1-10.625d406a00ac415b978ddb368c0d1289.plex.direct:32400": "192.168.1.10:32400",
		"1-2-3-4.625D406A00AC415B978DDB368C0D1289.Plex.Direct:443":        "1.2.3.4:443",
		"1-2-3-400.625d406a00ac415b978ddb368c0d1289.plex.direct:443":      "1-2-3-400.625d406a00ac415b978ddb368c0d1289.plex.direct:443",
		"1-2-3-4.625d.plex.direct.example.com:443":                        "1-2-3-4.625d.plex.direct.example.com:443",
		"2001-db8--7.625d406a00ac415b978ddb368c0d1289.plex.direct:32400":  "2001-db8--7.625d406a00ac415b978ddb368c0d1289.plex.direct:32400",
		"plex.direct:443": "plex.direct:443", "den.local:32400": "den.local:32400",
	} {
		if got := direct(addr); got != want {
			t.Errorf("direct(%s) is %s, want %s", addr, got, want)
		}
	}
	// The name still counts for the certificate: this one is for another
	ca := sim.NewCA(t)
	cloud := atHome(t)
	s := cloud.Server(sim.ServerOptions{Name: "Home", CA: ca})
	_, port, _ := strings.Cut(strings.TrimPrefix(s.URL(), "https://"), ":")
	resp, err := client(time.Second).Get("https://127-0-0-1.625d406a00ac415b978ddb368c0d1289.plex.direct:" + port + "/identity")
	if err == nil {
		resp.Body.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("a certificate that isn't the server's: %v", err)
	}
}

// Only a test may have another plex.tv, and only on this computer.
func TestAnotherPlexTV(t *testing.T) {
	for address, off := range map[string]string{"http://192.0.2.1:80": "1", "http://plex.example.com": "1", "http://127.0.0.1:1": ""} {
		t.Setenv(naming.Variable("RIMOKON_TEST_PLEX_URL"), address)
		t.Setenv(naming.Variable("RIMOKON_NO_DISCOVERY"), off)
		if _, err := Begin(t.Context()); err == nil || !strings.Contains(err.Error(), "own tests") {
			t.Errorf("%s with RIMOKON_NO_DISCOVERY=%s: %v", address, off, err)
		}
	}
	t.Setenv(naming.Variable("RIMOKON_TEST_PLEX_URL"), "")
	if s, err := where(); err != nil || s != (service{"https://clients.plex.tv", "https://plex.tv"}) {
		t.Errorf("plex.tv is at %v, %v", s, err)
	}
	if http.StatusText(498) != "" {
		t.Error("498 has a name now: say it in over()")
	}
}
