package discover

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// maxDescription is as much as is read of what a device says about itself, which is a few KiB.
const maxDescription = 256 * 1024

// patience is how long a device may take to say what it is.
const patience = 5 * time.Second

// asker fetches from the device that answered and from nowhere else: no proxy, and no redirect,
// which could lead off it.
var asker = &http.Client{
	Timeout:       patience,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			c, err := netdial.Dialer{Timeout: 3 * time.Second}.DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			return &loose{Conn: c, in: bufio.NewReaderSize(c, maxHead)}, nil
		},
		DisableKeepAlives:      true,
		DisableCompression:     true,
		MaxResponseHeaderBytes: maxHead,
	},
}

// ask is what the device at ip answers at link, or nil. The link must be http, on ip itself.
func ask(ctx context.Context, link string, ip netip.Addr) []byte {
	if ctx.Err() != nil {
		return nil
	}
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "http" || u.Hostname() != ip.String() || !Allowed(ip.String()) {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil
	}
	r, err := asker.Do(req)
	if err != nil {
		return nil
	}
	defer r.Body.Close()
	if r.StatusCode < 200 || r.StatusCode > 299 {
		return nil
	}
	// What came before the end, an error's too: a device may say it's longer than it is
	body, _ := io.ReadAll(io.LimitReader(r.Body, maxDescription))
	return body
}

// maxHead is as much as is read of an answer's headers.
const maxHead = 64 * 1024

// loose is a connection to a device whose answer's headers may be wrong in ways Python's
// http.client let pass and net/http doesn't (a name with a space, two lengths, a length that's
// no number): all it hands on of them is the status, how the body is sent, and its length when
// that's a number.
type loose struct {
	net.Conn
	in   *bufio.Reader
	head *strings.Reader // nil until it's been read
}

func (c *loose) Read(p []byte) (int, error) {
	if c.head == nil {
		head, err := c.readHead()
		if err != nil {
			return 0, err
		}
		c.head = strings.NewReader(head)
	}
	if c.head.Len() > 0 {
		return c.head.Read(p)
	}
	return c.in.Read(p)
}

func (c *loose) readHead() (string, error) {
	status, length, chunked, read := "", "", false, 0
	for {
		line, err := c.in.ReadSlice('\n')
		if read += len(line); err != nil || read > maxHead {
			return "", errors.Join(errors.New("not an HTTP answer"), err)
		}
		l := strings.TrimSpace(string(line))
		if status == "" {
			status = l
			continue
		}
		if l == "" {
			break
		}
		name, value, _ := strings.Cut(l, ":")
		value = strings.TrimSpace(value)
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "content-length":
			if length == "" && textfmt.IsDigits(value) && len(value) < 10 {
				length = value
			}
		case "transfer-encoding":
			chunked = chunked || strings.EqualFold(value, "chunked")
		}
	}
	switch {
	case chunked:
		status += "\r\nTransfer-Encoding: chunked"
	case length != "":
		status += "\r\nContent-Length: " + length
	}
	return status + "\r\nConnection: close\r\n\r\n", nil
}

// description is what a device says it is. Its texts are its own, cleaned (Clean).
type description struct {
	name, maker, model string
	plays              bool // it has AVTransport: a video can be cast to it
	heos, musicCast    bool
	older              bool // by its player's words, from before the remote of its maker that Rimokon speaks (oldLG, oldSamsung)
	roku               bool // verified ECP at the answering address
	fireTV             bool // by DIAL's description, or an Android device of which nothing but its ADB debugging is known
}

var (
	bracketed = lazy.Pattern(`^\[([\p{L}\p{N}_]+)\]\s*`)
	// The check aiomusiccast makes for Home Assistant: Yamaha's X_device block names this path
	yamahaControl = lazy.Pattern(`<yamaha:X_yxcControlURL>\s*/YamahaExtendedControl/v1/?\s*</yamaha:X_yxcControlURL>`)
	// samsungYear is the word for a Samsung's year, among those for what its player can do
	samsungYear = lazy.Pattern(`^Y20[0-9]{2}$`)
)

