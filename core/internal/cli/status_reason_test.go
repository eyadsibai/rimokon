package cli

import (
	"fmt"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
)

// What contract/status's simulators don't show: a fault of the HDMI-CEC adapter isn't the TV's silence, nor is the
// silence of one part of a TV that has just said that it's on. And with no TV set up, nothing is wrong with one.
func TestWhyNot(t *testing.T) {
	sandbox(t, "")
	nowhere := device.Wrap(device.ErrUnreachable, "no TV found", device.ErrNoTV)
	for _, c := range []struct {
		what, kind, tv, given string
		st                    device.Status
		err                   error
		want                  reason
	}{
		{what: "the adapter is in use", kind: "cec", tv: "living", err: device.Errorf(device.ErrBusy, "busy"), want: whyOther},
		{what: "the adapter isn't plugged in", kind: "cec", tv: "living", err: device.Errorf(device.ErrUnreachable, "no adapter"), want: whyOther},
		{what: "the adapter stalls", kind: "cec", tv: "living", err: device.Wrap(device.ErrNoAnswer, "stalled", device.ErrAdapterTimeout), want: whyOther},
		{what: "the TV on the cable says nothing", kind: "cec", tv: "living", err: device.Errorf(device.ErrNoAnswer, "nothing"), want: whyUnreachable},
		{what: "a TV that's on doesn't say its volume", kind: "samsung", tv: "living",
			st:  device.Status{Power: "on", Answered: device.Answered{Power: true}},
			err: fmt.Errorf("its volume: %w", dlna.ErrDiscoveryTimeout), want: whyOther},
		{what: "a TV that's on stops answering in the middle", kind: "lg", tv: "living",
			st:  device.Status{Power: "Active", Answered: device.Answered{Power: true}},
			err: device.Errorf(device.ErrNoAnswer, "silent"), want: whyOther},
		{what: "a TV without an address isn't found", kind: "lg", tv: "living", err: nowhere, want: whySearching},
		{what: "no TV is set up, and none is found", kind: "lg", err: nowhere},
		{what: "no TV is set up", kind: "lg", err: device.Errorf(device.ErrCantDo, "no TV is set up")},
		{what: "none is, and the one at the address given is silent", kind: "lg", given: "192.0.2.5",
			err: device.Errorf(device.ErrUnreachable, "silent"), want: whyUnreachable},
	} {
		t.Setenv("RIMOKON_LG_HOST", c.given)
		if got := (&command{rimokon: &rimokon{}, kind: c.kind, tv: c.tv}).whyNot(c.st, c.err); got != c.want {
			t.Errorf("%s: %q, want %q", c.what, got, c.want)
		}
	}
}
