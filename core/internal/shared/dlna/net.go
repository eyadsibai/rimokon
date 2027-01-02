package dlna

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	neturl "net/url"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// replyLimit bounds memory use if a TV never finishes its reply.
const replyLimit = 256 * 1024

// transport opens a fresh connection to the TV for each request without a proxy or
// compression. Use it directly so fetch can report a redirect as an HTTP error even
// if its Location is malformed. An http.Client would try to parse the address first.
func transport(timeout time.Duration) *http.Transport {
	dialer := netdial.Dialer{Timeout: timeout}
	return &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			c, err := dialer.DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			if ctx.Value(changes{}) != nil {
				if err := keypress.Once(ctx, c); err != nil {
					c.Close()
					return nil, err
				}
			}
			return netdial.WithIOTimeout(c, timeout), nil
		},
		DisableCompression: true,
		DisableKeepAlives:  true,
	}
}

// httpError reports a response outside the 2xx range.
type httpError struct {
	code   int
	reason string
	body   []byte
}

func (e *httpError) Error() string { return fmt.Sprintf("HTTP Error %d: %s", e.code, e.reason) }

// urlError reports a failure before the headers arrived as "<urlopen error ...>".
// err is what's underneath, for errors.Is (a context's end, say); it isn't said.
type urlError struct {
	reason string
	err    error
}

func (e *urlError) Error() string { return "<urlopen error " + e.reason + ">" }

func (e *urlError) Unwrap() error { return e.err }

// reasonFor describes the system error behind err.
func reasonFor(err error) string {
	if s, ok := textfmt.OSError(err); ok {
		return s
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return "Remote end closed connection without response"
	}
	var ue interface{ Unwrap() error }
	if errors.As(err, &ue) && ue.Unwrap() != nil {
		return ue.Unwrap().Error()
	}
	return err.Error()
}

// fetch limits successful replies to limit bytes when limit is positive. An HTTP status
// outside 2xx gives *httpError. No reply gives *urlError. If the body stops short,
// report the underlying error. The timeout covers the whole exchange, so a trickle of
// data cannot keep extending it. An earlier deadline in ctx still wins.
func fetch(ctx context.Context, method, url string, body []byte, headers map[string]string, timeout time.Duration,
	limit int64) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return nil, err
	}
	timeout = route.Wait(req.URL.Hostname(), timeout)
	if timeout > 0 {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		req = req.WithContext(ctx)
	}
	req.Header["User-Agent"] = []string{"rimokon"}
	req.Header["Accept-Encoding"] = []string{"identity"}
	for k, v := range headers {
		req.Header[k] = []string{v}
	}
	resp, err := transport(timeout).RoundTrip(req)
	if err != nil {
		// wrapped as http.Client.Do wraps it, for reasonFor
		return nil, &urlError{reasonFor(&neturl.Error{Op: method, URL: url, Err: err}), err}
	}
	defer resp.Body.Close()
	var r io.Reader = resp.Body
	if limit > 0 {
		r = io.LimitReader(r, limit)
	}
	data, rerr := io.ReadAll(r)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		reason := strings.TrimSpace(strings.TrimPrefix(resp.Status, fmt.Sprint(resp.StatusCode)))
		return nil, &httpError{resp.StatusCode, reason, data}
	}
	if rerr != nil {
		return nil, plainError{reasonFor(rerr), rerr}
	}
	return data, nil
}

// plainError says s; err, underneath, is for errors.Is.
type plainError struct {
	s   string
	err error
}

func (e plainError) Error() string { return e.s }

func (e plainError) Unwrap() error { return e.err }
