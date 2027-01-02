//go:build linux || darwin

package firetv

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/adb"
	sim "github.com/eyadsibai/rimokon/core/internal/sim/firetv"
)

// The commands of a Fire TV, each checked by what the simulated TV did. No adb program is on the PATH here
// (contract.New), so all of it is Rimokon's own.

// home is a home with one Fire TV set up, "den".
type home struct {
	*contract.Home
	t  *testing.T
	tv *sim.Sim
}

const keyFile = "config/rimokon/keys/den.firetv-adb-key"

// theKey is a key that this computer made earlier. Making one takes a while, so the tests share it.
var theKey = sync.OnceValues(adb.NewKey)

// unpaired is a home whose TV, as it's described, has never met this computer.
func unpaired(t *testing.T, as map[string]any) *home {
	t.Helper()
	t.Parallel()
	tv := startTV(t, as)
	h := &home{contract.New(t), t, tv}
	h.settings("")
	t.Cleanup(h.check)
	return h
}

// settings has the TV set up, and more.
func (h *home) settings(more string) {
	h.t.Helper()
	h.ConfigTOML(fmt.Sprintf("default = 'den'\n[tv.den]\nkind = 'firetv'\nhost = '%s'\napi_port = %d\n%s", h.tv.Host(), h.tv.Port(), more))
}

// limit sets how loud the TV may be, at any time of day.
func (h *home) limit(level int) {
	h.t.Helper()
	h.settings(fmt.Sprintf("[volume_limits]\ntimezone = 'UTC'\n[volume_limits.tv.den]\n"+
		"quiet_hours = [{from = '00:00', to = '12:00', max = %d}, {from = '12:00', to = '00:00', max = %[1]d}]\n", level))
}

// newTV is a home that's allowed on its TV.
func newTV(t *testing.T, as map[string]any) *home {
	t.Helper()
	h := unpaired(t, as)
	key, err := theKey()
	if err != nil {
		t.Fatal(err)
	}
	was := h.tv.State().Prompt
	h.set(map[string]any{"prompt": sim.Allowed})
	conn, err := adb.Dial(t.Context(), h.tv.Addr(), adb.Options{Key: key, Timeout: 20 * time.Second, Wait: 20 * time.Second, Ask: func() error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	text, err := key.PEM()
	if err != nil {
		t.Fatal(err)
	}
	h.haveKey(text)
	h.set(map[string]any{"prompt": was, "clear": true})
	return h
}

// haveKey puts a key for the TV where this computer would have it.
func (h *home) haveKey(text string) {
	h.t.Helper()
	if err := os.MkdirAll(filepath.Dir(h.Path(keyFile)), 0o700); err != nil {
		h.t.Fatal(err)
	}
	h.File(keyFile, text, 0o600)
}

func (h *home) set(changes map[string]any) {
	h.t.Helper()
	set(h.t, h.tv, changes)
}

// did is what a run that says nothing did.
func (h *home) did(args ...string) {
	h.t.Helper()
	h.Run("rimokon", args...).Want(0, "", "")
}

func (h *home) keys(want ...int) {
	h.t.Helper()
	if got := h.tv.State().Keys; !slices.Equal(got, want) {
		h.t.Errorf("keys = %v, want %v", got, want)
	}
	h.set(map[string]any{"clear": true})
}

// each runs a test for each version of Fire OS.
func each(t *testing.T, test func(t *testing.T, version int)) {
	t.Parallel()
	for _, version := range []int{5, 6, 7, 8, 14} {
		t.Run("Fire OS "+strconv.Itoa(version), func(t *testing.T) { test(t, version) })
	}
}

func TestStatus(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newTV(t, map[string]any{"fire_os": version, "app": "com.netflix.ninja"})
		model := h.tv.State().Model
		if model == "" {
			model = map[int]string{5: "AFTT", 6: "AFTMM", 7: "AFTSSS", 8: "AFTKM", 14: "AFTKM"}[version]
		}
		h.Run("rimokon", "tv", "status").Want(0, "tv:      Fire TV ("+model+")\npower:   Active\napp:     com.netflix.ninja\n", "")
		h.set(map[string]any{"muted": true})
		h.Run("rimokon", "tv", "status").WantMatch(0, `(?s).*\napp:     com\.netflix\.ninja\n.*muted.*\n`, "")
		h.set(map[string]any{"power": "Asleep"})
		h.Run("rimokon", "tv", "status").Want(1, "tv:      Fire TV ("+model+")\npower:   Standby\n", "")
	})
}