// oldLG is how the player of an LG from before webOS describes itself: "LG NetCast 4.0 DMRplus" in 2013 and 2014,
// "UPnP Media Renderer 1.0" in 2011 and 2012. With webOS it's "LG WebOSTV DMRplus", whatever the TV is called.
// (Where that's from: TestRecognised_AnLGFromBeforeWebOS in contract/discover.)
func oldLG(about string) bool {
	return strings.Contains(textfmt.Lower(about), "netcast") || about == "UPnP Media Renderer 1.0"
}

// oldSamsung is how the player of a Samsung from before 2016 describes itself. Since 2012 its words for what it can do
// have its year: "Y2014,WebURIPlayable,...", or "Tizen,Y2015,..." in 2015. In 2011 and before there are no such words, and
// every set has the same text for a serial number.
// (Where that's from: TestRecognised_ASamsungFromBefore2016 in contract/discover.)
func oldSamsung(can, serial string) bool {
	year := ""
	for word := range strings.SplitSeq(can, ",") {
		if samsungYear.MatchString(word) {
			year = max(year, word)
		}
	}
	return year != "" && year < "Y2016" || serial == "20081224DMR"
}

// SamsungBefore2016 tells by the model in a Samsung's own page at its remote's port, which begins with the year:
// "15_HAWKM_UHD_2D". A set from before 2014 has no such page.
func SamsungBefore2016(model string) bool {
	year, _, cut := strings.Cut(model, "_")
	return cut && len(year) == 2 && textfmt.IsDigits(year) && year < "16"
}

// describe reads a UPnP device description.
func describe(body []byte) description {
	xml := textfmt.DecodeIgnore(body)
	// A Sonos calls itself "<ip> - <model> - RINCON_..."; people know its room
	name := tag(xml, "roomName")
	if name == "" {
		name = tag(xml, "friendlyName")
	}
	about, plays := tag(xml, "modelDescription"), strings.Contains(xml, "AVTransport")
	return description{
		name:  bracketed.ReplaceAllString(name, "$1 "), // "[LG] webOS TV OLED83" is "LG webOS TV OLED83"
		maker: tag(xml, "manufacturer"), model: cmp.Or(tag(xml, "modelName"), about),
		plays: plays,
		heos:  strings.Contains(xml, "urn:schemas-denon-com:device:ACT-Denon:1"), musicCast: yamahaControl.MatchString(xml),
		older: plays && (oldLG(about) || oldSamsung(tag(xml, "sec:ProductCap"), tag(xml, "serialNumber"))),
	}
}

// udns are the device ids (UDN) a description gives: its root device's and those of the devices in it.
func udns(xml string) []string {
	var ids []string
	for _, part := range strings.Split(xml, "<UDN>")[1:] {
		if id, _, closed := strings.Cut(part, "</UDN>"); closed {
			ids = append(ids, strings.TrimSpace(id))
		}
	}
	return ids
}

// tag is the text of the first <name> element.
func tag(xml, name string) string {
	_, rest, _ := strings.Cut(xml, "<"+name+">")
	text, _, closed := strings.Cut(rest, "</"+name+">")
	if !closed {
		return ""
	}
	return short(Clean(html.UnescapeString(text)))
}

// samsungInfo is what a Samsung TV says it is at its remote's port, and whether it's from before 2016; ok is false when
// it doesn't.
func samsungInfo(body []byte) (name, model string, older, ok bool) {
	var info map[string]any
	if json.Unmarshal(body, &info) != nil || info == nil {
		return "", "", false, false
	}
	device, isObject := info["device"].(map[string]any)
	if _, there := info["device"]; there && !isObject {
		return "", "", false, false
	}
	text := func(k string) string {
		switch v := device[k].(type) {
		case string:
			return short(Clean(v))
		case float64:
			return fmt.Sprint(v)
		}
		return ""
	}
	return text("name"), text("modelName"), SamsungBefore2016(text("model")), true
}
