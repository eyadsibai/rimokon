package denonavr

import (
	"net/netip"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

// The settings name the receiver, and its commands go to the address that the name has: it keeps the time
// that the name's route gives.
func TestReplyTimeOnARemoteRoute(t *testing.T) {
	at := netip.MustParseAddr("127.0.0.1")
	s := &Speaker{info: device.Info{Host: "arc.example"}, port: 23}
	if got := s.pinned(at).reply; got != replyTimeout {
		t.Errorf("at home: %v, want %v", got, replyTimeout)
	}
	t.Setenv(route.Selected, "arc.example")
	want := route.Wait("arc.example", replyTimeout)
	if got := s.pinned(at).reply; got != want || want <= replyTimeout {
		t.Errorf("away: %v, want %v", got, want)
	}
	if got := s.pinned(at).pinned(at).reply; got != want {
		t.Errorf("away, pinned twice: %v, want %v", got, want)
	}
}
