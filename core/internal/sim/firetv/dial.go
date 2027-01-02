//go:build linux || darwin

package firetv

import (
	"fmt"
	"net"
	"net/http"

	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// How a Fire TV shows itself on a network, whether debugging is on or not: DIAL's search over SSDP, with a
// description that has its name, its maker and its model. The address, the server's name and the ID are as in
// Amazon's page about DIAL, and the description's fields as in a capture from a real one (README.md).

const dialService = "urn:dial-multiscreen-org:service:dial:1"

type dialer struct {
	ssdp   *simkit.SSDP
	server simkit.Server
	port   int
}

func (d *dialer) open(s *Sim) error {
	l, err := simkit.Listen(s.Host(), port(s.opts.DIALPort, DefaultDIALPort))
	if err != nil {
		return err
	}
	if d.ssdp, err = simkit.ListenSSDPOn(s.Host(), port(s.opts.SSDPPort, DefaultSSDPPort), s.opts.Join); err != nil {
		l.Close()
		return err
	}
	d.port = l.Addr().(*net.TCPAddr).Port
	id := simkit.UUID(s.Host())
	path := "/upnp/dev/" + id + "/desc"
	d.server.Serve(l, nil, simkit.Routes{{Methods: "GET", Path: path, Handle: func(w http.ResponseWriter, _ *http.Request, _ string) {
		st := s.State()
		w.Header().Set("Application-URL", fmt.Sprintf("http://%s:8009/apps/", s.Host()))
		simkit.Reply(w, http.StatusOK, "text/xml", fmt.Sprintf(`<?xml version="1.0"?>
<root xmlns="urn:schemas-upnp-org:device-1-0">
  <specVersion><major>1</major><minor>0</minor></specVersion>
  <device>
    <deviceType>urn:schemas-upnp-org:device:tvdevice:1</deviceType>
    <friendlyName>%s</friendlyName>
    <manufacturer>Amazon</manufacturer>
    <modelName>%s</modelName>
    <UDN>uuid:%s</UDN>
  </device>
</root>
`, simkit.EscapeXML(st.Name), simkit.EscapeXML(st.model()), id))
	}}})
	d.ssdp.Serve("Linux/4.4.120 UPnP/1.0 Cling/2.0", simkit.SSDPAnswer{ST: dialService,
		Location: fmt.Sprintf("http://%s:%d%s", s.Host(), d.port, path), USN: "uuid:" + id})
	return nil
}

func (d *dialer) close() {
	if d.ssdp != nil {
		d.ssdp.Close()
	}
	d.server.Close()
}
