//go:build linux || darwin

package plex

import (
	"cmp"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// How long things last at plex.tv. The first is documented; the code's own life is an ASSUMPTION, as the
// documentation only says that a short code lives "much shorter" than a long one.
const (
	nonceLife = 5 * time.Minute
	codeLife  = 15 * time.Minute
)

// Account is one at plex.tv.
type Account struct {
	ID   int
	Name string
}

// Cloud is plex.tv.
type Cloud struct {
	*front
	// Viewer is the account that a code is linked with, when a test doesn't say which.
	Viewer *Account

	t      testing.TB
	server simkit.Server
	url    string
	signs  ed25519.PrivateKey
	ca     *CA

	mu      sync.Mutex
	pins    map[int]*pin
	devices map[string]device   // by the client's id: the key that it signs with
	signed  map[string]*Account // by the client's id: who is signed in there
	tokens  map[string]*grant   // the accounts' tokens
	given   []string            // every one of them that it ever gave
	nonces  map[string]time.Time
	servers []*Server
	players []*Player
	atOnce  *Account // whoever links every code as soon as it's made
	older   bool     // a code gives a token of the old sort
	count   int
}

// pin is a code that was asked for.
type pin struct {
	id           int
	code, client string
	key          device
	until        time.Time
	account      *Account // who linked it
	token        string   // what came of it
}

// device is the key that a client signs with.
type device struct {
	kid string
	key ed25519.PublicKey
}

// grant is an account's token.
type grant struct {
	account *Account
	client  string
	expired bool // it must be exchanged for a new one
}

// CloudOptions are what a test may want otherwise.
type CloudOptions struct {
	CA *CA // it speaks https, with a certificate of this authority's
}

// StartCloud starts a plex.tv of the test's own, until the test ends.
func StartCloud(t testing.TB, opts ...CloudOptions) *Cloud {
	t.Helper()
	_, signs, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &Cloud{front: newFront(), Viewer: &Account{ID: 1001, Name: "viewer"}, t: t, signs: signs, pins: map[int]*pin{},
		devices: map[string]device{}, signed: map[string]*Account{}, tokens: map[string]*grant{}, nonces: map[string]time.Time{}, count: 564964750}
	for _, o := range opts {
		c.ca = o.CA
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v2/pins", c.newPin)
	mux.HandleFunc("GET /api/v2/pins/{id}", c.pin)
	mux.HandleFunc("GET /api/v2/auth/nonce", c.nonce)
	mux.HandleFunc("POST /api/v2/auth/token", c.exchange)
	mux.HandleFunc("POST /api/v2/auth/jwk", c.register)
	mux.HandleFunc("GET /api/v2/user", c.user)
	mux.HandleFunc("GET /api/v2/resources", c.resources)
	c.url = serve(t, &c.server, "127.0.0.1", 0, c.ca, c.handler(mux.ServeHTTP))
	t.Cleanup(func() { c.end(); c.server.Close() })
	return c
}

// URL is its address.
func (c *Cloud) URL() string { return c.url }

// Close takes it off the network.
func (c *Cloud) Close() { c.server.Stop() }

// failure is an error as plex.tv says it: the statuses are documented, the body is an ASSUMPTION.
func failure(w http.ResponseWriter, status, code int, message string) {
	reply(w, status, object{"errors": []object{{"code": code, "message": message, "status": status}}})
}

// ---------- the code ----------

func (c *Cloud) newPin(w http.ResponseWriter, r *http.Request) {
	client := r.Header.Get("X-Plex-Client-Identifier")
	if client == "" {
		failure(w, http.StatusBadRequest, 1000, "X-Plex-Client-Identifier is missing")
		return
	}
	var asked struct {
		JWK    *jwk
		Strong bool
	}
	if json.NewDecoder(r.Body).Decode(&asked) != nil {
		failure(w, http.StatusBadRequest, 1000, "Bad Request")
		return
	}
	p := &pin{client: client, until: time.Now().Add(codeLife)}
	if asked.JWK != nil {
		var ok bool
		if p.key, ok = asked.JWK.device(); !ok {
			failure(w, http.StatusBadRequest, 1000, "Bad Request")
			return
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.taken(client, p.key) {
		failure(w, http.StatusUnprocessableEntity, 1000, "Thumbprint has already been taken")
		return
	}
	c.count++
	p.id, p.code = c.count, word(4)
	if asked.Strong {
		p.code = strings.ToLower(word(25))
	}
	c.pins[p.id] = p
	p.account = c.atOnce
	// The id and the code are documented; the rest of the answer is an ASSUMPTION, which Rimokon doesn't need
	reply(w, http.StatusCreated, object{"id": p.id, "code": p.code, "product": r.Header.Get("X-Plex-Product"), "trusted": false,
		"clientIdentifier": client, "expiresIn": int(codeLife.Seconds()), "expiresAt": p.until.UTC().Format(time.RFC3339), "authToken": nil})
}

// jwk is a client's public key, as it's sent.
type jwk struct{ Kty, Crv, X, Kid, Alg string }

func (k jwk) device() (device, bool) {
	x, err := base64.RawURLEncoding.DecodeString(k.X)
	return device{k.Kid, x}, err == nil && len(x) == ed25519.PublicKeySize && k.Kty == "OKP" && k.Crv == "Ed25519" && k.Alg == "EdDSA" && k.Kid != ""
}

// taken says whether another client has the key.
func (c *Cloud) taken(client string, key device) bool {
	for other, d := range c.devices {
		if other != client && key.kid != "" && (d.kid == key.kid || d.key.Equal(key.key)) {
			return true
		}
	}
	return false
}

// pin says whether the code was linked. The token comes with the answer: the new sort when the client proves
// that it has the key it came with, or else the old sort, without a word (Plex's own people say so in the forum).
func (c *Cloud) pin(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.pins[id]
	if p == nil || time.Now().After(p.until) || p.client != r.Header.Get("X-Plex-Client-Identifier") {
		failure(w, http.StatusNotFound, 1020, "Code not found or expired") // ASSUMPTION: the status
		return
	}
	if p.account != nil && p.token == "" {
		p.token = word(20)
		if proof := r.URL.Query().Get("deviceJWT"); p.key.kid != "" && proof != "" && !c.older {
			if _, _, err := p.key.check(proof, p.client); err != nil {
				failure(w, http.StatusUnprocessableEntity, 1000, err.Error())
				return
			}
			p.token = c.token(p.account, p.client)
			c.devices[p.client] = p.key
		}
		c.signed[p.client] = p.account
		c.gives(p.token, p.account, p.client)
	}
	token := any(nil)
	if p.token != "" {
		token = p.token
	}
	reply(w, http.StatusOK, object{"id": p.id, "code": p.code, "clientIdentifier": p.client, "authToken": token})
}

// Link is a person who types the code at plex.tv/link, signed in as Viewer: false when it isn't one.
func (c *Cloud) Link(code string) bool { return c.LinkAs(code, c.Viewer) }

// LinkAs is Link for another account.
func (c *Cloud) LinkAs(code string, who *Account) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, p := range c.pins {
		if strings.EqualFold(p.code, code) && p.account == nil && time.Now().Before(p.until) {
			p.account = who
			return true
		}
	}
	return false
}

// LinkAtOnce has who link each code from now on as soon as it's made; nil: nobody does.
func (c *Cloud) LinkAtOnce(who *Account) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.atOnce = who
}

// OldTokens has each code give a token of the old sort, whatever the client proves.
func (c *Cloud) OldTokens() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.older = true
}

// Expire ends the codes that weren't linked.
func (c *Cloud) Expire() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, p := range c.pins {
		if p.account == nil {
			p.until = time.Time{}
		}
	}
}

