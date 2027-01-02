package plex

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
)

// fresh is how long a token is used: plex.tv takes it for seven days.
const fresh = 6 * 24 * time.Hour

// Account is a sign-in, as its file in the keys folder has it.
type Account struct {
	Client string    `json:"client"` // Rimokon's id in the account's list of devices, made for this sign-in
	Key    []byte    `json:"key"`    // the seed of the key that it proves itself with
	Kid    string    `json:"kid"`    // the key's name
	Token  string    `json:"token"`
	Since  time.Time `json:"since"` // when it got the token
	ID     string    `json:"id"`    // whose account it is, in Plex's numbers
}

var (
	// ErrSignedOut is no sign-in at all, and ErrEnded one that Plex no longer takes.
	ErrSignedOut = fail("Rimokon isn't signed in to Plex; sign in with: rimokon plex login")
	ErrEnded     = fail("Plex ended Rimokon's sign-in; sign in again with: rimokon plex login")
)

// Whose is whose sign-in it is: the account, or else this sign-in alone when Plex didn't say.
func (a *Account) Whose() string { return cmp.Or(a.ID, a.Client) }

// file is the account's. It has a folder of its own: the keys of a TV called plex are keys/plex.*, and go with it.
func file() string { return config.SecretFile(filepath.Join("plex", "account.json")) }

// Load is the sign-in that was saved, or ErrSignedOut.
func Load() (*Account, error) {
	data, err := os.ReadFile(file())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrSignedOut
	}
	var a Account
	if err != nil {
		return nil, fail("the Plex sign-in can't be read: %s", config.Describe(err))
	}
	if json.Unmarshal(data, &a) != nil || a.Client == "" || a.Token == "" || len(a.Key) != ed25519.SeedSize {
		return nil, fail("the Plex sign-in can't be read: its file is damaged; sign in again with: rimokon plex login")
	}
	rimokonlog.NoteSecret(a.Token)
	return &a, nil
}

// Save keeps the sign-in, in place of the one before.
func (a *Account) Save() error {
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	if err := config.WritePrivate(file(), append(data, '\n')); err != nil {
		return fail("couldn't save the Plex sign-in: %s", config.Describe(err))
	}
	return nil
}

// Forget removes the sign-in from this computer: false when there was none.
func Forget() (bool, error) {
	err := os.Remove(file())
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fail("couldn't remove the Plex sign-in: %s", config.Describe(err))
	}
	os.Remove(filepath.Dir(file())) // the folder, when nothing else is in it
	return true, nil
}

// Lock has one command at a time change the sign-in and what comes with it.
func Lock(ctx context.Context) (func(), error) {
	wait, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	unlock, err := config.LockState(wait, "plex.lock")
	if err != nil && ctx.Err() == nil {
		return nil, fail("another command is using the Plex sign-in")
	}
	return unlock, err
}

// newAccount is one that isn't signed in yet, with an id and a key of its own. Plex's people say in their forum that a
// sign-in goes wrong when either was used for another one.
func newAccount() (*Account, error) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	random := func() string {
		b := make([]byte, 16)
		rand.Read(b) // it never fails (crypto/rand)
		return hex.EncodeToString(b)
	}
	return &Account{Client: random(), Key: key.Seed(), Kid: random()}, nil
}

// jwk is the public half of the key, as plex.tv takes it.
func (a *Account) jwk() map[string]any {
	public := ed25519.NewKeyFromSeed(a.Key).Public().(ed25519.PublicKey)
	return map[string]any{"kty": "OKP", "crv": "Ed25519", "x": base64.RawURLEncoding.EncodeToString(public), "kid": a.Kid,
		"use": "sig", "alg": "EdDSA"}
}

