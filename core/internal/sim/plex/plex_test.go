//go:build linux || darwin

package plex

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/sim/simtest"
)

// remote is what asks: a client with a key of its own.
type remote struct {
	t   *testing.T
	id  string
	key ed25519.PrivateKey
}

func newRemote(t *testing.T) *remote {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &remote{t, "remote-" + word(6), key}
}

// ask asks, for the status and the answer.
func (c *remote) ask(method, address string, headers map[string]string, body any) (int, string) {
	c.t.Helper()
	b, _ := json.Marshal(body)
	r, err := http.NewRequest(method, address, bytes.NewReader(b))
	if err != nil {
		c.t.Fatal(err)
	}
	r.Header.Set("X-Plex-Client-Identifier", c.id)
	r.Header.Set("X-Plex-Device-Name", "Rimokon")
	r.Header.Set("Accept", "application/json")
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	got, err := http.DefaultClient.Do(r)
	if err != nil {
		c.t.Fatal(err)
	}
	defer got.Body.Close()
	all, _ := io.ReadAll(got.Body)
	return got.StatusCode, string(all)
}

// want is ask for an answer in JSON with this status.
func (c *remote) want(status int, method, address string, headers map[string]string, body any) object {
	c.t.Helper()
	code, text := c.ask(method, address, headers, body)
	var o object
	if err := json.Unmarshal([]byte(text), &o); code != status || err != nil {
		c.t.Fatalf("%s %s: HTTP %d (%v), want %d: %s", method, address, code, err, status, text)
	}
	return o
}

// proof is what the client signs.
func (c *remote) proof(more object) string {
	now := time.Now().Unix()
	claims := object{"aud": "plex.tv", "iss": c.id, "iat": now, "exp": now + 60}
	for k, v := range more {
		claims[k] = v
	}
	h, _ := json.Marshal(object{"kid": "k1", "alg": "EdDSA", "typ": "JWT"})
	b, _ := json.Marshal(claims)
	text := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(b)
	return text + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(c.key, []byte(text)))
}

func (c *remote) newCode(cloud *Cloud, strong bool) object {
	c.t.Helper()
	x := base64.RawURLEncoding.EncodeToString(c.key.Public().(ed25519.PublicKey))
	return c.want(http.StatusCreated, "POST", cloud.URL()+"/api/v2/pins", nil, object{"strong": strong,
		"jwk": object{"kty": "OKP", "crv": "Ed25519", "x": x, "kid": "k1", "alg": "EdDSA"}})
}

func (c *remote) signIn(cloud *Cloud) string {
	c.t.Helper()
	pin := c.newCode(cloud, false)
	if !cloud.Link(pin["code"].(string)) {
		c.t.Fatal("the code isn't one")
	}
	got := c.want(http.StatusOK, "GET", fmt.Sprintf("%s/api/v2/pins/%.0f?deviceJWT=%s", cloud.URL(), pin["id"], c.proof(nil)), nil, nil)
	return got["authToken"].(string)
}

