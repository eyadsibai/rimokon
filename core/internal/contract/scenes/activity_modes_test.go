//go:build linux || darwin

package scenes

import (
	"fmt"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
	"github.com/eyadsibai/rimokon/core/internal/sim/sonos"
)

// modeRoom is an LG TV whose linked speaker is a home theatre Sonos, and activity on it.
func modeRoom(t *testing.T) (*contract.Home, *sonos.Sim, func(code int, args ...string) string) {
	t.Helper()
	t.Parallel()
	h := contract.New(t)
	tv := contract.NewSim(t, func() (contract.Simulator, error) {
		return lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...)})
	})
	spk, err := sonos.Start(sonos.Options{Host: "127.0.0.1", Port: sonos.FreePort})
	must(t, err)
	t.Cleanup(func() { spk.Close() })
	must(t, spk.Set(map[string]any{"eq": map[string]any{"NightMode": 0, "DialogLevel": 1}}))
	h = h.With(fmt.Sprintf("BEAM_SONOS_PORT=%d", spk.Port()))
	h.ConfigTOML("default = 'den'\n[tv.den]\nspeaker = 'bar'\nkind = 'lg'\nhost = '" + tv.Host() + "'\n[speaker.bar]\nkind = 'sonos'\nhost = '127.0.0.1'\n")
	h.Beam("tv", "vol")
	return h, spk, func(code int, args ...string) string {
		t.Helper()
		r := h.Beam(append([]string{"-t", "=den", "activity"}, args...)...)
		if r.Code != code {
			t.Fatalf("%v got %d: %s %s", args, r.Code, r.Out, r.Err)
		}
		return r.Out + r.Err
	}
}

func TestActivityPutsTheSoundModeBack(t *testing.T) {
	h, spk, run := modeRoom(t)
	scene(t, h, "late", "vol 9\nspeaker mode Night Sound\n")
	if out := run(0, "late", "--plan"); !strings.Contains(out, "mode night_sound") || spk.State().EQ["NightMode"] != 0 {
		t.Fatalf("the plan: %s", out)
	}
	run(0, "late")
	if eq := spk.State().EQ; eq["NightMode"] != 1 || eq["DialogLevel"] != 0 {
		t.Fatalf("started: %v", eq)
	}
	run(0, "stop")
	if eq := spk.State().EQ; eq["NightMode"] != 0 || eq["DialogLevel"] != 1 {
		t.Errorf("stopped: %v, and speech enhancement was on before", eq)
	}
}

func TestActivityLeavesASoundModeThatSomeoneChanged(t *testing.T) {
	h, spk, run := modeRoom(t)
	scene(t, h, "late", "speaker mode night_sound\n")
	run(0, "late")
	must(t, spk.Set(map[string]any{"eq": map[string]any{"NightMode": 1, "DialogLevel": 1}, "clear": true}))
	if out := run(0, "stop"); !strings.Contains(out, "changed by someone else") {
		t.Errorf("stop said: %s", out)
	}
	for _, a := range spk.State().Actions {
		if a.Action == "SetEQ" {
			t.Error("it set the mode over someone's change")
		}
	}
}

func TestActivityRefusesASoundModeBeforeAnything(t *testing.T) {
	h, spk, run := modeRoom(t)
	scene(t, h, "wrong", "vol 9\nspeaker mode cinema\n")
	scene(t, h, "input", "vol 9\nspeaker input TV\n")
	scene(t, h, "late", "vol 9\nspeaker mode night_sound\n")
	volume := spk.State().Volume
	run(1, "wrong")
	run(1, "input")
	must(t, spk.Set(map[string]any{"eq": map[string]any{}}))
	run(1, "late")
	if spk.State().Volume != volume {
		t.Error("the volume was changed for an activity that can't be done")
	}
	h.ConfigTOML("default = 'den'\n[tv.den]\nkind = 'lg'\nhost = '127.0.0.1'\n")
	if out := run(1, "late", "--plan"); !strings.Contains(out, "speaker mode needs a speaker linked to the TV") {
		t.Errorf("with no speaker: %s", out)
	}
}
