//go:build linux || darwin

package rimokon

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	castsim "github.com/eyadsibai/rimokon/core/internal/sim/cast"
)

// castSeen is what a simulated Cast device says of itself, as far as a message matters.
type castSeen struct {
	Standby  bool
	App      string
	Messages []struct{ NS, Type string }
	Media    struct{ State, Content string }
}

// touched is what was sent to the device, but for questions.
func (s castSeen) touched() (sent []string) {
	for _, m := range s.Messages {
		if m.NS != "tp.connection" && m.NS != "tp.heartbeat" && m.Type != "GET_STATUS" {
			sent = append(sent, m.Type)
		}
	}
	return sent
}

func seen(tv *contract.Sim) (st castSeen) {
	tv.State(&st)
	return st
}

// castMessageHome has a TV of this kind, den, that's sent videos over Google Cast.
func castMessageHome(t *testing.T, kind string) (*contract.Home, *contract.Sim) {
	t.Helper()
	h := contract.New(t)
	tv := contract.NewSim(t, func() (contract.Simulator, error) {
		return castsim.Start(castsim.Options{Host: contract.Loopback(t, castsim.CastPort, castsim.HTTPSPort, castsim.HTTPPort)})
	})
	cast := ""
	if kind != "chromecast" {
		cast = "cast='yes'\n"
	}
	h.ConfigTOML("default='den'\n[cast]\ndlna_port=0\n[tv.den]\nkind='" + kind + "'\n" + cast + "host=" + contract.TOMLString(tv.Host()) + "\n")
	return h.With("NO_PROXY="+tv.Host(), "no_proxy="+tv.Host()), tv
}

// Launching an app on a Cast device, or loading a video, turns on a TV that's in standby.
func TestMessageDoesNotWakeACastTV(t *testing.T) {
	const byHand = "Turn it on with its own remote."
	for _, tc := range []struct{ name, kind, tv, advice string }{
		{"a Chromecast", "chromecast", "the den TV", byHand},
		// Not paired, so its own protocol says nothing
		{"an Android TV", "androidtv", "the den TV", "To turn it on: rimokon -t den on"},
		// Another TV than the one set up: neither that one's name nor its on is the one to give
		{"CAST_HOST", "androidtv", "the TV", byHand},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, tv := castMessageHome(t, tc.kind)
			if tc.name == "CAST_HOST" {
				h.ConfigTOML("default='den'\n[cast]\ndlna_port=0\n[tv.den]\nkind='androidtv'\ncast='yes'\nhost='" + nobody + "'\n")
				h = h.With("CAST_HOST=" + tv.Host())
			}
			tv.Set(map[string]any{"standby": true})
			h.ForbidTools("ffmpeg")
			r := h.Beam("message", "Dinner")
			if want := tc.tv + " is off, so the message wasn't shown. " + tc.advice + "\n"; r.Code != 3 || r.Out != "" || !strings.HasSuffix(r.Err, want) {
				t.Errorf("%+v, not exit 3 and %q", r, want)
			}
			if st := seen(tv); !st.Standby || st.App != "" || len(st.touched()) != 0 {
				t.Errorf("the TV was sent %q, standby %v", st.touched(), st.Standby)
			}
		})
	}
}

// However far the command has got when somebody turns the TV off, it isn't turned on again.
func TestMessageCastTVTurnedOffBeforeTheLoad(t *testing.T) {
	h, tv := castMessageHome(t, "chromecast")
	messageRenderer(t, h)
	refused := 0
	for n := 1; ; n++ {
		if n > 12 {
			t.Fatal("the message never came on")
		}
		// It's turned off once it has said n times that it's on
		tv.Set(map[string]any{"clear": true, "app": "", "standby": false, "standby_after": n})
		p := h.Start("message", "--for", "1m", "Dinner")
		h.Within(time.Minute, "an answer", func() bool { return p.Ended() || strings.Contains(p.Out(), "Showing message") })
		if !p.Ended() {
			h.Beam("message", "--clear").Want(0, "", "")
			p.Wait()
			break
		}
		r, st := p.Wait(), seen(tv)
		if r.Code != 3 || r.Out != "" || !strings.HasSuffix(r.Err, "the den TV is off, so the message wasn't shown. Turn it on with its own remote.\n") {
			t.Errorf("turned off after %d answers: %+v", n, r)
		}
		if !st.Standby || len(st.touched()) != 0 {
			t.Errorf("turned off after %d answers: the TV was sent %q, standby %v", n, st.touched(), st.Standby)
		}
		refused++
	}
	// Before the picture is made, after it, and on the connection that the message goes out on
	if refused < 3 {
		t.Errorf("the TV was asked only %d times before the message went out", refused)
	}
}

