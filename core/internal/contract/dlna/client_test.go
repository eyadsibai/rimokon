//go:build linux || darwin

package dlna

import (
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// client is a home whose TV is a stand-in, for what goes to it byte by byte, and for a TV that answers
// what it shouldn't.
type client struct {
	*contract.Home
	r    *renderer
	port int
	t    *testing.T
}

func newClient(t *testing.T) *client {
	t.Helper()
	r, port := newRenderer(t), contract.FreePort(t)
	return &client{newHome(t, r.host).With("DLNA_PORT=" + strconv.Itoa(port)), r, port, t}
}

func (h *client) reply(action string, status int, body string, headers http.Header) {
	h.r.change(func() {
		if h.r.replies == nil {
			h.r.replies = map[string]response{}
		}
		h.r.replies[action] = response{status, body, headers}
	})
}

func (h *client) describe(services ...string) {
	h.r.change(func() { h.r.description = description(services...) })
}

func (h *client) ssdp(reply string) { h.r.change(func() { h.r.ssdpReply = &reply }) }

// volume fails the test unless asking for the volume says why.
func (h *client) volume(why string) {
	h.t.Helper()
	h.Beam("vol").Want(1, "", "beam: "+why+"\n")
}

// state fails the test unless the TV's player is in this state.
func (h *client) state(state string) {
	h.t.Helper()
	if r := h.Beam("tv", "status"); r.Code != 0 || !strings.Contains(r.Out, "\napp:     "+state+"\n") {
		h.t.Errorf("exit %d, %q, %q, want the state %s", r.Code, r.Out, r.Err, state)
	}
}

// asked fails the test unless the last of these actions was sent so, byte by byte.
func (h *client) asked(action, svc string, args ...string) {
	h.t.Helper()
	_, calls, _, _ := h.r.recorded()
	calls = slices.DeleteFunc(calls, func(c soapCall) bool { return c.Action != action })
	if len(calls) == 0 {
		h.t.Fatalf("%s wasn't sent", action)
	}
	path := "/ctl/rc"
	if svc == avt {
		path = "/ctl/avt"
	}
	body := `<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:` + action + ` xmlns:u="` + svc + `">`
	for i := 0; i < len(args); i += 2 {
		body += "<" + args[i] + ">" + args[i+1] + "</" + args[i] + ">"
	}
	body += `</u:` + action + `></s:Body></s:Envelope>`
	want := soapCall{action, path, `"` + svc + "#" + action + `"`, `text/xml; charset="utf-8"`, body}
	if got := calls[len(calls)-1]; got != want {
		h.t.Errorf("%s request:\n got %+v\nwant %+v", action, got, want)
	}
}

func TestClient_WhatItSends(t *testing.T) {
	h := newClient(t)
	h.Beam("vol").Want(0, "21\n", "")
	searches, _, gets, _ := h.r.recorded()
	want := []discoverySearch{{"M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: " + rc + "\r\n\r\n", "127.0.0.1", h.port}}
	if !slices.Equal(searches, want) || gets != 1 {
		t.Errorf("searches %+v, desc gets %d, want %+v and 1", searches, gets, want)
	}
	h.asked("GetVolume", rc, "InstanceID", "0", "Channel", "Master")
	h.state("stopped")
	h.asked("GetTransportInfo", avt, "InstanceID", "0")
	h.Beam("vol", "37").Want(0, "", "")
	h.asked("SetVolume", rc, "InstanceID", "0", "Channel", "Master", "DesiredVolume", "37")
	for word, on := range map[string]string{"mute": "1", "unmute": "0"} {
		h.Beam(word).Want(0, "", "")
		h.asked("SetMute", rc, "InstanceID", "0", "Channel", "Master", "DesiredMute", on)
	}
}

// The port it asks from is the environment's, and the settings' before that, as for every command.
func TestClient_Port(t *testing.T) {
	h := newClient(t)
	other := contract.FreePort(t)
	for other == h.port {
		other = contract.FreePort(t)
	}
	h.Beam("vol").Want(0, "21\n", "")
	h.ConfigTOML(fmt.Sprintf("default = 'box'\n[tv.box]\nkind = 'dlna'\nhost = '%s'\n[cast]\ndlna_port = %d # comment\n", h.r.host, other))
	h.Beam("vol").Want(0, "21\n", "")
	searches, _, _, _ := h.r.recorded()
	if len(searches) != 2 || searches[0].Port != h.port || searches[1].Port != other {
		t.Errorf("ports in %+v, want %d then %d", searches, h.port, other)
	}
}

func TestClient_NoAnswerTakesItsTime(t *testing.T) {
	h := newClient(t)
	h.ssdp("")
	start := time.Now()
	h.volume(h.r.host + " didn't answer DLNA discovery. Is the TV on? If it is, the firewall is\nprobably dropping the reply. Fix it once with:  rimokon firewall")
	if time.Since(start) < 2900*time.Millisecond {
		t.Error("discovery gave up before the reply timeout")
	}
}

func TestClient_WhereItsDescriptionIs(t *testing.T) {
	h := newClient(t)
	h.ssdp("HTTP/1.1 200 OK\r\nST: upnp:rootdevice\r\n\r\n")
	h.volume("DLNA reply had no description URL")
	for _, loc := range []string{"http://192.0.2.99/d.xml", "file:///etc/passwd", "ftp://" + h.r.host + "/d.xml"} {
		h.ssdp("HTTP/1.1 200 OK\r\nLOCATION: " + loc + "\r\n\r\n")
		h.volume("the TV's description URL isn't on " + h.r.host + ": " + loc)
	}
	if _, _, gets, _ := h.r.recorded(); gets != 0 {
		t.Errorf("fetched %d invalid descriptions", gets)
	}
	h.ssdp("HTTP/1.1 200 OK\r\nExt:\r\nlocation:    " + h.r.base + "/desc.xml\r\n\r\n")
	h.Beam("vol").Want(0, "21\n", "")
}

func TestClient_DescriptionItCantRead(t *testing.T) {
	h := newClient(t)
	for _, code := range []int{404, 302} {
		h.r.change(func() {
			h.r.descReply = response{Status: code}
			if code == 302 {
				h.r.descReply.Headers = http.Header{"Location": {"http://192.0.2.99/elsewhere.xml"}}
			}
		})
		h.volume(fmt.Sprintf("couldn't read the TV's description at %s/desc.xml (HTTP Error %d: %s)", h.r.base, code, http.StatusText(code)))
	}
	if _, _, gets, others := h.r.recorded(); gets != 2 || len(others) != 0 {
		t.Errorf("desc gets %d, other GETs %v", gets, others)
	}
}

func TestClient_ServicesAndControlURLs(t *testing.T) {
	h := newClient(t)
	h.describe(avt, "/ctl/avt")
	h.volume("the TV doesn't offer RenderingControl")
	h.describe(rc, "/ctl/rc")
	h.Beam("tv", "status").Want(1, "", "beam: the TV doesn't offer AVTransport\n")
	h.describe(rc, "http://192.0.2.99/ctl")
	h.volume("the TV's control URL isn't on " + h.r.host + ": http://192.0.2.99/ctl")
	h.describe(rc, "ctl/rc", avt, "  "+h.r.base+"/ctl/avt  ")
	h.Beam("vol").Want(0, "21\n", "")
	h.state("stopped")
}

func TestClient_RefusedConnection(t *testing.T) {
	h := newClient(t)
	// Hold the near end of a connection, where a new connection is refused without
	// allowing a concurrent test to claim that address and port.
	ln, err := net.Listen("tcp4", net.JoinHostPort(h.r.host, "0"))
	must(t, err)
	defer ln.Close()
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(h.r.host)}, Timeout: 10 * time.Second}
	near, err := d.Dial("tcp4", ln.Addr().String())
	must(t, err)
	defer near.Close()
	far, err := ln.Accept()
	must(t, err)
	defer far.Close()
	addr := near.LocalAddr().String()
	h.describe(avt, "http://"+addr+"/a", rc, "http://"+addr+"/r")
	h.state("?")
	h.volume(fmt.Sprintf("TV didn't answer GetVolume: <urlopen error [Errno %d] Connection refused>", syscall.ECONNREFUSED))
}

