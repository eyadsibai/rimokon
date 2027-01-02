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
	home := h.With("RIMOKON_NO_DISCOVERY=")
	run := func(args ...string) *contract.LabResult {
		return h.lab.Rimokon(home, []contract.Device{tv("lg", here)}, args...)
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
			"rimokon: couldn't connect to 192.0.2.30. An LG without webOS, such as one of 2013 or older, can't be controlled, only cast to. "+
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
		"rimokon: 192.0.2.5 didn't answer; check the remote route, TV power and access policy\n")
}

// A Samsung from before 2016, named as a Samsung by hand. One of 2011 has none of the ports of the newer remote: other programs
// control those at port 55000 (https://github.com/kdschlosser/samsungctl/issues/107). One of 2015 answers at them and says which year's
// it is, so nobody waits for a prompt that it can't show.
func TestSetupByHand_ASamsungFromBefore2016(t *testing.T) {
	const older = "A Samsung from before 2016 can't be controlled, only cast to. For that, leave out --kind: rimokon setup "
	h := newHome(t)
	want(t, h.setup([]contract.Device{samsung2011}, nil, samsung2011.IP, "--kind", "samsung"), 1, "",
		"The TV's address answers, but refuses the remote's port.\nLikely: the TV is still starting.\nTry: wait a minute and run it again.\n"+
			"rimokon: couldn't connect to "+samsung2011.IP+". "+older+samsung2011.IP+"\n")
	want(t, h.setup([]contract.Device{samsung2015}, nil, samsung2015.IP, "--kind", "samsung"), 1, "",
		"rimokon: the TV at "+samsung2015.IP+" is too old for --kind samsung. "+older+samsung2015.IP+"\n")
	if h.hasConfig() && h.conf() != "" {
		t.Errorf("the config is %q", h.conf())
	}
	ended(t, h.setup([]contract.Device{samsung2015}, nil, samsung2015.IP)) // what it says to do
	if !strings.Contains(h.conf(), "kind = 'dlna'\nhost = '"+samsung2015.IP+"'\n") {
		t.Errorf("the config is %q", h.conf())
	}
}

// One from 2016 or later is paired.
func TestSetupByHand_ASamsung(t *testing.T) {
	h := newHome(t)
	ended(t, h.setup([]contract.Device{tv("samsung", samsungIP)}, nil, samsungIP, "--kind", "samsung"))
	if !strings.Contains(h.conf(), "kind = 'samsung'\nhost = '"+samsungIP+"'\n") || h.read(token) == "" {
		t.Errorf("the config is %q", h.conf())
	}
}
