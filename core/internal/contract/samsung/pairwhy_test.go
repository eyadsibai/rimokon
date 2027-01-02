//go:build linux || darwin

package samsung

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

const forgetRimokon = deviceList + ", then pair again. Deleting Rimokon's token doesn't clear that list.\n"

// rimokon pair says what was seen, the likely cause where that's a guess, and one thing to do (#758).
func TestPairSaysWhy(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		set  to
		says string
	}{
		{"No", to{"forget": true, "pairing": "deny"}, "rimokon: pairing failed: {'event': 'ms.channel.unauthorized', 'from': 'host'}\n" +
			"The TV refused this computer.\nTry: " + forgetRimokon},
		{"nobody answered", to{"forget": true, "pairing": "timeout"}, "rimokon: pairing failed: {'event': 'ms.channel.timeOut', 'from': 'host'}\n" +
			"Nobody answered the prompt on the TV.\nTry: accept the prompt on the TV. If none appears, " + forgetRimokon},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTV(t)
			h.sim.Set(tc.set)
			h.Rimokon("pair").Want(1, prompt, tc.says)
			// The log keeps the reason, not the advice
			if text := h.read(log); !strings.Contains(text, ": pairing failed: ") || strings.Contains(text, "Try: ") {
				t.Errorf("rimokon.log is %q", text)
			}
		})
	}
	t.Run("slower than a first connection may be", func(t *testing.T) { // (TestPairing_ASlowFirstConnection)
		h := newUnpaired(t)
		h.sim.Set(to{"first_connect_ms": 60000})
		began := time.Now()
		h.Rimokon("pair").Want(1, prompt, "rimokon: pairing failed: timed out\nThe TV took the connection, but its remote control "+
			"didn't answer in time.\nLikely: the TV is still starting.\nTry: wait a minute and run it again.\n")
		if took := time.Since(began); took < 25*time.Second {
			t.Errorf("it waited only %v", took)
		}
		h.wantPrompts(0)
	})
	t.Run("in standby", func(t *testing.T) {
		h := newTV(t)
		h.sim.Set(to{"power": "standby"})
		h.Rimokon("pair", h.host).Want(1, "", notOn+"The TV is in standby.\nTry: turn it on and run it again.\n")
	})
	t.Run("its port refuses", func(t *testing.T) {
		t.Parallel()
		h := &home{Home: contract.New(t), t: t}
		h.Stub("avahi-resolve", "exit 1") // mDNS finds no TV
		shut := contract.NewSim(t, func() (contract.Simulator, error) {
			return samsung.Start(samsung.Options{Host: contract.Loopback(t, samsung.Ports...), RemoteShut: true})
		})
		h.tv(shut.Host())
		h.Rimokon("pair").WantMatch(1, regexp.QuoteMeta(prompt), `rimokon: pairing failed: \[Errno \d+\] Connection refused\nThe TV's address answers, but `+
			`refuses the remote's port\.\nLikely: the TV is still starting\.\nTry: wait a minute and run it again\.\n`)
	})
}

// Doctor says that a saved TV is in standby, and leaves its remote alone (#758).
func TestDoctorSaysStandby(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"power": "standby"})
	if r := h.Rimokon("doctor"); !strings.Contains(r.Out, "  ! answers: The TV is in standby.  → rimokon -t living tv on\n") {
		t.Errorf("exit %d, %q", r.Code, r.Out)
	}
	h.wantPrompts(0)
	h.wantKeys()
}