// proof is signed with the key: that it's this Rimokon which asks. It's good for a few minutes, and a clock that's a
// little off is no matter.
func (a *Account) proof(more map[string]any) (string, error) {
	now := time.Now()
	claims := map[string]any{"aud": "plex.tv", "iss": a.Client, "iat": now.Add(-time.Minute).Unix(), "exp": now.Add(5 * time.Minute).Unix()}
	for k, v := range more {
		claims[k] = v
	}
	text := ""
	for _, part := range []any{map[string]any{"kid": a.Kid, "alg": "EdDSA", "typ": "JWT"}, claims} {
		b, err := json.Marshal(part)
		if err != nil {
			return "", err
		}
		text += base64.RawURLEncoding.EncodeToString(b) + "."
	}
	text = text[:len(text)-1]
	proof := text + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(ed25519.NewKeyFromSeed(a.Key), []byte(text)))
	rimokonlog.NoteSecret(proof)
	return proof, nil
}

// exchange gets a new token for the key, in the three steps that the documentation has: a number that's good once, a
// proof with it, and the token.
func (a *Account) exchange(ctx context.Context) error {
	s, err := where()
	if err != nil {
		return err
	}
	var once struct{ Nonce string }
	if err := ask(ctx, http.MethodGet, s.clients+"/api/v2/auth/nonce", a.Client, "", nil, &once); err != nil {
		return err
	}
	proof, err := a.proof(map[string]any{"nonce": once.Nonce, "scope": "username"})
	if err != nil {
		return err
	}
	var got struct {
		Token string `json:"auth_token"`
	}
	if err := ask(ctx, http.MethodPost, s.clients+"/api/v2/auth/token", a.Client, "", map[string]string{"jwt": proof}, &got); err != nil {
		return err
	}
	if got.Token == "" {
		return fail("plex.tv gave no token")
	}
	rimokonlog.NoteSecret(got.Token)
	a.Token, a.Since = got.Token, time.Now()
	return nil
}

// renew exchanges the token, unless another command has just done that.
func (a *Account) renew(ctx context.Context) error {
	unlock, err := Lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	saved, err := Load()
	if err != nil {
		return err
	}
	if saved.Client != a.Client || saved.Token != a.Token {
		*a = *saved
		return nil
	}
	err = a.exchange(ctx)
	if refused(err) {
		return ErrEnded
	}
	if err != nil {
		return err
	}
	return a.Save()
}

// get asks plex.tv for a page of the account's, with a new token when this one is over.
func (a *Account) get(ctx context.Context, path string, to any) error {
	s, err := where()
	if err != nil {
		return err
	}
	if time.Since(a.Since) > fresh {
		if err := a.renew(ctx); SignedOut(err) || ctx.Err() != nil {
			return err // (any other time this token may still do)
		}
	}
	err = ask(ctx, http.MethodGet, s.clients+path, a.Client, a.Token, nil, to)
	if !over(err) {
		return err
	}
	if err := a.renew(ctx); err != nil {
		return err
	}
	if err = ask(ctx, http.MethodGet, s.clients+path, a.Client, a.Token, nil, to); over(err) {
		return ErrEnded
	}
	return err
}

// whose asks plex.tv whose account a new sign-in is: its number, and its name, which is only shown. That the page has them
// by these names isn't in the documentation, which says only what its status means: so a page without them is no fault.
func (a *Account) whose(ctx context.Context) (name string, err error) {
	s, err := where()
	if err != nil {
		return "", err
	}
	var user struct{ ID, UUID, Username, Title, FriendlyName loose }
	err = ask(ctx, http.MethodGet, s.users+"/api/v2/user", a.Client, a.Token, nil, &user)
	if refused(err) || ctx.Err() != nil {
		return "", cmp.Or(ctx.Err(), err)
	}
	a.ID = string(cmp.Or(user.ID, user.UUID))
	return string(cmp.Or(user.FriendlyName, user.Title, user.Username)), nil
}

// loose is a text or a number of an answer, as text; "" for anything else.
type loose string

func (l *loose) UnmarshalJSON(b []byte) error {
	var n json.Number
	if err := json.Unmarshal(b, (*string)(l)); err != nil {
		if json.Unmarshal(b, &n) != nil {
			n = ""
		}
		*l = loose(n)
	}
	return nil
}