func TestClient_AnswersThatArentAny(t *testing.T) {
	h := newClient(t)
	h.reply("GetTransportInfo", 200, "<CurrentTransportState>NOT VALID</CurrentTransportState>", nil)
	h.state("?")
	h.reply("GetVolume", 200, "<CurrentVolume>loud</CurrentVolume>", nil)
	h.Beam("vol").Want(0, "?\n", "")
	fault := "<s:Fault>" + strings.Repeat("x", 400) + "</s:Fault>"
	h.reply("GetVolume", 500, fault, nil)
	h.volume("TV rejected GetVolume: " + fault[:300])
	h.reply("SetVolume", 401, "nope", nil)
	h.Beam("vol", "3").Want(1, "", "beam: TV rejected SetVolume: nope\n")
}

func TestClient_FollowsNoRedirect(t *testing.T) {
	h := newClient(t)
	for _, code := range []int{301, 302, 303, 307, 308} {
		h.reply("GetVolume", code, "moved", http.Header{"Location": {h.r.base + "/elsewhere"}})
		h.volume("TV rejected GetVolume: moved")
	}
	h.reply("GetTransportInfo", 302, "moved", http.Header{"Location": {h.r.base + "/elsewhere"}})
	h.state("?")
	for _, loc := range []string{"http://a b/x", "%zz"} {
		h.reply("GetVolume", 302, "moved", http.Header{"Location": {loc}})
		h.volume("TV rejected GetVolume: moved")
	}
	if _, _, _, others := h.r.recorded(); len(others) != 0 {
		t.Errorf("redirect followed: %v", others)
	}
}

func TestClient_ReplyLimit(t *testing.T) {
	h := newClient(t)
	tag := "<CurrentVolume>42</CurrentVolume>"
	h.reply("GetVolume", 200, strings.Repeat(" ", 256*1024-len(tag))+tag, nil)
	h.Beam("vol").Want(0, "42\n", "")
	h.reply("GetVolume", 200, strings.Repeat(" ", 256*1024-len(tag)+1)+tag, nil)
	h.Beam("vol").Want(0, "?\n", "")
}
