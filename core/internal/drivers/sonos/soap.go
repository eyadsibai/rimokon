package sonos

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptrace"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/drivers/speaker"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// Each Sonos service has its own control path and URN.
type service struct{ name, urn string }

var (
	renderingControl  = service{"RenderingControl", "urn:schemas-upnp-org:service:RenderingControl:1"}
	avTransport       = service{"AVTransport", "urn:schemas-upnp-org:service:AVTransport:1"}
	zoneGroupTopology = service{"ZoneGroupTopology", "urn:schemas-upnp-org:service:ZoneGroupTopology:1"}
)

// callTimeout covers the whole action from dialing to the end of the reply. Tests can shorten it.
var callTimeout = 5 * time.Second

const (
	replyLimit = 64 * 1024 // the most of a reply read: a real one is a few hundred bytes
	faultLimit = 4096      // the most of a refusal read, for its UPnP error code
)

// arg is one of an action's arguments, in the order sent.
type arg struct{ name, value string }

// escaper quotes &, < and > in SOAP arguments.
var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// envelope builds the SOAP request for action.
func envelope(svc service, action string, args []arg) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" ` +
		`s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body>`)
	fmt.Fprintf(&b, `<u:%s xmlns:u="%s">`, action, svc.urn)
	for _, a := range args {
		fmt.Fprintf(&b, "<%s>%s</%s>", a.name, escaper.Replace(a.value), a.name)
	}
	fmt.Fprintf(&b, "</u:%s></s:Body></s:Envelope>", action)
	return []byte(b.String())
}

// dial connects to the speaker (a var, so tests can hold it to loopback).
var dial speaker.Dial = netdial.Dialer{}.DialContext

// transport opens one direct connection per action. The speaker is on the LAN, so bypass proxies and
// refuse redirects. Save the first line in seen to explain a reply that isn't HTTP.
func transport(ctx context.Context, seen *speaker.FirstLine) *http.Transport {
	return speaker.Transport(ctx, dial, seen)
}

// faultCode matches a UPnP error code written with decimal digits from any script.
var faultCode = lazy.Pattern(`<errorCode>(\p{Nd}+)</errorCode>`)

// call sends one UPnP action and returns up to 64 KiB of the reply body. No reply gives ErrNoAnswer. A
// status outside 2xx gives ErrRefused.
func (s *Speaker) call(ctx context.Context, svc service, action string, args []arg) (string, error) {
	ctx, cancel := route.WithTimeout(ctx, s.info.Host, callTimeout)
	defer cancel()
	host := s.addr
	if strings.HasPrefix(host, "[") { // a link-local address's %eth0, as a URL writes it (RFC 6874)
		host = strings.Replace(host, "%", "%25", 1)
	}
	path := "/MediaRenderer/" + svc.name + "/Control"
	if svc == zoneGroupTopology {
		path = "/ZoneGroupTopology/Control"
	}
	url := fmt.Sprintf("http://%s:%d%s", host, s.port, path)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(envelope(svc, action, args)))
	if err != nil { // an address no URL can hold
		return "", s.noAnswer("<urlopen error "+err.Error()+">", err)
	}
	req.Header["Content-Type"] = []string{`text/xml; charset="utf-8"`}
	req.Header["Soapaction"] = []string{fmt.Sprintf(`"%s#%s"`, svc.urn, action)}
	// The trace distinguishes a failure while writing from one while waiting for a reply. Only the
	// first needs a wrapper in the error message.
	var seen speaker.FirstLine
	var sent atomic.Bool
	req = req.WithContext(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		WroteRequest: func(w httptrace.WroteRequestInfo) { sent.Store(w.Err == nil) },
	}))
	tr := transport(ctx, &seen)
	defer tr.CloseIdleConnections() // and a lookup that outlived callTimeout
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return "", s.noAnswer(urlopenError(err, &seen, sent.Load()), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, faultLimit))
		why := fmt.Sprintf("HTTP %d", resp.StatusCode)
		if m := faultCode.FindStringSubmatch(textfmt.DecodeReplace(body)); m != nil {
			why = "UPnP error " + m[1]
			return "", device.Wrap(device.ErrRefused, fmt.Sprintf("the speaker refused %s (%s)", action, why),
				&transportFault{code: m[1], service: svc})
		}
		return "", device.Errorf(device.ErrRefused, fmt.Sprintf("the speaker refused %s (%s)", action, why))
	}
	limit := int64(replyLimit)
	if svc == zoneGroupTopology || svc == avTransport && (action == "GetPositionInfo" || action == "GetMediaInfo") {
		limit = 1024 * 1024 // a household topology or current item's metadata can be much larger
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return "", s.noAnswer(oserror(err), err)
	}
	return textfmt.DecodeReplace(body), nil
}

// noAnswer filters the reason before displaying it because a malformed status line may contain control
// characters.
func (s *Speaker) noAnswer(why string, err error) error {
	return device.Wrap(device.ErrNoAnswer, fmt.Sprintf("no answer from the Sonos (%s)", Printable(why)), err)
}

// urlopenError keeps the error text that callers expect. Wrap connection and send failures in
// "<urlopen error ...>". After a successful send, give the plain reason or the first line of a
// malformed reply.
func urlopenError(err error, seen *speaker.FirstLine, sent bool) string {
	why := ""
	if s, ok := textfmt.OSError(err); ok {
		why = s
	} else if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		why = "Remote end closed connection without response"
	}
	msg := strings.TrimPrefix(err.Error(), "net/http: HTTP/1.x transport connection broken: ")
	line := seen.Line()
	switch {
	case strings.HasPrefix(msg, "malformed HTTP") && line != "":
		return line // Even a malformed status code should show the whole line.
	case why == "" && line != "" && !strings.HasPrefix(line, "HTTP/"):
		return line // a reply before the request was read, which Go words its own way
	case why == "":
		why = msg
	}
	if sent {
		return why
	}
	return "<urlopen error " + why + ">"
}

// oserror gives the system error for an interrupted reply.
func oserror(err error) string {
	if s, ok := textfmt.OSError(err); ok {
		return s
	}
	return err.Error()
}

// Printable removes control characters, including terminal escapes, and separators other than a space.
// The terminal may show both the speaker's text and errors that quote it.
func Printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, s)
}

// field returns printable text from the first matching tag.
func field(xml, tag string) (string, error) {
	m := tagPattern(tag).FindStringSubmatch(xml)
	if m == nil {
		return "", noField(tag)
	}
	return Printable(m[1]), nil
}

// number reads the first matching element as an integer. Allow surrounding whitespace and decimal
// digits from any script.
func number(xml, tag string) (int, error) {
	m := tagPattern(tag).FindStringSubmatch(xml)
	if m == nil {
		return 0, noField(tag)
	}
	n, ok := digits(textfmt.Strip(m[1]))
	if !ok {
		return 0, noField(tag)
	}
	return n, nil
}

// digits accepts decimal digits from any script. Treat overflow and nondecimal characters such as ² as
// a missing value.
func digits(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	n := 0
	for _, r := range s {
		d := textfmt.DigitValue(r)
		if d < 0 || n > (math.MaxInt-d)/10 {
			return 0, false
		}
		n = n*10 + d
	}
	return n, true
}

func noField(tag string) error {
	return device.Errorf(device.ErrBadReply, "the speaker's reply had no "+tag)
}

// tagPattern matches a flat element whose contents contain no less-than sign.
func tagPattern(tag string) *regexp.Regexp {
	return regexp.MustCompile("<" + regexp.QuoteMeta(tag) + ">([^<]*)</" + regexp.QuoteMeta(tag) + ">")
}