// The sign-in, as https://developer.plex.tv/pms/ has it: a code, a person who links it, and a token that must be
// exchanged once it's a week old.
func TestTheSignIn(t *testing.T) {
	t.Parallel()
	cloud, c := StartCloud(t), newRemote(t)
	pin := c.newCode(cloud, false)
	at := fmt.Sprintf("%s/api/v2/pins/%.0f?deviceJWT=%s", cloud.URL(), pin["id"], c.proof(nil))
	if code := pin["code"].(string); len(code) != 4 {
		t.Errorf("a code to type is %q, want 4 characters", code)
	}
	if got := c.want(http.StatusOK, "GET", at, nil, nil); got["authToken"] != nil {
		t.Errorf("a code that nobody linked has a token: %v", got)
	}
	if cloud.Link("NONE") || !cloud.Link(strings.ToLower(pin["code"].(string))) {
		t.Error("Link took a code that isn't one, or not the one that is")
	}
	token, _ := c.want(http.StatusOK, "GET", at, nil, nil)["authToken"].(string)
	if !strings.HasPrefix(token, "eyJ") {
		t.Fatalf("the token is %q, not of the new sort", token)
	}
	with := func(token string) map[string]string { return map[string]string{"X-Plex-Token": token} }
	c.want(http.StatusOK, "GET", cloud.URL()+"/api/v2/user", with(token), nil)
	c.want(http.StatusUnauthorized, "GET", cloud.URL()+"/api/v2/user", with("other"), nil)

	cloud.TokensExpire()
	c.want(498, "GET", cloud.URL()+"/api/v2/user", with(token), nil)
	nonce := c.want(http.StatusOK, "GET", cloud.URL()+"/api/v2/auth/nonce", nil, nil)["nonce"]
	again := object{"jwt": c.proof(object{"nonce": nonce, "scope": "username"})}
	token = c.want(http.StatusOK, "POST", cloud.URL()+"/api/v2/auth/token", nil, again)["auth_token"].(string)
	c.want(http.StatusOK, "GET", cloud.URL()+"/api/v2/user", with(token), nil)
	c.want(http.StatusUnprocessableEntity, "POST", cloud.URL()+"/api/v2/auth/token", nil, again) // a nonce is good once

	cloud.Revoke()
	c.want(http.StatusUnauthorized, "GET", cloud.URL()+"/api/v2/user", with(token), nil)
	nonce = c.want(http.StatusOK, "GET", cloud.URL()+"/api/v2/auth/nonce", nil, nil)["nonce"]
	c.want(http.StatusUnprocessableEntity, "POST", cloud.URL()+"/api/v2/auth/token", nil,
		object{"jwt": c.proof(object{"nonce": nonce, "scope": "username"})})
}

// Without the proof the same code gives an old token, and no word of it: what Plex's people say in the forum.
func TestTheOldSortOfToken(t *testing.T) {
	t.Parallel()
	cloud, c := StartCloud(t), newRemote(t)
	pin := c.newCode(cloud, true)
	cloud.Link(pin["code"].(string))
	got := c.want(http.StatusOK, "GET", fmt.Sprintf("%s/api/v2/pins/%.0f", cloud.URL(), pin["id"]), nil, nil)
	if token, _ := got["authToken"].(string); token == "" || strings.HasPrefix(token, "eyJ") {
		t.Errorf("the token is %q, want one of the old sort", token)
	}
	// Another's proof is no proof
	pin = c.newCode(cloud, true)
	cloud.Link(pin["code"].(string))
	other := newRemote(t)
	other.id = c.id
	c.want(http.StatusUnprocessableEntity, "GET", fmt.Sprintf("%s/api/v2/pins/%.0f?deviceJWT=%s", cloud.URL(), pin["id"], other.proof(nil)), nil, nil)
	// And a code that's over is none
	pin = c.newCode(cloud, true)
	cloud.Expire()
	c.want(http.StatusNotFound, "GET", fmt.Sprintf("%s/api/v2/pins/%.0f", cloud.URL(), pin["id"]), nil, nil)
}

