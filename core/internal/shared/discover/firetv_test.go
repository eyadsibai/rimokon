//go:build linux || darwin

package discover

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	drivers "github.com/eyadsibai/rimokon/core/internal/device"
	sim "github.com/eyadsibai/rimokon/core/internal/sim/firetv"
)

// The driver looks for its TVs with this package, so a test in here can't have it. This is the one thing that's
// asked of it: which models run something else.
func init() {
	drivers.Register("firetv", drivers.Kind{ShutModel: func(model string) string {
		if model == "AFTSHUT" {
			return "it runs something else"
		}
		return ""
	}})
}

const dialAnswer = "HTTP/1.1 200 OK\r\nLOCATION: %s\r\nST: urn:dial-multiscreen-org:service:dial:1\r\nSERVER: Roku/1 UPnP/1.0 webOS\r\nUSN: uuid:a::urn:dial\r\n\r\n"

// What a device answers to DIAL's search is kept apart: it says nothing new of the other kinds, and its
// description isn't the one that lists what a TV plays.
func TestHeardByDIAL(t *testing.T) {
	var h heard
	h.add([]byte(fmt.Sprintf(dialAnswer, "http://a/dial")))
	if h != (heard{dial: "http://a/dial"}) {
		t.Errorf("DIAL's answer alone: %+v", h)
	}
	h.add([]byte("LOCATION: http://a/other\r\nST: x\r\nSERVER: y\r\n"))
	h.add([]byte(fmt.Sprintf(dialAnswer, "http://a/later")))
	if h != (heard{dial: "http://a/later", location: "http://a/other", server: "y"}) {
		t.Errorf("with another: %+v", h)
	}
}

// A Fire TV is known by the description that DIAL leads to. Nothing else about it is told from it: other TVs
// have DIAL too.
func TestAFireTVIsToldByDIAL(t *testing.T) {
	const renderer = `<friendlyName>Kodi</friendlyName><manufacturer>XBMC Foundation</manufacturer><serviceType>urn:schemas-upnp-org:service:AVTransport:1</serviceType>`
	for name, c := range map[string]struct {
		dial, other string // the descriptions
		change      func(*heard)
		want        Device
	}{
		"a stick": {dial: "<friendlyName>Den's Fire TV</friendlyName><manufacturer>Amazon</manufacturer><modelName>AFTKM</modelName>",
			want: Device{Kind: "firetv", Name: "Den's Fire TV", Maker: "Amazon", Model: "AFTKM", CanControl: true}},
		"a set of another maker": {dial: "<friendlyName>Bedroom</friendlyName><manufacturer>Example</manufacturer><modelName>AFTDEC012E</modelName>",
			want: Device{Kind: "firetv", Name: "Bedroom", Maker: "Example", Model: "AFTDEC012E", CanControl: true}},
		"without a name": {dial: "<manufacturer>Amazon</manufacturer><modelName>AFTKM</modelName>",
			want: Device{Kind: "firetv", Name: "Fire TV", Maker: "Amazon", Model: "AFTKM", CanControl: true}},
		"with a player's app that takes videos": {dial: "<friendlyName>Den</friendlyName><manufacturer>Amazon</manufacturer><modelName>AFTKM</modelName>", other: renderer,
			want: Device{Kind: "firetv", Name: "Den", Maker: "Amazon", Model: "AFTKM", CanControl: true}},
		"a model that can't be controlled": {dial: "<friendlyName>Den</friendlyName><manufacturer>Amazon</manufacturer><modelName>AFTSHUT</modelName>",
			want: Device{Kind: "firetv", Name: "Den", Maker: "Amazon", Model: "AFTSHUT"}},
		"something else of Amazon's": {dial: "<friendlyName>Kitchen</friendlyName><manufacturer>Amazon</manufacturer><modelName>Echo</modelName>",
			want: Device{}},
		"another TV with DIAL": {dial: "<friendlyName>Den</friendlyName><manufacturer>Example</manufacturer><modelName>TV</modelName>", other: renderer,
			want: Device{Kind: "dlna", Name: "Kodi", Maker: "XBMC Foundation", CanCast: true}},
		"a TV of a kind that said so itself": {dial: "<manufacturer>Amazon</manufacturer><modelName>AFTKM</modelName>", change: func(h *heard) { h.samsung = true },
			want: Device{Kind: "samsung", CanControl: true, CanCast: true}},
	} {
		t.Run(name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("/dial", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, c.dial) })
			mux.HandleFunc("/other", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, c.other) })
			s := httptest.NewServer(mux)
			defer s.Close()
			h := &heard{dial: s.URL + "/dial"}
			if c.other != "" {
				h.location = s.URL + "/other"
			}
			if c.change != nil {
				c.change(h)
			}
			got, _ := candidates{said: map[netip.Addr]*heard{loopback: h}}.at(context.Background(), loopback)
			got.IP = ""
			if fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", c.want) {
				t.Errorf("%+v\nwant %+v", got, c.want)
			}
		})
	}
}

// One that answers no search is found at the port of its ADB debugging, if nothing else says what it is.
func TestAFireTVIsFoundAtItsPort(t *testing.T) {
	tv, err := sim.Start(sim.Options{DIALPort: sim.FreePort, SSDPPort: sim.FreePort})
	if err != nil {
		t.Skip(err) // something has the port of ADB here
	}
	defer tv.Close()
	ip := netip.MustParseAddr(tv.Host())
	find := func(c candidates) Device { d, _ := c.at(context.Background(), ip); return d }
	open := map[netip.Addr]map[int]bool{ip: {adbPort: true}}
	if got := find(candidates{open: open}); got.Kind != "firetv" || got.Name != "Android device with ADB debugging" || !got.CanControl || got.CanCast {
		t.Errorf("at its port: %+v", got)
	}
	if got := find(candidates{open: open, androids: map[netip.Addr]Android{ip: {Name: "Den"}}}); got.Kind != "androidtv" {
		t.Errorf("an Android TV with debugging on: %+v", got)
	}
	if got := tv.State().Prompts; got != 0 {
		t.Errorf("it asked %d times at its screen", got)
	}
	tv.Close()
	if got := find(candidates{open: open}); got.Kind != "" {
		t.Errorf("gone by then: %+v", got)
	}
}
