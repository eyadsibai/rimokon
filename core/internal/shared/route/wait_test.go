package route

import (
	"net/netip"
	"testing"
	"time"
)

func TestWait(t *testing.T) {
	old := inspect
	inspect = func(ip netip.Addr) Path {
		if ip == netip.MustParseAddr("192.0.2.66") {
			return Tailscale
		}
		return Direct
	}
	t.Cleanup(func() { inspect = old; Saved(nil) })
	t.Setenv(Selected, "den.example")
	t.Setenv(Local, "192.0.2.67")
	// what the command was given goes before the settings, and both before a look at the route
	Saved(map[string]string{"loft.example": "1", "192.0.2.68": "0", "192.0.2.67": "1", "192.0.2.69": "1"})
	for host, remote := range map[string]bool{
		"":             false,
		"den.example":  true,
		"loft.example": true,
		"bed.example":  false, // nobody says, and a name isn't looked up for it
		"192.0.2.10":   false,
		"192.0.2.66":   true,
		"192.0.2.67":   false,
		"192.0.2.68":   false,
		"192.0.2.69":   true,
	} {
		want := time.Second
		if remote {
			want += farther
		}
		if got := Wait(host, time.Second); got != want {
			t.Errorf("%q: %v, want %v", host, got, want)
		}
		if got := Wait(host, 0); got != 0 {
			t.Errorf("%q: no limit became %v", host, got)
		}
	}
	for host, want := range map[string]time.Duration{"192.0.2.10": time.Second, "den.example": time.Second + farther} {
		ctx, cancel := WithTimeout(t.Context(), host, time.Second)
		end, _ := ctx.Deadline()
		cancel()
		if left := time.Until(end); left > want || left < want-time.Second/2 {
			t.Errorf("%s: %v left, want %v", host, left, want)
		}
	}
	// the settings as they're now: what they said before is forgotten
	Saved(map[string]string{"192.0.2.68": "1"})
	if Marked("loft.example") || !Marked("192.0.2.68") {
		t.Error("the settings before count still")
	}
}