// A server takes the token that the account's list has for it, and no other.
func TestTheServers(t *testing.T) {
	t.Parallel()
	cloud, c := StartCloud(t), newRemote(t)
	home, other := cloud.Server(ServerOptions{Name: "Home"}), cloud.Server(ServerOptions{Name: "Other"})
	other.Unshare(cloud.Viewer)
	home.Add(Item{Key: "1", Title: "Arrival", Length: time.Hour}, Item{Key: "2", Title: "Dune", Length: time.Hour},
		Item{Key: "3", Type: "episode", Show: "Severance", Title: "Half Loop", Season: 1, Number: 2, Length: time.Hour})
	token := c.signIn(cloud)
	code, text := c.ask("GET", cloud.URL()+"/api/v2/resources?includeHttps=1", map[string]string{"X-Plex-Token": token}, nil)
	var rows []struct {
		Name, ClientIdentifier, AccessToken, Provides string
		Connections                                   []struct {
			URI   string
			Local bool
		}
	}
	if err := json.Unmarshal([]byte(text), &rows); code != http.StatusOK || err != nil || len(rows) != 1 || rows[0].ClientIdentifier != home.ID() ||
		rows[0].Connections[0].URI != home.URL() || !rows[0].Connections[0].Local {
		t.Fatalf("the list is HTTP %d (%v): %s", code, err, text)
	}
	c.want(http.StatusOK, "GET", home.URL()+"/identity", nil, nil)
	if code, _ := c.ask("GET", home.URL()+"/", map[string]string{"X-Plex-Token": token}, nil); code != http.StatusUnauthorized {
		t.Errorf("the server took the account's own token (HTTP %d)", code)
	}
	with := map[string]string{"X-Plex-Token": rows[0].AccessToken}
	now := time.Now()
	home.Watched("2", 10*time.Minute, now.Add(-time.Hour))
	home.Watched("1", 20*time.Minute, now.Add(-2*time.Hour))
	home.Next("3", now.Add(-30*time.Minute))
	_, text = c.ask("GET", home.URL()+"/hubs/continueWatching?count=5", with, nil)
	var hubs struct {
		MediaContainer struct {
			Hub []struct {
				HubIdentifier string
				Metadata      []struct {
					RatingKey    string
					ViewOffset   *int
					LastViewedAt *int
				}
			}
		}
	}
	if err := json.Unmarshal([]byte(text), &hubs); err != nil {
		t.Fatalf("%v: %s", err, text)
	}
	var got []string
	for _, h := range hubs.MediaContainer.Hub {
		for _, m := range h.Metadata {
			if h.HubIdentifier == "home.continue" {
				got = append(got, fmt.Sprint(m.RatingKey, " ", m.ViewOffset != nil, " ", m.LastViewedAt != nil))
			}
		}
	}
	if want := []string{"3 false false", "2 true true", "1 true true"}; !slices.Equal(got, want) {
		t.Errorf("Continue Watching is %q, want %q", got, want)
	}
	if code, _ = c.ask("GET", home.URL()+"/status/sessions", with, nil); code != http.StatusForbidden || len(home.OwnersPages()) != 1 {
		t.Errorf("who watches was answered with HTTP %d, and noted %q", code, home.OwnersPages())
	}
}