// Codes are those asked for, in order.
func (c *Cloud) Codes() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var all []*pin
	for _, p := range c.pins {
		all = append(all, p)
	}
	slices.SortFunc(all, func(a, b *pin) int { return cmp.Compare(a.id, b.id) })
	var codes []string
	for _, p := range all {
		codes = append(codes, p.code)
	}
	return codes
}

// ---------- the account's token ----------

func (c *Cloud) nonce(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Plex-Client-Identifier") == "" {
		failure(w, http.StatusBadRequest, 1000, "X-Plex-Client-Identifier is missing")
		return
	}
	n := simkit.UUID(word(30))
	c.mu.Lock()
	c.nonces[n] = time.Now().Add(nonceLife)
	c.mu.Unlock()
	reply(w, http.StatusOK, object{"nonce": n})
}

func (c *Cloud) exchange(w http.ResponseWriter, r *http.Request) {
	var asked struct{ JWT string }
	client := r.Header.Get("X-Plex-Client-Identifier")
	if json.NewDecoder(r.Body).Decode(&asked) != nil || asked.JWT == "" || client == "" {
		failure(w, http.StatusBadRequest, 1000, "Bad Request")
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	nonce, scope, err := c.devices[client].check(asked.JWT, client)
	switch until, ok := c.nonces[nonce]; {
	case err != nil:
		failure(w, http.StatusUnprocessableEntity, 1000, err.Error())
		return
	case !ok || time.Now().After(until) || scope == "":
		failure(w, http.StatusUnprocessableEntity, 1000, "Nonce is invalid")
		return
	}
	delete(c.nonces, nonce)
	for token, g := range c.tokens { // those before it are over, one of the old sort too
		if g.client == client {
			delete(c.tokens, token)
		}
	}
	fresh := c.token(c.signed[client], client)
	c.gives(fresh, c.signed[client], client)
	reply(w, http.StatusOK, object{"auth_token": fresh})
}

// register gives a client that has a token of the old sort a key: "For Existing Apps" in the documentation.
func (c *Cloud) register(w http.ResponseWriter, r *http.Request) {
	who := c.signedIn(w, r)
	if who == nil {
		return
	}
	var asked struct{ JWK jwk }
	client := r.Header.Get("X-Plex-Client-Identifier")
	if json.NewDecoder(r.Body).Decode(&asked) != nil || client == "" {
		failure(w, http.StatusBadRequest, 1000, "Bad Request")
		return
	}
	key, ok := asked.JWK.device()
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case !ok:
		failure(w, http.StatusBadRequest, 1000, "Bad Request")
	case c.taken(client, key):
		failure(w, http.StatusUnprocessableEntity, 1000, "Thumbprint has already been taken")
	default:
		c.devices[client], c.signed[client] = key, who
		reply(w, http.StatusCreated, object{}) // ASSUMPTION: the answer
	}
}

