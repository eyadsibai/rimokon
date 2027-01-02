//go:build linux || darwin

package screen

import "testing"

func TestDocsAuditExactScreenAndHeadless(t *testing.T) {
	h := soundHome(t)
	h.Rimokon("screen", "on").Want(0, extended, "")
	h.Connect(true)
	h.Rimokon("screen", "audio").Want(0, "audio routed to local speakers\n", "")
	soundOn(t, h, speakers)
	h.Rimokon("screen", "toggle").Want(0, off, "")
	h.Rimokon("screen", "mirror").Want(0, mirrored, "")
	h.Rimokon("screen", "off").Want(0, off, "")
	h.Rimokon("headless", "toggle").Want(0, headless, "")
	if h.SunshineRuns() {
		t.Fatal("headless unexpectedly started streaming")
	}
	h.Rimokon("headless", "off").Want(0, off, "")
	h.Rimokon("screen", "headless").Want(0, headless, "")
	h.Rimokon("screen", "off").Want(0, off, "")
	h.Screen().Want(0, extended, "")
	h.Screen("off").Want(0, off, "")
	h.Untouched(withStreams(twoStreams()))
}
