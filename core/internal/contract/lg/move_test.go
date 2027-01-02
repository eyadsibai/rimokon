//go:build linux || darwin

package lg

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	firetvsim "github.com/eyadsibai/rimokon/core/internal/sim/firetv"
	rokusim "github.com/eyadsibai/rimokon/core/internal/sim/roku"
)

// twoRooms is a home with the LG TV living, and a Roku TV den.
func twoRooms(t *testing.T) (*home, *rokusim.Sim) {
	t.Helper()
	if contract.OneLoopback() {
		t.Skip(contract.TwoSimulators)
	}
	h := newTV(t)
	den, err := rokusim.Start(rokusim.Options{Host: contract.Loopback(t, rokusim.DefaultPort)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { den.Close() })
	h.tvs("living", tvSettings("living", "lg", h.host), tvSettings("den", "roku", den.Host()))
	return h, den
}

func (h *home) move(from, to string, more ...string) *contract.Result {
	h.t.Helper()
	return h.Rimokon(append([]string{"-t", "=" + from, "move", "=" + to}, more...)...)
}

// An app is opened on the other TV by that TV's own ID for it, and paused here once it's there.
func TestMoveAnApp(t *testing.T) {
	h, den := twoRooms(t)
	h.sim.Set(to{"app": "netflix"})
	h.move("living", "den").Want(0, "Moving playback from living to den…\n"+
		"Netflix is open on den. Find the show in its own list of what to continue watching. living is paused.\n", "")
	if den.State().App != "12" || !slices.Equal(h.state().Media, []string{"pause"}) {
		t.Errorf("den shows %q, living was told %q", den.State().App, h.state().Media)
	}
	// And back, with den off afterwards: a Roku that plays nothing can't be paused, which it needn't be
	h.sim.Set(to{"app": "com.webos.app.home", "clear": true})
	h.move("den", "living", "--off").Want(0, "Moving playback from den to living…\n"+
		"Netflix is open on living. Find the show in its own list of what to continue watching. den is off.\n", "")
	if den.State().Power != "DisplayOff" || h.state().App != "netflix" {
		t.Errorf("den is %s, living shows %s", den.State().Power, h.state().App)
	}
}

// What can't be moved is said, and neither TV is touched.
func TestMoveRefuses(t *testing.T) {
	h, den := twoRooms(t)
	for _, c := range []struct {
		name, living, den string // the apps on their screens
		from, to          string
		args              []string
		want              string
		code              int
	}{
		{"an HDMI input", "com.webos.app.hdmi1", "", "living", "den", nil, "living shows HDMI 1, which can't be moved", 1},
		{"live TV", liveTV, "", "living", "den", nil, "living shows live TV, which can't be moved", 1},
		{"a Roku's input", "netflix", "tvinput.hdmi2", "den", "living", nil, "den shows HDMI 2, which can't be moved", 1},
		{"the Home screen", baseHomeApp, "", "living", "den", nil, "living shows no app, so there's nothing to move", 1},
		{"a Roku's Home screen", "netflix", "", "den", "living", nil, "den shows no app, so there's nothing to move", 1},
		{"what a phone sent", "com.webos.app.mediadiscovery", "", "living", "den", nil, "living shows what another program or a phone sent it", 1},
		{"an app den hasn't got", "net.mbc.shahid-lgapp", "", "living", "den", nil, "den hasn't got Shahid", 1},
		{"no such TV", "netflix", "", "living", "attic", nil, "no TV is called attic", 1},
		{"another option", "netflix", "", "living", "den", []string{"--on"}, "=FROM", 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			h.sim.Set(to{"app": c.living, "clear": true})
			if err := den.Set(map[string]any{"app": c.den, "clear": true}); err != nil {
				t.Fatal(err)
			}
			r := h.move(c.from, c.to, c.args...)
			st, at := h.state(), den.State()
			if r.Code != c.code || !strings.Contains(r.Err, c.want) {
				t.Errorf("exit %d, %q, want %d, %q", r.Code, r.Err, c.code, c.want)
			}
			if st.App != c.living || len(st.Media)+len(st.Launches) != 0 || at.App != c.den || len(at.Keys)+len(at.Launches) != 0 {
				t.Errorf("living: %s %v %v, den: %s %v %v", st.App, st.Media, st.Launches, at.App, at.Keys, at.Launches)
			}
		})
	}
}

