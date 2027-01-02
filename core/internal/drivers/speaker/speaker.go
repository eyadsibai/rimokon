// Package speaker handles direct HTTP connections, address validation and replies for the Sonos, HEOS
// and MusicCast drivers.
package speaker

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// Dial is net.Dialer's DialContext.
type Dial func(ctx context.Context, network, addr string) (net.Conn, error)

// Transport sends one request on a connection of its own, to the speaker itself: never
// through a proxy, and, as it's used without an http.Client, never anywhere a redirect
// points. What the speaker sends first is kept in seen, for a reply that isn't HTTP. ctx is
// the request's: net/http dials without its deadline, and dial needs it, to leave the next
// address some time when a name's first one doesn't answer.
func Transport(ctx context.Context, dial Dial, seen *FirstLine) *http.Transport {
	end, ends := ctx.Deadline()
	return &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if ends {
				var cancel context.CancelFunc
				ctx, cancel = context.WithDeadline(ctx, end)
				defer cancel()
			}
			c, err := dial(ctx, network, addr)
			if err != nil {
				if ctx.Err() != nil { // out of time: the request's own error, whichever is seen first
					err = ctx.Err()
				}
				return nil, err
			}
			return &recordingConn{Conn: c, seen: seen}, nil
		},
		DisableKeepAlives:  true,
		DisableCompression: true,
		// Limit the total header size so a broken speaker cannot fill memory.
		MaxResponseHeaderBytes: 64 << 10,
	}
}

// FirstLine keeps the first status line up to StatusLineLimit. Save the underlying read error too. An
// interrupted line can look like a malformed reply to net/http.
type FirstLine struct {
	mu   sync.Mutex
	buf  []byte
	lost error
}

// StatusLineLimit bounds how much of the first line a speaker can make us save.
const StatusLineLimit = 65536

func (f *FirstLine) add(p []byte, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err != nil && err != io.EOF {
		f.lost = err
	}
	f.buf = append(f.buf, p[:min(len(p), StatusLineLimit+1-len(f.buf))]...)
}

// Lost is the last failure to read (nil: none, or the speaker just hung up).
func (f *FirstLine) Lost() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lost
}

// Line decodes the first line, including its line ending, as ISO-8859-1. Each byte maps to one
// character.
func (f *FirstLine) Line() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	b := f.buf
	if i := bytes.IndexByte(b, '\n'); i >= 0 {
		b = b[:i+1]
	}
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

type recordingConn struct {
	net.Conn
	seen *FirstLine
}

func (c *recordingConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.seen.add(p[:n], err)
	return n, err
}

var hostName = lazy.Pattern(`^[A-Za-z0-9][A-Za-z0-9.-]{0,252}$`)

// CheckHost accepts an IP address or plain host name. Reject anything that could change the meaning of
// a URL or a command line.
func CheckHost(host string) (string, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.String(), nil
	}
	if !hostName.MatchString(host) || strings.Contains(host, "..") {
		return "", Fail(device.ErrCantDo, "not a host name or IP address: "+textfmt.Repr(host), nil)
	}
	return host, nil
}

// Fail is an error of this kind saying msg, made printable: it may quote the speaker.
func Fail(kind error, msg string, err error) error {
	return device.Wrap(kind, textfmt.Printable(msg), err)
}

var errnoPrefix = lazy.Pattern(`^\[Errno -?\d+\] `)

// Why returns the operating system's reason, such as "Connection refused", or false for other errors.
func Why(err error) (string, bool) {
	s, ok := textfmt.OSError(err)
	return errnoPrefix.ReplaceAllString(s, ""), ok
}

// TimedOut covers both a deadline and the system's ETIMEDOUT.
func TimedOut(err error) bool {
	var dns *net.DNSError
	var ne net.Error
	return !errors.As(err, &dns) && errors.As(err, &ne) && ne.Timeout()
}

// Port reads port= as decimal digits from any script. Use def when it is absent and report an error
// outside 1 through 65535.
func Port(c device.SpeakerConfig, def int) (int, error) {
	s := c.Field("port")
	if s == "" {
		return def, nil
	}
	if n, ok := textfmt.Int(s); ok && textfmt.IsDigits(s) && n.Sign() > 0 && n.IsInt64() && n.Int64() < 65536 {
		return int(n.Int64()), nil
	}
	return 0, errors.New("not a port: " + textfmt.Repr(s))
}

// JSONObject accepts a single UTF-8 JSON object with an optional byte order mark. Reject integers
// longer than textfmt.MaxIntDigits. Return nil for any invalid reply.
func JSONObject(b []byte) *jsonv.Object {
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	if !utf8.Valid(b) {
		return nil
	}
	v, _ := jsonv.Load(b) // (nil when it isn't JSON)
	if hasLongInt(v) {
		return nil
	}
	return jsonv.AsObject(v)
}

func hasLongInt(v any) bool {
	switch v := v.(type) {
	case jsonv.Number:
		return !v.IsFloat() && len(strings.TrimPrefix(string(v), "-")) > textfmt.MaxIntDigits
	case []any:
		return slices.ContainsFunc(v, hasLongInt)
	case *jsonv.Object:
		return slices.ContainsFunc(v.Keys, func(k string) bool { return hasLongInt(v.Get(k)) })
	}
	return false
}