// A set knows how loud it is, but one with Fire OS 5 doesn't say which of its outputs plays.
func TestStatusOfASet(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newTV(t, map[string]any{"fire_os": version, "kind": "set", "volume": 7})
		r := h.Run("rimokon", "tv", "status")
		if says := strings.Contains(r.Out, "volume:  7\n"); says != (version > 5) || r.Code != 0 {
			t.Errorf("exit %d: %s%s", r.Code, r.Out, r.Err)
		}
	})
}

func TestHost(t *testing.T) {
	h := newTV(t, nil)
	h.Run("rimokon", "tv", "host").Want(0, h.tv.Host()+"\n", "")
}

func TestPower(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newTV(t, map[string]any{"fire_os": version, "other_on": false})
		h.did("off")
		h.keys(223)
		h.did("off") // it's off already, and a key that toggles would turn it on
		h.keys()
		h.Run("rimokon", "on").Want(0, "turned on the Fire TV\n", "")
		if st := h.tv.State(); st.Power != "Awake" || !st.OtherOn {
			t.Errorf("after on: %s, and the TV that it's plugged into is on: %t", st.Power, st.OtherOn)
		}
		h.keys(224, 3)
		h.set(map[string]any{"power": "Dreaming", "app": "com.netflix.ninja"})
		h.Run("rimokon", "on").Want(0, "turned on the Fire TV\n", "")
		if st := h.tv.State(); st.Power != "Awake" || st.App != "com.netflix.ninja" {
			t.Errorf("on ended the screensaver, and then: %s, %s", st.Power, st.App)
		}
		h.set(map[string]any{"clear": true})
		h.Run("rimokon", "on").WantMatch(0, `the Fire TV is on already \(.*key HOME\)\n`, "")
		h.keys()
		h.set(map[string]any{"leaves": "closed"}) // it's off the network as well
		h.did("off")
		h.keys(223)
	})
}

func TestVolumeOfAStick(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newTV(t, map[string]any{"fire_os": version})
		for _, step := range []string{"up", "up", "down"} {
			h.did("vol", step)
		}
		if got := h.tv.State().OtherLoud; got != 21 {
			t.Errorf("the TV it's plugged into is at %d", got)
		}
		h.keys(24, 24, 25)
		for _, args := range [][]string{{"vol"}, {"vol", "20"}} {
			h.Run("rimokon", args...).WantMatch(1, "", `rimokon: .*doesn't know the volume.*vol up and vol down.*\n`)
		}
		h.keys()
	})
}

func TestVolumeOfASet(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newTV(t, map[string]any{"fire_os": version, "kind": "set", "volume": 7})
		if version == 5 { // it doesn't say which output plays, so neither does Rimokon say how loud
			h.Run("rimokon", "vol", "9").WantMatch(1, "", `rimokon: .*doesn't know the volume.*\n`)
			h.did("vol", "up")
			h.keys(24)
			return
		}
		h.Run("rimokon", "vol").Want(0, "7\n", "")
		h.did("vol", "9")
		if got := h.tv.State().Volume; got != 9 {
			t.Errorf("vol 9 gave %d", got)
		}
		h.did("vol", "up")
		if got := h.tv.State().Volume; got != 10 {
			t.Errorf("vol up gave %d", got)
		}
		h.set(map[string]any{"muted": true})
		h.did("vol", "10") // a level is for somebody who wants to hear it
		if st := h.tv.State(); st.Volume != 10 || st.Muted {
			t.Errorf("vol 10 of a muted TV gave %d, muted: %t", st.Volume, st.Muted)
		}
		h.did("vol", "0")
		if got := h.tv.State().Volume; got != 0 {
			t.Errorf("vol 0 gave %d", got)
		}
		h.Run("rimokon", "vol", "40").WantMatch(1, "", `rimokon: .*volume goes from 0 to 15\n`)
	})
}

// A set with many steps, from one end to the other. Where it goes by the volume keys, that's more than go in one line.
func TestVolumeFromEndToEnd(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		if version == 5 {
			t.Skip("it doesn't say how loud it is")
		}
		h := newTV(t, map[string]any{"fire_os": version, "kind": "set", "volume": 0, "max_volume": 100})
		for _, level := range []int{100, 0} {
			h.did("vol", strconv.Itoa(level))
			if got := h.tv.State().Volume; got != level {
				t.Errorf("vol %d gave %d", level, got)
			}
		}
	})
}

