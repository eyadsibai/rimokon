package dlna

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
	"github.com/eyadsibai/rimokon/core/internal/sim/simtest"
)

// A device's own name, as its description has it: in XML, which may write some letters another way.
func TestFriendlyName(t *testing.T) {
	simtest.Alone(t)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("RIMOKON_DLNA_PORT", "0")
	var ssdp *simkit.SSDP
	var host string
	if err := simkit.OwnHost(func(h string) (err error) {
		host = h
		ssdp, err = simkit.ListenSSDP(h, "")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ssdp.Close)
	description := ""
	web := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, description) }))
	web.Listener.Close()
	ln, err := net.Listen("tcp4", net.JoinHostPort(host, "0"))
	if err != nil {
		t.Fatal(err)
	}
	web.Listener = ln
	web.Start()
	t.Cleanup(web.Close)
	ssdp.Serve("tv", simkit.SSDPAnswer{ST: AVT, Location: web.URL + "/description.xml", USN: "uuid:tv"})

	for said, want := range map[string]string{
		"<root><device><friendlyName>[LG] webOS TV OLED55C1PVA</friendlyName></device></root>": "[LG] webOS TV OLED55C1PVA",
		"<root><device><friendlyName> Tom &amp; Ann&#39;s\tTV </friendlyName></device></root>": "Tom & Ann's TV",
		"<root><device><friendlyName> </friendlyName></device></root>":                         "",
		"<root/>": "",
	} {
		description = said
		name, err := FriendlyName(context.Background(), host, AVT)
		if name != want || (err == nil) != (want != "") {
			t.Errorf("%s: %q, %v; want %q", said, name, err, want)
		}
	}
}