// A TV that's on another input is on. One that says nothing over HDMI-CEC can't be known to be off.
func TestMessageIsShownUnlessTheCastTVSaysItSleeps(t *testing.T) {
	for _, says := range []string{"inactive_input", "no_cec"} {
		t.Run(says, func(t *testing.T) {
			h, tv := castMessageHome(t, "chromecast")
			messageRenderer(t, h)
			tv.Set(map[string]any{says: true})
			p := h.Start("message", "--for", "1m", "Dinner")
			waitScreen(t, h, p, "Showing message")
			h.Beam("message", "--clear").Want(0, "", "")
			p.Wait().Want(0, "Showing message for 1m0s. Press Ctrl-C to clear it.\n", "")
		})
	}
}

// One that takes the connection and says nothing may be off: nothing is made for it, and it's sent nothing.
func TestMessageToASilentCastDevice(t *testing.T) {
	h, tv := castMessageHome(t, "chromecast")
	tv.Set(map[string]any{"silent": true})
	h.ForbidTools("ffmpeg")
	r := h.Beam("message", "Dinner")
	if r.Code != 3 || !strings.HasSuffix(r.Err, "the den TV is off or can't be reached, so the message wasn't shown. Turn it on with its own remote.\n") {
		t.Errorf("%+v", r)
	}
	if st := seen(tv); len(st.touched()) != 0 {
		t.Errorf("the TV was sent %q", st.touched())
	}
}

// Somebody turned the LG off, or its picture, while the message was on. Opening what was on before could
// turn it on again.
func TestMessageLeavesAnLGOff(t *testing.T) {
	for _, power := range []string{"Active Standby", "Screen Off"} {
		t.Run(power, func(t *testing.T) {
			h, tv := screenHome(t)
			messageRenderer(t, h)
			p := h.Start("message", "--for", "1m", "Dinner")
			waitScreen(t, h, p, "Showing message")
			must(t, tv.Set(map[string]any{"power": power}))
			h.Beam("message", "--clear").Want(0, "", "")
			if r := p.Wait(); r.Code != 0 || r.Err != "" {
				t.Errorf("%+v", r)
			}
			if st := tv.State(); st.Power != power || len(st.Launches) != 0 || st.DLNA.State != "STOPPED" {
				t.Errorf("the TV is %q, asked to open %v, and the message is %q", st.Power, st.Launches, st.DLNA.State)
			}
		})
	}
}

// An LG may hang over a message, and is then given it once more. Not if somebody has turned it off meanwhile, or its
// picture, as that could turn it on again. Nobody has seen the message then, which is said.
func TestMessageIsntGivenAgainToAnLGThatsOff(t *testing.T) {
	for power, why := range map[string]string{
		"Active Standby": "is off, so the message wasn't shown. To turn it on: rimokon -t living on",
		"Screen Off":     "has its picture off, so the message wasn't shown. To turn it on: rimokon -t living tv screen on",
	} {
		t.Run(power, func(t *testing.T) {
			h, tv := screenHome(t)
			messageRenderer(t, h)
			tv.HangStarts(1)
			p := h.Start("message", "Dinner")
			h.Within(30*time.Second, "the message on its way", func() bool { return p.Ended() || slices.Contains(tv.State().DLNA.Actions, "Play") })
			must(t, tv.Set(map[string]any{"power": power}))
			if r := p.Wait(); r.Code != 3 || r.Out != "" || !strings.HasSuffix(r.Err, "the living TV "+why+"\n") {
				t.Errorf("%+v", r)
			}
			st, loads := tv.State(), 0
			for _, action := range st.DLNA.Actions {
				if action == "SetAVTransportURI" {
					loads++
				}
			}
			if loads != 1 || st.Power != power || len(st.Launches) != 0 || st.DLNA.State != "STOPPED" {
				t.Errorf("the TV is %q and %s, was given the message %d times and asked to open %v", st.Power, st.DLNA.State, loads, st.Launches)
			}
		})
	}
}