// Mute and unmute say which it should be, though the TV has only one key for both.
func TestMute(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newTV(t, map[string]any{"fire_os": version})
		for _, step := range []struct {
			command string
			muted   bool
			keys    []int
		}{{"mute", true, []int{164}}, {"mute", true, nil}, {"unmute", false, []int{164}}, {"unmute", false, nil}} {
			h.did(step.command)
			if got := h.tv.State().Muted; got != step.muted {
				t.Errorf("%s: muted is %t", step.command, got)
			}
			h.keys(step.keys...)
		}
	})
}

// A stick can't say how loud it is, so that a limit refuses whatever could be too loud. Neither can a set with Fire OS 5.
// A newer one can, but only with Fire OS 7 or 8 can it be told a level, and turned up as far as the limit.
func TestVolumeLimits(t *testing.T) {
	refuse := func(h *home, args ...string) {
		h.t.Helper()
		h.Run("rimokon", args...).WantMatch(1, "", `rimokon: .*volume limit is 5 .*\n`)
		h.keys()
	}
	for name, as := range map[string]map[string]any{"a stick": nil, "a set with Fire OS 5": {"fire_os": 5, "kind": "set"}} {
		t.Run(name, func(t *testing.T) {
			h := newTV(t, as)
			h.limit(5)
			refuse(h, "vol", "up")
			refuse(h, "key", "VOLUMEUP")
			h.did("vol", "down")
			h.did("mute")
			h.keys(25, 164)
			refuse(h, "unmute")
			refuse(h, "key", "MUTE")
			if !h.tv.State().Muted {
				t.Error("the sound is on")
			}
		})
	}
	for _, version := range []int{6, 7, 8, 14} {
		t.Run("a set with Fire OS "+strconv.Itoa(version), func(t *testing.T) {
			h := newTV(t, map[string]any{"fire_os": version, "kind": "set", "volume": 4})
			h.limit(5)
			if version == 6 || version == 14 {
				refuse(h, "vol", "up")
				refuse(h, "vol", "5")
				h.set(map[string]any{"volume": 5})
			} else {
				h.did("vol", "up")
			}
			refuse(h, "vol", "up")
			refuse(h, "vol", "6")
			h.did("vol", "3")
			h.did("mute")
			h.did("unmute")
			if s := h.tv.State(); s.Volume != 3 || s.Muted {
				t.Errorf("the volume is %d, muted: %t", s.Volume, s.Muted)
			}
		})
	}
}

func TestMediaKeys(t *testing.T) {
	h := newTV(t, nil)
	for _, command := range []string{"play", "pause", "stop", "ff", "rew", "next", "prev"} {
		h.did("tv", command)
	}
	h.keys(126, 127, 86, 90, 89, 87, 88)
}

func TestKeys(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newTV(t, map[string]any{"fire_os": version})
		h.did("key", "up", "DOWN", "left", "right", "ok", "enter", "back", "home", "menu", "info", "playpause", "SETTINGS")
		h.keys(19, 20, 21, 22, 23, 23, 4, 3, 82, 82, 85, 176)
		h.Run("rimokon", "key", "up", "nosuchkey").WantMatch(2, "", `rimokon: .*nosuchkey.*\n`)
		h.Run("rimokon", "key", "--hold", "1s", "enter").WantMatch(2, "", `rimokon: .*hold.*\n`)
		h.keys()
	})
}

func TestPlayingAndSeek(t *testing.T) {
	each(t, func(t *testing.T, version int) {
		h := newTV(t, map[string]any{"fire_os": version, "app": "com.netflix.ninja",
			"playing": map[string]any{"package": "com.netflix.ninja", "title": "Example film", "state": 2, "position": 100, "jump": 10}})
		h.Run("rimokon", "tv", "playing").WantMatch(0, `(?s).*Example film.*1:40.*\n`, "")
		h.Run("rimokon", "tv", "seek", "+30").WantMatch(0, `(?s).*2:10.*`, "")
		if got := h.tv.State().Playing.Position; got != 130 {
			t.Errorf("+30 went to %v", got)
		}
		h.Run("rimokon", "tv", "seek", "1:00").WantMatch(0, `(?s).*1:00.*`, "")
		if got := h.tv.State().Playing.Position; got != 60 {
			t.Errorf("1:00 went to %v", got)
		}
		h.set(map[string]any{"playing": nil})
		h.Run("rimokon", "tv", "playing").WantMatch(1, `nothing is playing.*\n`, "")
	})
}