// check is what a client's own proof says, once its signature is good: the documentation's fields.
func (d device) check(proof, client string) (nonce, scope string, err error) {
	parts := strings.Split(proof, ".")
	if len(parts) != 3 {
		return "", "", errors.New("JWT structure is invalid")
	}
	var header struct{ Kid, Alg, Typ string }
	var claims struct {
		Nonce, Scope, Aud, Iss string
		Iat, Exp               int64
	}
	for i, to := range []any{&header, &claims} {
		b, err := base64.RawURLEncoding.DecodeString(parts[i])
		if err != nil || json.Unmarshal(b, to) != nil {
			return "", "", errors.New("JWT structure is invalid")
		}
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	now := time.Now().Unix()
	switch {
	case err != nil || d.kid == "" || header.Kid != d.kid || header.Alg != "EdDSA" ||
		!ed25519.Verify(d.key, []byte(parts[0]+"."+parts[1]), signature):
		return "", "", errors.New("Signature verification failed")
	case claims.Aud != "plex.tv" || claims.Iss != client:
		return "", "", errors.New("JWT claims are invalid")
	case claims.Iat > now+60 || claims.Exp <= now:
		return "", "", errors.New("JWT has expired")
	}
	return claims.Nonce, claims.Scope, nil
}

// token is one of the new sort: one that starts with eyJ, as Plex's people say. What's in it is an
// ASSUMPTION, which Rimokon doesn't read.
func (c *Cloud) token(who *Account, client string) string {
	now := time.Now()
	claims, _ := json.Marshal(object{"aud": []string{"plex.tv", client}, "iss": "plex.tv", "iat": now.Unix(),
		"exp": now.Add(7 * 24 * time.Hour).Unix(), "jti": word(10), "user": object{"id": who.ID}})
	text := base64.RawURLEncoding.EncodeToString([]byte(`{"kid":"plex","typ":"JWT","alg":"EdDSA"}`)) + "." +
		base64.RawURLEncoding.EncodeToString(claims)
	return text + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(c.signs, []byte(text)))
}

