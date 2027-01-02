// Package plex is a person's Plex account, and Plex's app on their TVs: signing in with a code, so that no password is
// typed here; the servers that the account can reach; and the app's remote control.
//
// What it says to whom is from Plex's own pages: https://developer.plex.tv/pms/ for plex.tv and the servers, and
// https://github.com/plexinc/plex-media-player/wiki/Remote-control-API for the app. What those don't say, and is only
// known from elsewhere or supposed, its comments name; internal/sim/plex marks the same.
//
// The account's token goes to plex.tv, and a server's token to that server: in a header, over https or within this
// computer, and never to a TV. None is in an error, a log or an address.
package plex

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/py"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
	"github.com/eyadsibai/rimokon/core/internal/shared/urlopen"
	"github.com/eyadsibai/rimokon/core/internal/version"
)

// Product is what Rimokon calls itself at plex.tv, to a server and to a TV: the name in the account's list of devices.
const Product = "Rimokon"

const (
	patience  = 10 * time.Second // of each wait on plex.tv: to connect, and for each read
	answerMax = 8 << 20          // the most an answer may be
)

// Error is something to tell the person.
type Error struct {
	Msg    string
	Log    string // what the log says instead, when Msg names what it mustn't (a server, a title)
	Status int    // the HTTP status that it's about, 0 for none
	Wrong  bool   // the command itself is the mistake (exitcode.Of), and nothing that was tried
}

func (e *Error) Error() string { return e.Msg }
func (e *Error) Mistake() bool { return e.Wrong }

// ForLog is what the log says of it.
func (e *Error) ForLog() string { return cmp.Or(e.Log, e.Msg) }

func fail(format string, a ...any) *Error { return &Error{Msg: fmt.Sprintf(format, a...)} }

// Headers say who asks: client is Rimokon's id, as it signed in. The name of this computer isn't in them.
func Headers(client string) http.Header {
	system := map[string]string{"linux": "Linux", "darwin": "macOS"}[runtime.GOOS]
	return http.Header{"X-Plex-Client-Identifier": {client}, "X-Plex-Product": {Product}, "X-Plex-Version": {version.Current()},
		"X-Plex-Platform": {cmp.Or(system, runtime.GOOS)}, "X-Plex-Device": {cmp.Or(system, runtime.GOOS)}, "X-Plex-Device-Name": {Product}}
}

// service is where plex.tv is. Its pages for an account are at two addresses, as the documentation has them.
type service struct{ clients, users string }

// where is plex.tv's own address, or that of the tests' plex.tv: only on this computer, and only for a run that looks
// for nothing on the network, as every test's does.
func where() (service, error) {
	at := os.Getenv(naming.Variable("RIMOKON_TEST_PLEX_URL"))
	if at == "" {
		return service{"https://clients.plex.tv", "https://plex.tv"}, nil
	}
	u, err := url.Parse(at)
	if err != nil || !net.ParseIP(u.Hostname()).IsLoopback() || os.Getenv(naming.Variable("RIMOKON_NO_DISCOVERY")) != "1" {
		return service{}, fail("RIMOKON_TEST_PLEX_URL is for Rimokon's own tests")
	}
	return service{at, at}, nil
}

// client asks, and follows no redirect: what a request carries isn't for another address.
func client(wait time.Duration) *http.Client {
	c := urlopen.ClientBy(netdial.Dialer{Timeout: wait})
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	Direct(c)
	return c
}

// ask asks plex.tv, and reads the JSON that it answers into to. An error has the status that it's about, and never the
// address, which may have a code's proof in it.
func ask(ctx context.Context, method, address, as, token string, body, to any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, r)
	if err != nil {
		return fail("plex.tv can't be asked (not an address)")
	}
	req.Header = Headers(as)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", Product)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("X-Plex-Token", token)
	}
	resp, err := client(patience).Do(req)
	if err != nil {
		return unreached(ctx, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, answerMax+1))
	switch {
	case err != nil:
		return unreached(ctx, err)
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return &Error{Status: resp.StatusCode, Msg: fmt.Sprintf("plex.tv answered HTTP %d", resp.StatusCode)}
	case len(data) > answerMax:
		return fail("plex.tv sent more than %d MB", answerMax>>20)
	case json.Unmarshal(data, to) != nil:
		return fail("plex.tv answered something else than it should")
	}
	return nil
}

// unreached is the error for a request that got no answer, or not all of one.
func unreached(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fail("can't reach plex.tv (%s)", reason(err, patience))
}

// reason is why a request failed, in a few words, without its address.
func reason(err error, wait time.Duration) string {
	var ue *url.Error
	if errors.As(err, &ue) { // its text has the address
		err = ue.Err
	}
	var ne net.Error
	var dns *net.DNSError
	switch {
	case errors.As(err, &dns):
		return "its name isn't found; is this computer online?"
	case errors.As(err, &ne) && ne.Timeout():
		return fmt.Sprintf("no answer within %gs", wait.Seconds())
	case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
		return "it hung up"
	}
	why, ok := py.OSError(err)
	if !ok {
		return "the connection failed: " + urlopen.Scrub(err.Error(), "")
	}
	if strings.HasPrefix(why, "[Errno ") {
		_, why, _ = strings.Cut(why, "] ")
	}
	return why
}

// over says whether plex.tv refuses a token: it's too old, or it isn't one any more.
func over(err error) bool {
	var e *Error
	return errors.As(err, &e) && (e.Status == http.StatusUnauthorized || e.Status == 498) // 498: "Token Expired", Plex's own
}

// refused says whether plex.tv understood, and said no; anything else may be gone in a moment.
func refused(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status >= 400 && e.Status < 500 && e.Status != http.StatusTooManyRequests && e.Status != http.StatusRequestTimeout
}

// SignedOut says whether an error is the end of the sign-in itself: there is none, or Plex no longer takes it.
func SignedOut(err error) bool { return errors.Is(err, ErrSignedOut) || errors.Is(err, ErrEnded) }
