package lg

import (
	"encoding/json"
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/ws/wstest"
)

// An input's name is the TV's word for it, which people type on the TV and a device on HDMI can give.
func TestInputLabelsArePrintable(t *testing.T) {
	ownConfig(t)
	_, handle := wstest.Handler(t, nil, func(c *wstest.Conn, text string) {
		var command struct{ ID, Type, URI string }
		if json.Unmarshal([]byte(text), &command) != nil {
			return
		}
		switch {
		case command.Type == "register":
			c.Text(`{"id":"register","type":"registered","payload":{"client-key":"fixture-key"}}`)
		case strings.HasSuffix(command.URI, "/getExternalInputList"):
			c.Text(`{"id":"` + command.ID + `","type":"response","payload":{"returnValue":true,"devices":[{"id":"HDMI_1","label":"Game\u001b[2J\nConsole","connected":true}]}}`)
		}
	})
	srv := httptest.NewTLSServer(handle)
	t.Cleanup(srv.Close)
	host, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("RIMOKON_LG_HOST", host)
	d := &Driver{conf: tvConf{name: "den", host: host}, port: port, Stderr: io.Discard}
	s, err := d.Connect(t.Context(), device.PairIfNeeded)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, err := s.Inputs(t.Context()); err != nil || len(got) != 1 || got[0].ID != "HDMI_1" || got[0].Label != "Game[2J Console" {
		t.Errorf("%#v, %v", got, err)
	}
}