// The first TV goes on until the second shows the app.
func TestMoveLeavesTheFirstTV(t *testing.T) {
	h, den := twoRooms(t)
	for _, c := range []struct {
		name string
		den  to
		want string
	}{
		{"den is off", to{"power": "DisplayOff"}, "den is off; turn it on first"},
		{"den refuses it", to{"power": "PowerOn", "control": "limited", "limited_allow": []string{"/query/apps", "/query/active-app"}}, "Control by mobile apps"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h.sim.Set(to{"app": "netflix", "clear": true})
			if err := den.Set(c.den); err != nil {
				t.Fatal(err)
			}
			r := h.move("living", "den", "--off")
			if st := h.state(); r.Code != 1 || !strings.Contains(r.Err, c.want) || st.App != "netflix" || len(st.Media) != 0 || st.Power != "Active" {
				t.Errorf("exit %d, %q; living: %s %v %s", r.Code, r.Err, st.App, st.Media, st.Power)
			}
		})
	}
}

// YouTube names no video when DIAL has no screen for it, so nothing is opened.
func TestMoveYouTubeThatSaysNothing(t *testing.T) {
	h, den := twoRooms(t)
	h.sim.Set(to{"app": baseYouTube, "dial_screens": false})
	r := h.move("living", "den")
	if r.Code != 1 || !strings.Contains(r.Err, "living") || len(den.State().Launches) != 0 || len(h.state().Media) != 0 {
		t.Errorf("exit %d, %q, den: %v", r.Code, r.Err, den.State().Launches)
	}
}

// A Fire TV says which app is on its screen, and it can pause what plays. Which video its YouTube app plays it doesn't
// say, so only YouTube itself opens on the other TV.
func TestMoveToAndFromAFireTV(t *testing.T) {
	if contract.OneLoopback() {
		t.Skip(contract.TwoSimulators)
	}
	h := newTV(t)
	den, err := firetvsim.Start(firetvsim.Options{Host: contract.Loopback(t), Port: firetvsim.FreePort, DIALPort: firetvsim.FreePort,
		SSDPPort: firetvsim.FreePort, TV: map[string]any{"no_prompt": true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { den.Close() })
	h.tvs("living", tvSettings("living", "lg", h.host), tvSettings("den", "firetv", den.Host(), fmt.Sprintf("api_port = %d", den.Port())))
	const netflix, launcher = "com.netflix.ninja", "com.amazon.tv.launcher"
	shows := func(living, app string) {
		t.Helper()
		h.sim.Set(to{"app": living, "clear": true})
		var playing any
		if app != launcher {
			playing = map[string]any{"package": app, "title": "Example film", "state": 3}
		}
		if err := den.Set(map[string]any{"app": app, "playing": playing, "clear": true}); err != nil {
			t.Fatal(err)
		}
	}

	shows("netflix", launcher)
	h.move("living", "den").Want(0, "Moving playback from living to den…\n"+
		"Netflix is open on den. Find the show in its own list of what to continue watching. living is paused.\n", "")
	if st := den.State(); st.App != netflix || !slices.Equal(h.state().Media, []string{"pause"}) {
		t.Errorf("den shows %q, living was told %q", st.App, h.state().Media)
	}

	shows(baseHomeApp, netflix)
	h.move("den", "living").Want(0, "Moving playback from den to living…\n"+
		"Netflix is open on living. Find the show in its own list of what to continue watching. den is paused.\n", "")
	if st := den.State(); h.state().App != "netflix" || st.Playing.State != 2 {
		t.Errorf("living shows %q, den has %+v, keys %v", h.state().App, *st.Playing, st.Keys)
	}

	shows(baseHomeApp, netflix)
	h.move("den", "living", "--off").Want(0, "Moving playback from den to living…\n"+
		"Netflix is open on living. Find the show in its own list of what to continue watching. den is off.\n", "")
	if st := den.State(); st.Power != "Asleep" {
		t.Errorf("den is %s", st.Power)
	}
	h.move("living", "den").Want(1, "Moving playback from living to den…\n", "rimokon: den is off; turn it on first\n")
	if err := den.Set(map[string]any{"power": "Awake"}); err != nil {
		t.Fatal(err)
	}

	shows(baseHomeApp, firetvsim.YouTube)
	h.move("den", "living").Want(0, "Moving playback from den to living…\n"+
		"YouTube is open on living, but den didn't say which video it's at. Find it in YouTube's history. den is paused.\n", "")
	shows("netflix", launcher)
	h.move("den", "living").Want(1, "Moving playback from den to living…\n", "rimokon: den shows no app, so there's nothing to move\n")
	shows("cdp-30", launcher)
	h.move("living", "den").Want(1, "Moving playback from living to den…\n", "rimokon: den hasn't got Plex\n")
}