// A player is found, asked and told as the remote control's page says, at its own address or through its server.
func TestAPlayer(t *testing.T) {
	simtest.Alone(t)
	cloud, c := StartCloud(t), newRemote(t)
	home := cloud.Server(ServerOptions{Name: "Home"})
	home.Add(Item{Key: "1", Title: "Arrival", Length: time.Hour}, Item{Key: "2", Title: "Dune", Length: time.Hour})
	near := StartPlayer(t, PlayerOptions{Host: "127.0.0.1", Name: "Den", Account: cloud.Viewer, Servers: []*Server{home}})
	far := StartPlayer(t, PlayerOptions{Host: "127.0.0.9", Name: "Attic", Account: cloud.Viewer, Servers: []*Server{home}, Behind: home})

	asks, err := net.Dial("udp4", fmt.Sprintf("127.0.0.1:%d", SearchPort))
	if err != nil {
		t.Fatal(err)
	}
	defer asks.Close()
	fmt.Fprint(asks, "M-SEARCH * HTTP/1.1\r\n\r\n")
	asks.SetReadDeadline(time.Now().Add(10 * time.Second))
	heard := make([]byte, 2048)
	n, err := asks.Read(heard)
	if want := fmt.Sprintf("Port: %d\r\n", near.Port()); err != nil || !strings.Contains(string(heard[:n]), want) {
		t.Errorf("a search heard %q (%v), want %q in it", heard[:n], err, want)
	}

	for _, p := range []*Player{near, far} {
		at, to := fmt.Sprintf("http://127.0.0.1:%d", p.Port()), map[string]string{"X-Plex-Target-Client-Identifier": p.ID()}
		if p == far {
			at, to["X-Plex-Token"] = home.URL(), home.Token(cloud.Viewer)
		}
		say := func(path string) (int, string) { t.Helper(); return c.ask("GET", at+path, to, nil) }
		if p == far {
			if code, text := say("/clients"); code != http.StatusOK || !strings.Contains(text, p.ID()) {
				t.Errorf("the server's players are HTTP %d, %s", code, text)
			}
		} else if code, text := say("/resources"); code != http.StatusOK || !strings.Contains(text, `machineIdentifier="`+p.ID()+`"`) {
			t.Errorf("%s: /resources is HTTP %d, %s", p.Name(), code, text)
		}
		film := "/player/playback/playMedia?key=/library/metadata/1&offset=600000&machineIdentifier=" + home.ID() + "&commandID="
		if code, _ := say(film + "1"); code != http.StatusNotAcceptable {
			t.Errorf("%s: a remote that hasn't asked anything yet may command (HTTP %d)", p.Name(), code)
		}
		if code, text := say("/player/timeline/poll?wait=0&commandID=2"); code != http.StatusOK || !strings.Contains(text, `type="video" state="stopped"`) {
			t.Errorf("%s: nothing plays, but it says HTTP %d, %s", p.Name(), code, text)
		}
		if code, text := say(strings.Replace(film, home.ID(), "another", 1) + "3"); code != http.StatusInternalServerError ||
			!strings.Contains(text, "Did not find a server!") {
			t.Errorf("%s: a film on another server is HTTP %d, %s", p.Name(), code, text)
		}
		if code, text := say(film + "4"); code != http.StatusOK {
			t.Errorf("%s: the film is HTTP %d, %s", p.Name(), code, text)
		}
		if state, _, key, from := p.State(); state != "playing" || key != "1" || from < 10*time.Minute || from > 11*time.Minute {
			t.Errorf("%s: %s %s at %s", p.Name(), state, key, from)
		}
		if code, _ := say("/player/playback/pause?commandID=4"); code == http.StatusOK {
			t.Errorf("%s: an old command was done", p.Name())
		}
		if code, _ := say("/player/playback/pause?commandID=5"); code != http.StatusOK {
			t.Errorf("%s: pause is HTTP %d", p.Name(), code)
		}
		state, _, _, where := p.State()
		if state != "paused" || home.Place("1").Milliseconds() != where.Milliseconds() {
			t.Errorf("%s: %s at %s, and the server has it at %s", p.Name(), state, where, home.Place("1"))
		}
		if _, text := say("/player/timeline/poll?wait=0&commandID=6"); !strings.Contains(text, `state="paused" time="`+fmt.Sprint(where.Milliseconds())) {
			t.Errorf("%s: paused at %s, but it says %s", p.Name(), where, text)
		}
		// Opened again, nothing plays, and it knows nobody
		p.Close()
		if p == far {
			if code, _ := say("/player/timeline/poll?wait=0&commandID=7"); code != http.StatusNotFound {
				t.Errorf("the server passes on to a player that's closed (HTTP %d)", code)
			}
		} else if to, err := net.Dial("tcp4", strings.TrimPrefix(at, "http://")); err == nil {
			to.Close()
			t.Errorf("%s answers when it's closed", p.Name())
		}
		p.Opens()
		if code, _ := say("/player/playback/play?commandID=8"); code != http.StatusNotAcceptable {
			t.Errorf("%s: a remote that hasn't asked anything since may command (HTTP %d)", p.Name(), code)
		}
		if state, _, _, _ := p.State(); state != "stopped" {
			t.Errorf("%s: %s after it was opened again", p.Name(), state)
		}
	}
}
