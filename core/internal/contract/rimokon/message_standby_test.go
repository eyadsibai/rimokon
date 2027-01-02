//go:build linux || darwin

package rimokon

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	castsim "github.com/eyadsibai/rimokon/core/internal/sim/cast"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// ourClip is a command that shows a clip of ours on a TV: what it says when that's on, and what it says and exits with
// for a TV that's off. asks is how often a Cast device is asked, at least, before the clip goes out.
type ourClip struct {
	args        []string
	shows, lost string
	code, asks  int
}

var ourClips = []ourClip{
	// Before the picture is made, after it, and on the connection that the message goes out on
	{[]string{"message", "--for", "1m", "Dinner"}, "Showing message", "the message wasn't shown", 3, 3},
	// Before the first pattern is made, and after it
	{[]string{"test-screen"}, "1/9: White", "nothing was shown", 1, 2},
}

// drawn has FFmpeg make the clip. What's in a pattern doesn't matter here.
func (c ourClip) drawn(t *testing.T, h *contract.Home) {
	t.Helper()
	if c.args[0] == "message" {
		messageRenderer(t, h)
		return
	}
	h.Stub("ffmpeg", `for path do :; done; printf 'simulated pattern' > "$path"`)
}

// end has the command end by what its user does.
func (c ourClip) end(h *contract.Home, p *contract.Process) *contract.Result {
	if c.args[0] == "message" {
		h.Rimokon("message", "--clear").Want(0, "", "")
	} else {
		p.Write("stop\n")
	}
	return p.Wait()
}

// loaded is how often the TV was given a video.
func loaded(tv *lg.Sim) (n int) {
	for _, action := range tv.State().DLNA.Actions {
		if action == "SetAVTransportURI" {
			n++
		}
	}
	return n
}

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
func TestOurClipsDontWakeACastTV(t *testing.T) {
	const byHand = "Turn it on with its own remote."
	for _, c := range ourClips {
		for _, tc := range []struct{ name, kind, tv, advice string }{
			{"a Chromecast", "chromecast", "the den TV", byHand},
			// Not paired, so its own protocol says nothing
			{"an Android TV", "androidtv", "the den TV", "To turn it on: rimokon -t den on"},
			// Another TV than the one set up: neither that one's name nor its on is the one to give
			{"RIMOKON_CAST_HOST", "androidtv", "the TV", byHand},
		} {
			t.Run(c.args[0]+" on "+tc.name, func(t *testing.T) {
				h, tv := castMessageHome(t, tc.kind)
				if tc.name == "RIMOKON_CAST_HOST" {
					h.ConfigTOML("default='den'\n[cast]\ndlna_port=0\n[tv.den]\nkind='androidtv'\ncast='yes'\nhost='" + nobody + "'\n")
					h = h.With("RIMOKON_CAST_HOST=" + tv.Host())
				}
				tv.Set(map[string]any{"standby": true})
				h.ForbidTools("ffmpeg")
				r := h.Rimokon(c.args...)
				if want := tc.tv + " is off, so " + c.lost + ". " + tc.advice + "\n"; r.Code != c.code || r.Out != "" || !strings.HasSuffix(r.Err, want) {
					t.Errorf("%+v, not exit %d and %q", r, c.code, want)
				}
				if st := seen(tv); !st.Standby || st.App != "" || len(st.touched()) != 0 {
					t.Errorf("the TV was sent %q, standby %v", st.touched(), st.Standby)
				}
			})
		}
	}
}

// However far the command has got when somebody turns the TV off, it isn't turned on again.
func TestOurClipsOnACastTVTurnedOffBeforeTheLoad(t *testing.T) {
	for _, c := range ourClips {
		t.Run(c.args[0], func(t *testing.T) {
			h, tv := castMessageHome(t, "chromecast")
			c.drawn(t, h)
			refused := 0
			for n := 1; ; n++ {
				if n > 12 {
					t.Fatal("it never came on")
				}
				// It's turned off once it has said n times that it's on
				tv.Set(map[string]any{"clear": true, "app": "", "standby": false, "standby_after": n})
				p := h.Start(c.args...)
				h.Within(time.Minute, "an answer", func() bool { return p.Ended() || strings.Contains(p.Out(), c.shows) })
				if !p.Ended() {
					c.end(h, p)
					break
				}
				r, st := p.Wait(), seen(tv)
				if r.Code != c.code || strings.Contains(r.Out, c.shows) || !strings.HasSuffix(r.Err, "the den TV is off, so "+c.lost+". Turn it on with its own remote.\n") {
					t.Errorf("turned off after %d answers: %+v", n, r)
				}
				if !st.Standby || len(st.touched()) != 0 {
					t.Errorf("turned off after %d answers: the TV was sent %q, standby %v", n, st.touched(), st.Standby)
				}
				refused++
			}
			if refused < c.asks {
				t.Errorf("the TV was asked only %d times before the clip went out", refused)
			}
		})
	}
}

// A TV that's on another input is on. One that says nothing over HDMI-CEC can't be known to be off.
func TestOurClipsAreShownUnlessTheCastTVSaysItSleeps(t *testing.T) {
	for _, c := range ourClips {
		for _, says := range []string{"inactive_input", "no_cec"} {
			t.Run(c.args[0]+" "+says, func(t *testing.T) {
				h, tv := castMessageHome(t, "chromecast")
				c.drawn(t, h)
				tv.Set(map[string]any{says: true})
				p := h.Start(c.args...)
				waitScreen(t, h, p, c.shows)
				r := c.end(h, p)
				r.Want(0, r.Out, "")
			})
		}
	}
}

