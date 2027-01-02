package plex

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
)

// LinkPage is where a person types the code.
const LinkPage = "https://plex.tv/link"

const (
	between  = time.Second      // the questions whether the code is linked ("once per second")
	codeLife = 15 * time.Minute // a code's, when plex.tv doesn't say
)

// SignIn is one that waits for the person.
type SignIn struct {
	Code  string    // what they type at LinkPage
	Until time.Time // how long it's good

	account *Account
	id      loose
}

var codeText = lazy.Pattern(`^[0-9A-Za-z]{1,40}$`)

// Begin gets a code from plex.tv. Nothing is saved yet.
func Begin(ctx context.Context) (*SignIn, error) {
	s, err := where()
	if err != nil {
		return nil, err
	}
	a, err := newAccount()
	if err != nil {
		return nil, err
	}
	var got struct {
		ID        loose
		Code      string
		ExpiresIn float64 // (not in the documentation)
	}
	// Not "strong": that's a long code, for a link that a program opens by itself
	if err := ask(ctx, http.MethodPost, s.clients+"/api/v2/pins", a.Client, "", map[string]any{"jwk": a.jwk(), "strong": false}, &got); err != nil {
		return nil, busy(err)
	}
	if got.ID == "" || !codeText.MatchString(got.Code) {
		return nil, fail("plex.tv gave no code")
	}
	life := codeLife
	if got.ExpiresIn > 0 && got.ExpiresIn < 86400 {
		life = time.Duration(got.ExpiresIn * float64(time.Second))
	}
	return &SignIn{Code: got.Code, Until: time.Now().Add(life), account: a, id: got.ID}, nil
}

// busy says what to do when plex.tv has had enough questions.
func busy(err error) error {
	var e *Error
	if errors.As(err, &e) && e.Status == http.StatusTooManyRequests {
		return &Error{Status: e.Status, Msg: "plex.tv has had too many questions from here; try again in a few minutes"}
	}
	return err
}

// Wait waits until the person has linked the code, for the account and what it's called. It isn't saved. An answer that
// doesn't come is asked for again: only the code's end is the end.
func (s *SignIn) Wait(ctx context.Context) (a *Account, name string, err error) {
	waits, cancel := context.WithDeadline(ctx, s.Until)
	defer cancel()
	for {
		token, err := s.linked(waits)
		if refused(err) {
			return nil, "", s.ended(err)
		}
		if token != "" {
			s.account.Token, s.account.Since = token, time.Now()
			name, err = s.finish(ctx)
			return s.account, name, err
		}
		pause := between
		if e := (*Error)(nil); errors.As(err, &e) && e.Status == http.StatusTooManyRequests {
			pause = 5 * between
		}
		select {
		case <-waits.Done():
			if ctx.Err() != nil {
				return nil, "", ctx.Err()
			}
			if err != nil && !errors.Is(err, context.DeadlineExceeded) { // it's been like that for a while
				return nil, "", err
			}
			return nil, "", errTooLate
		case <-time.After(pause):
		}
	}
}

var errTooLate = fail("nobody linked the code in time; try again with: rimokon plex login")

// ended is why a code is over before its time.
func (s *SignIn) ended(err error) error {
	var e *Error
	errors.As(err, &e)
	switch e.Status {
	case http.StatusNotFound, http.StatusGone:
		return errTooLate
	case http.StatusUnprocessableEntity:
		return &Error{Status: e.Status, Msg: "plex.tv didn't accept Rimokon's proof; is this computer's clock right? Then try again with: rimokon plex login"}
	}
	return &Error{Status: e.Status, Msg: "plex.tv refused the sign-in (" + e.Msg + "); try again with: rimokon plex login"}
}

// linked asks once: no token while nobody has linked the code. Each question has the proof with it. Plex's people say in
// their forum that the first answer after the link gives an old sort of token, without a word, when it doesn't.
func (s *SignIn) linked(ctx context.Context) (token string, err error) {
	at, err := where()
	if err != nil {
		return "", err
	}
	proof, err := s.account.proof(nil)
	if err != nil {
		return "", err
	}
	var got struct{ AuthToken *string }
	err = ask(ctx, http.MethodGet, at.clients+"/api/v2/pins/"+url.PathEscape(string(s.id))+"?deviceJWT="+url.QueryEscape(proof), s.account.Client, "", nil, &got)
	if err != nil || got.AuthToken == nil {
		return "", err
	}
	rimokonlog.NoteSecret(*got.AuthToken)
	return *got.AuthToken, nil
}

// finish sees to it that the token is one that ends by itself, and whose it is.
func (s *SignIn) finish(ctx context.Context) (name string, err error) {
	a := s.account
	if !strings.HasPrefix(a.Token, "eyJ") {
		// The old sort, which never ends. The documentation has a way from it to the new one: the key is registered
		// with it, and it ends with the first exchange
		at, err := where()
		if err != nil {
			return "", err
		}
		var nothing any
		err = ask(ctx, http.MethodPost, at.clients+"/api/v2/auth/jwk", a.Client, a.Token, map[string]any{"jwk": a.jwk()}, &nothing)
		if err == nil {
			err = a.exchange(ctx)
		}
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", fail("plex.tv gave an old sort of sign-in, which Rimokon doesn't keep; try again with: rimokon plex login")
		}
	}
	if name, err = a.whose(ctx); err != nil {
		return "", err
	}
	return discover.Clean(name), nil
}
