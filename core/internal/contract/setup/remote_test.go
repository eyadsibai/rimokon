//go:build linux || darwin

package setup

import (
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

func TestRemoteSetupAndControl(t *testing.T) {
	h := newHome(t)
	const here = lgIP
	h.write("")
	h.Stub("tv-screen", "exit 1")
	home := h.With("BEAM_NO_DISCOVERY=")
	run := func(args ...string) *contract.LabResult {
		return h.lab.Beam(home, []contract.Device{tv("lg", here)}, args...)
	}
	result := run("setup", "--remote", here, "--kind", "lg", "--name", "den")
	if result.Code != 0 || !strings.Contains(h.conf(), "remote = true") || !strings.Contains(h.conf(), here) || strings.Contains(h.conf(), "mac =") {
		t.Fatalf("%d %s: %s", result.Code, result.Err, h.conf())
	}
	if r := run("vol", "24"); r.Code != 0 {
		t.Fatalf("control: %d %s", r.Code, r.Err)
	}
	if r := run("status", "--json"); r.Code != 0 || !strings.Contains(strings.ReplaceAll(r.Out, " ", ""), `"via":"routed"`) {
		t.Fatalf("status: %d %s %s", r.Code, r.Err, r.Out)
	}
	for _, args := range [][]string{{"cast", "some.mp4"}, {"screen", "mirror"}, {"on"}} {
		r := run(args...)
		if r.Code == 0 || !strings.Contains(r.Err, "remote route") {
			t.Errorf("%s: %d %s", args[0], r.Code, r.Err)
		}
	}
}

// Somebody names an LG from before webOS as an LG: its address answers, and refuses the ports that a TV with webOS has
// (a real one refuses a port that it has shut: https://github.com/viniciusdsandrade/lan-remote-mac/blob/HEAD/PROTOCOLO.md).
// One with webOS in standby can look the same, and it isn't asked anything more, so both are said.
func TestSetupByHand_AnLGFromBeforeWebOS(t *testing.T) {
	h := newHome(t)
	want(t, h.setup([]contract.Device{netCast}, nil, "192.0.2.30", "--kind", "lg"), 1, "",
		"The TV's address answers, but refuses the remote's port.\n"+
			"Likely: LG Connect Apps (or Mobile TV On) is off, or the TV is in standby.\nTry: turn the TV on, then check that setting under Network.\n"+
			"beam: couldn't connect to 192.0.2.30. An LG without webOS, such as one of 2013 or older, can't be controlled, only cast to. "+
			"For that, leave out --kind: rimokon setup 192.0.2.30\n")
	if h.hasConfig() && h.conf() != "" {
		t.Errorf("the config is %q", h.conf())
	}
	ended(t, h.setup([]contract.Device{netCast}, nil, "192.0.2.30")) // what it says to do
	if !strings.Contains(h.conf(), "kind = 'dlna'\nhost = '192.0.2.30'\n") {
		t.Errorf("the config is %q", h.conf())
	}
	// Nothing answers at all, as when the TV is off
	want(t, h.setup(nil, nil, "192.0.2.5", "--kind", "lg"), 1, "",
		"beam: 192.0.2.5 didn't answer; check the remote route, TV power and access policy\n")
}