func (c *Cloud) gives(token string, who *Account, client string) {
	c.tokens[token], c.given = &grant{account: who, client: client}, append(c.given, token)
}

// TokensExpire is a week later: what was signed in must exchange its token.
func (c *Cloud) TokensExpire() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, g := range c.tokens {
		g.expired = true
	}
}

// Revoke is a person who removes Rimokon from the account's devices: its token and its key are no good, nor
// are the servers' tokens that came with them.
func (c *Cloud) Revoke() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.tokens)
	clear(c.devices)
	clear(c.signed)
	for _, s := range c.servers {
		s.revoke()
	}
}

// Secrets are every token that it or its servers ever gave out: none may be found anywhere else.
func (c *Cloud) Secrets() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	all := slices.Clone(c.given)
	for _, s := range c.servers {
		all = append(all, s.secrets()...)
	}
	return all
}

// signedIn is whose the request's token is; it has answered when there's none.
func (c *Cloud) signedIn(w http.ResponseWriter, r *http.Request) *Account {
	c.mu.Lock()
	g := c.tokens[r.Header.Get("X-Plex-Token")]
	c.mu.Unlock()
	switch {
	case g == nil:
		failure(w, http.StatusUnauthorized, 1001, "User could not be authenticated")
		return nil
	case g.expired:
		failure(w, 498, 1000, "Token Expired")
		return nil
	}
	return g.account
}

func (c *Cloud) user(w http.ResponseWriter, r *http.Request) {
	if who := c.signedIn(w, r); who != nil {
		// ASSUMPTION: the names of the fields; the documentation only says what the status means
		reply(w, http.StatusOK, object{"id": who.ID, "uuid": fmt.Sprintf("%016x", who.ID), "username": who.Name,
			"title": who.Name, "email": who.Name + "@example.com", "friendlyName": who.Name})
	}
}

// ---------- its servers ----------

// resources is the list of what the account can reach. What's in a row is an ASSUMPTION for the JSON: the same
// names are in the XML that Plex's app for Kodi reads, and the documentation has accessToken, local and relay.
func (c *Cloud) resources(w http.ResponseWriter, r *http.Request) {
	who := c.signedIn(w, r)
	if who == nil {
		return
	}
	c.mu.Lock()
	servers, players := slices.Clone(c.servers), slices.Clone(c.players)
	c.mu.Unlock()
	rows := []object{}
	for _, s := range servers {
		token := s.tokenFor(who)
		if token == "" {
			continue
		}
		var at []object
		for _, a := range s.connections() {
			if a.Relay && r.URL.Query().Get("includeRelay") != "1" || a.IPv6 && r.URL.Query().Get("includeIPv6") != "1" ||
				strings.HasPrefix(a.URI, "https:") && r.URL.Query().Get("includeHttps") != "1" {
				continue
			}
			at = append(at, object{"protocol": strings.SplitN(a.URI, ":", 2)[0], "address": a.Address, "port": a.Port, "uri": a.URI,
				"local": a.Local, "relay": a.Relay, "IPv6": a.IPv6})
		}
		rows = append(rows, object{"name": s.opts.Name, "product": "Plex Media Server", "productVersion": version, "platform": "Linux",
			"device": "PC", "clientIdentifier": s.ID(), "provides": "server", "owned": s.opts.Owner == who,
			"sourceTitle": ownerName(s.opts.Owner, who), "accessToken": token, "presence": !s.away(), "httpsRequired": s.opts.CA != nil,
			"publicAddressMatches": true, "connections": at})
	}
	for _, p := range players {
		if p.opts.Account == who {
			rows = append(rows, p.resource())
		}
	}
	reply(w, http.StatusOK, rows)
}

// ownerName is who shares a server: nobody when it's one's own.
func ownerName(owner, who *Account) any {
	switch owner {
	case who:
		return nil
	case nil:
		return "somebody"
	}
	return owner.Name
}

// ---------- the rest ----------

// word is n random characters, as a code or a token has them.
func word(n int) string {
	const from = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, n)
	rand.Read(b)
	for i := range b {
		b[i] = from[int(b[i])%len(from)]
	}
	return string(b)
}