// One that takes the connection and says nothing may be off: nothing is made for it, and it's sent nothing.
func TestOurClipsToASilentCastDevice(t *testing.T) {
	for _, c := range ourClips {
		t.Run(c.args[0], func(t *testing.T) {
			h, tv := castMessageHome(t, "chromecast")
			tv.Set(map[string]any{"silent": true})
			h.ForbidTools("ffmpeg")
			r := h.Rimokon(c.args...)
			if r.Code != c.code || r.Out != "" || !strings.HasSuffix(r.Err, "the den TV is off or can't be reached, so "+c.lost+". Turn it on with its own remote.\n") {
				t.Errorf("%+v", r)
			}
			if st := seen(tv); len(st.touched()) != 0 {
				t.Errorf("the TV was sent %q", st.touched())
			}
		})
	}
}

// offLG is how an LG is off, or its picture, and how that's said, with what was lost by it.
var offLG = map[string]string{
	"Active Standby": "the living TV is off, so %s. To turn it on: rimokon -t living on\n",
	"Screen Off":     "the living TV has its picture off, so %s. To turn it on: rimokon -t living tv screen on\n",
}

// leftOff is that an LG is still off as it was, with nothing opened on it and our clip stopped. It was given so many.
func leftOff(t *testing.T, tv *lg.Sim, power string, clips int) {
	t.Helper()
	if st, n := tv.State(), loaded(tv); n != clips || st.Power != power || len(st.Launches) != 0 || st.DLNA.State != "STOPPED" {
		t.Errorf("the TV is %q and %s, was given %d videos, not %d, and asked to open %v", st.Power, st.DLNA.State, n, clips, st.Launches)
	}
}

// Somebody turned the LG off, or its picture, while our clip was on. Opening what was on before could
// turn it on again.
func TestOurClipsLeaveAnLGOff(t *testing.T) {
	for _, c := range ourClips {
		for power := range offLG {
			t.Run(c.args[0]+", "+power, func(t *testing.T) {
				h, tv := screenHome(t)
				c.drawn(t, h)
				p := h.Start(c.args...)
				waitScreen(t, h, p, c.shows)
				must(t, tv.Set(map[string]any{"power": power}))
				r := c.end(h, p)
				r.Want(0, r.Out, "")
				leftOff(t, tv, power, 1)
			})
		}
	}
}

// It may not name our clip any more. That has gone with the picture then: it's no error, and nobody else has the TV.
func TestOurClipsOnAnLGThatsOffAndNamesNothing(t *testing.T) {
	for _, c := range ourClips {
		t.Run(c.args[0], func(t *testing.T) {
			h, tv := screenHome(t)
			c.drawn(t, h)
			p := h.Start(c.args...)
			waitScreen(t, h, p, c.shows)
			said := p.Out()
			must(t, tv.Set(map[string]any{"power": "Active Standby"}))
			tv.Names(func(string) string { return "" })
			c.end(h, p).Want(0, said, "")
			if st := tv.State(); st.Power != "Active Standby" || len(st.Launches) != 0 {
				t.Errorf("the TV is %q, asked to open %v", st.Power, st.Launches)
			}
		})
	}
}

// An LG may hang over our clip, and is then given it once more. Not if somebody has turned it off meanwhile, or its
// picture, as that could turn it on again. Nobody has seen the clip then, which is said.
func TestOurClipsArentGivenAgainToAnLGThatsOff(t *testing.T) {
	for _, c := range ourClips {
		for power, why := range offLG {
			t.Run(c.args[0]+", "+power, func(t *testing.T) {
				h, tv := screenHome(t)
				c.drawn(t, h)
				tv.HangStarts(1)
				p := h.Start(c.args...)
				h.Within(30*time.Second, "the clip on its way", func() bool { return p.Ended() || slices.Contains(tv.State().DLNA.Actions, "Play") })
				must(t, tv.Set(map[string]any{"power": power}))
				if r := p.Wait(); r.Code != c.code || strings.Contains(r.Out, c.shows) || !strings.HasSuffix(r.Err, ": "+fmt.Sprintf(why, c.lost)) {
					t.Errorf("%+v", r)
				}
				leftOff(t, tv, power, 1)
			})
		}
	}
}

// Nor does the next pattern go to a TV that has been turned off since the last one.
func TestNoNextPatternOnATVThatsOff(t *testing.T) {
	for power, why := range offLG {
		t.Run(power, func(t *testing.T) {
			h, tv := screenHome(t)
			p := h.Start("test-screen")
			waitScreen(t, h, p, "White")
			must(t, tv.Set(map[string]any{"power": power}))
			p.Write("next\n")
			r := p.Wait()
			r.Want(1, r.Out, "rimokon: "+fmt.Sprintf(why, "nothing was shown"))
			leftOff(t, tv, power, 1)
		})
	}
	t.Run("a Chromecast", func(t *testing.T) {
		h, tv := castMessageHome(t, "chromecast")
		h.Stub("ffmpeg", `for path do :; done; printf 'simulated pattern' > "$path"`)
		p := h.Start("test-screen")
		waitScreen(t, h, p, "White")
		tv.Set(map[string]any{"standby": true})
		p.Write("next\n")
		r := p.Wait()
		r.Want(1, r.Out, "rimokon: the den TV is off, so nothing was shown. Turn it on with its own remote.\n")
		if st := seen(tv); !st.Standby || strings.Count(strings.Join(st.touched(), " "), "LOAD") != 1 || st.Media.State != "" {
			t.Errorf("the TV was sent %q, standby %v, and is %q", st.touched(), st.Standby, st.Media.State)
		}
	})
}
