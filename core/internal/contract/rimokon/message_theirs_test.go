//go:build linux || darwin

package rimokon

import (
	"fmt"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	dlnasim "github.com/eyadsibai/rimokon/core/internal/sim/dlna"
)

// dlnaMessageHome has den, a TV that's reached over DLNA alone.
func dlnaMessageHome(t *testing.T) (*contract.Home, *dlnasim.Sim) {
	t.Helper()
	h := contract.New(t)
	tv, err := dlnasim.Start(dlnasim.Options{Host: contract.Loopback(t, 1900), Name: "TV"})
	must(t, err)
	t.Cleanup(func() { must(t, tv.Close()) })
	h.ConfigTOML("default='den'\n[cast]\ndlna_port=0\n[tv.den]\nkind='dlna'\nhost=" + contract.TOMLString(tv.Host()) + "\n")
	return h, tv
}

// ends finishes a message that's up, and says how the command has to end then.
func ends(h *contract.Home, p *contract.Process, how string) (code int) {
	if how == "Ctrl-C" {
		p.Signal(syscall.SIGINT)
		return -int(syscall.SIGINT)
	}
	h.Beam("message", "--clear").Want(0, "", "")
	return 0
}

// A video that somebody else has sent over the message plays on, and nothing is opened over it: the app in
// front of the LG is the one that plays theirs.
func TestMessageLeavesAnothersVideoAlone(t *testing.T) {
	for _, kind := range []string{"lg", "dlna"} {
		for _, how := range []string{"--clear", "Ctrl-C"} {
			t.Run(kind+" "+how, func(t *testing.T) {
				var h *contract.Home
				var host string
				var on func() (url, state string, actions []string, launches int)
				if kind == "lg" {
					home, tv := screenHome(t)
					h, host = home, tv.Host()
					on = func() (string, string, []string, int) {
						st := tv.State()
						return st.DLNA.URI, st.DLNA.State, st.DLNA.Actions, len(st.Launches)
					}
				} else {
					home, tv := dlnaMessageHome(t)
					h, host = home, tv.Host()
					on = func() (string, string, []string, int) {
						st := tv.State()
						return st.URI, st.State, st.Actions, 0
					}
				}
				messageRenderer(t, h)
				p := h.Start("message", "--for", "10m", "Dinner")
				waitScreen(t, h, p, "Showing message")
				theirs := contract.PlaysTheirs(t, host)
				code := ends(h, p, how)
				if r := p.Wait(); r.Code != code || r.Err != "" {
					t.Errorf("%+v, not exit %d", r, code)
				}
				if url, state, actions, launches := on(); url != theirs || state != "PLAYING" || slices.Contains(actions, "Stop") || launches != 0 {
					t.Errorf("theirs isn't left alone: %s %s, %v, %d apps opened", url, state, actions, launches)
				}
			})
		}
	}
}

// The same while the TV still loads the message: it isn't paused for it either, and the command says why the
// message isn't on.
func TestMessageIsReplacedWhileItLoads(t *testing.T) {
	h, tv := dlnaMessageHome(t)
	messageRenderer(t, h)
	tv.SaysLoading("TRANSITIONING")
	p := h.Start("message", "Dinner")
	h.Within(30*time.Second, "the message on the TV", func() bool { return p.Ended() || tv.State().State == "PLAYING" })
	if p.Ended() {
		t.Fatalf("%+v", p.Wait())
	}
	theirs := contract.PlaysTheirs(t, tv.Host())
	tv.SaysLoading("")
	r := p.Wait()
	if r.Code != 1 || r.Out != "" || !strings.HasSuffix(r.Err, "another video came on before the message appeared\n") {
		t.Errorf("%+v", r)
	}
	if st := tv.State(); st.URI != theirs || st.State != "PLAYING" || slices.Contains(st.Actions, "Pause") || slices.Contains(st.Actions, "Stop") {
		t.Errorf("theirs isn't left alone: %s %s, %v", st.URI, st.State, st.Actions)
	}
}

// Ctrl-C takes the message off a Cast device, also when the device takes it only after that.
func TestMessageCastInterrupt(t *testing.T) {
	for _, phase := range []string{"loading", "showing", "theirs"} {
		t.Run(phase, func(t *testing.T) {
			h, tv := castMessageHome(t, "chromecast")
			messageRenderer(t, h)
			tv.Set(map[string]any{"hold_load_reply": phase == "loading"})
			p := h.Start("message", "--for", "10m", "Dinner")
			if phase == "loading" {
				h.Within(30*time.Second, "the load", func() bool { return p.Ended() || slices.Contains(seen(tv).touched(), "LOAD") })
			} else {
				waitScreen(t, h, p, "Showing message")
			}
			if phase == "theirs" {
				tv.Set(map[string]any{"foreign": "load"})
			}
			p.Signal(syscall.SIGINT)
			tv.Set(map[string]any{"hold_load_reply": false})
			if r := p.Wait(); r.Code != -int(syscall.SIGINT) || r.Err != "" {
				t.Errorf("%+v", r)
			}
			st := seen(tv)
			sent := st.touched()
			if phase == "theirs" {
				if st.Media.State != "PLAYING" || fmt.Sprint(sent) != "[LAUNCH LOAD PAUSE]" {
					t.Errorf("theirs isn't left alone: %s, sent %v", st.Media.State, sent)
				}
			} else if st.Media.State != "" || sent[len(sent)-1] != "STOP" {
				t.Errorf("the message is still on: %q, sent %v", st.Media.State, sent)
			}
		})
	}
}
