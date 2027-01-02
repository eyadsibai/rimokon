//go:build linux || darwin

package rimokon

import (
	"context"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/message"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
	castsim "github.com/eyadsibai/rimokon/core/internal/sim/cast"
	dlnasim "github.com/eyadsibai/rimokon/core/internal/sim/dlna"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
	"github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

func messageRenderer(t *testing.T, h *contract.Home) {
	t.Helper()
	ffmpeg, err := message.FFmpeg(context.Background())
	contract.Need(t, err == nil, "message playback needs FFmpeg")
	h.Stub("ffmpeg", `printf '%s\n' "$@" >> "$HOME/render-args"
exec `+textfmt.ShellQuote(ffmpeg)+` "$@"`)
}

func TestMessageDurationAndClearUsage(t *testing.T) {
	h := contract.New(t)
	h.ConfigTOML("[broken")
	h.ForbidTools("ffmpeg")
	for _, args := range [][]string{{"--for", "4s", "text"}, {"--for", "601s", "text"}, {"--for", "0", "text"}, {"--for", "bad", "text"}, {"--clear", "text"}, {"--over", "--clear"}, {"--stdin", "--clear"}, {"--size", "large", "--clear"}, {"--stdin", "text"}, {}} {
		r := h.Rimokon(append([]string{"message"}, args...)...)
		if r.Code != 2 || strings.Contains(r.Err, "TOML") {
			t.Errorf("%v returned %+v", args, r)
		}
	}
	for _, args := range [][]string{{"message", "--help"}, {"help", "message"}} {
		r := h.Rimokon(args...)
		for _, part := range []string{"--save", "--clear", "--over", "--for", "15s", "5s", "10m", "--stdin", "exit 3"} {
			if r.Code != 0 || !strings.Contains(r.Out, part) {
				t.Errorf("missing %s in %v", part, args)
			}
		}
	}
}

func TestMessageLGShowsAndClearsOnlyItsOwnPicture(t *testing.T) {
	h, tv := screenHome(t)
	messageRenderer(t, h)
	h.Rimokon("message", "--clear").Want(0, "", "")
	if len(tv.State().DLNA.Actions) != 0 {
		t.Fatal("idle clear contacted the TV")
	}
	h.ConfigTOML("default = 'living'\n[cast]\ndlna_port = 0\n[tv.living]\nkind = 'lg'\nhost = " + contract.TOMLString(tv.Host()) + "\n[tv.other]\nkind = 'dlna'\nhost = '127.0.0.10'\n")
	p := h.Start("message", "--stdin", "--for", "1m")
	p.Write("Private dinner 123\n")
	p.CloseInput()
	waitScreen(t, h, p, "Showing message")
	st := tv.State().DLNA
	u, err := url.Parse(st.URI)
	if err != nil || !strings.HasSuffix(u.Path, ".mp4") || len(u.Path) < 24 || st.State != "PLAYING" || len(st.Fetches) == 0 {
		t.Fatalf("message film was not fetched and playing: %s", st.State)
	}
	if st.Notice != "" {
		t.Errorf("the TV writes %q over the message", st.Notice)
	}
	h.Rimokon("-t", "other", "message", "--clear").Want(0, "", "")
	if p.Ended() || tv.State().DLNA.State != "PLAYING" {
		t.Fatal("clear on a different TV ended this message")
	}
	if r := h.Rimokon("-t", "other", "message", "second"); r.Code != 1 || !strings.HasSuffix(r.Err, "a message is already on the living TV. To end it: rimokon -t living message --clear\n") {
		t.Fatalf("replaced the first message: %+v", r)
	}
	h.Rimokon("message", "--clear").Want(0, "", "")
	r := p.Wait()
	if r.Code != 0 || r.Err != "" {
		t.Fatalf("show: %+v", r)
	}
	last := tv.State()
	if last.DLNA.State != "STOPPED" || last.App != "com.webos.app.hdmi1" || len(last.Launches) != 1 {
		t.Fatalf("stop and restore: %s, %s, %v", last.DLNA.State, last.App, last.Launches)
	}
	for _, file := range []string{"render-args", "state/rimokon/rimokon.log"} {
		b, _ := os.ReadFile(h.Path(file))
		if strings.Contains(string(b)+r.Out+r.Err+st.URI, "Private dinner") {
			t.Fatal("exposed the message")
		}
	}
	if c, err := net.DialTimeout("tcp", u.Host, time.Second); err == nil {
		c.Close()
		t.Fatal("temporary server still listening")
	}
	if files, _ := filepath.Glob(h.Path("run/cast/message-*")); len(files) != 0 {
		t.Fatal("left message files behind")
	}
	h.Rimokon("message", "--clear").Want(0, "", "")
	if len(tv.State().Launches) != 1 {
		t.Fatal("second clear restored twice")
	}
}

// A TV's screen saver covers a video that's been paused for a while: a real LG's after 2 to 2.5 minutes, the simulated
// one's after 2 s here. A message and a pattern stay on the screen.
func TestOurClipsStayOnTheScreen(t *testing.T) {
	for what, args := range map[string][]string{"Showing message": {"message", "--for", "1m", "Dinner"}, "1/9: White": {"test-screen"}} {
		t.Run(args[0], func(t *testing.T) {
			h, tv := screenHome(t)
			if args[0] == "message" {
				messageRenderer(t, h)
			}
			p := h.Start(args...)
			waitScreen(t, h, p, what)
			time.Sleep(3 * time.Second)
			if st := tv.State().DLNA.State; p.Ended() || st != "PLAYING" || tv.Covered() {
				t.Errorf("3 s later the TV is %s, covered: %v", st, tv.Covered())
			}
			p.Signal(syscall.SIGINT)
			p.Wait()
		})
	}
}

// A TV may refuse our clip just after it stopped another, and take it a moment later. What it answered is said
// when it never does, and with RIMOKON_CAST_DEBUG what it answered to Play is in the log.
func TestOurClipsOnAnLGThatRefusesThem(t *testing.T) {
	for _, c := range []struct {
		name, shows, refused string
		args                 []string
	}{
		{"a message", "Showing message", "the TV didn't accept the message (HTTP 500, UPnP error 701)", []string{"message", "--for", "5s", "Dinner"}},
		{"a test pattern", "1/9: White", "the TV refused the screen pattern (HTTP 500, UPnP error 701)", []string{"test-screen"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, tv := screenHome(t)
			if c.args[0] == "message" {
				messageRenderer(t, h)
			}
			h = h.With("RIMOKON_CAST_DEBUG=1")
			tv.FailLoads(2, lg.PlayRefused)
			p := h.Start(c.args...)
			waitScreen(t, h, p, c.shows)
			if c.args[0] == "test-screen" { // and one after it, which the TV never takes
				tv.FailLoads(99, lg.PlayRefused)
				p.Write("next\n")
				if r := p.Wait(); r.Code != 1 || !strings.Contains(r.Err, c.refused) || strings.Contains(r.Out, "nother") {
					t.Errorf("the second pattern: %+v", r)
				}
			} else if r := p.Wait(); r.Code != 0 || r.Err != "" {
				t.Fatalf("one that's taken in the end: %+v", r)
			}
			if st := tv.State(); st.DLNA.State != "STOPPED" || st.App != "com.webos.app.hdmi1" {
				t.Errorf("after one that was shown the TV was left %s, with %s", st.DLNA.State, st.App)
			}
			log, _ := os.ReadFile(h.Path("state/cast/daemon.log"))
			if !regexp.MustCompile(`(?m)^(\d\d:\d\d:\d\d Load: HTTP 500, UPnP error 701 after \d+\.\ds\n){2}\d\d:\d\d:\d\d Play: answered after \d+\.\ds$`).Match(log) ||
				strings.Contains(string(log), "Dinner") {
				t.Errorf("what the TV answered isn't in the log:\n%s", log)
			}
			tv.FailLoads(99, lg.PlayRefused)
			r := h.Rimokon(c.args...)
			if r.Code != 1 || !strings.Contains(r.Err, c.refused) || strings.Contains(r.Out, "nother") {
				t.Errorf("one that's refused each time: %+v", r)
			}
			if st := tv.State(); st.DLNA.State != "STOPPED" || st.App != "com.webos.app.hdmi1" {
				t.Errorf("it left the TV %s, with %s", st.DLNA.State, st.App)
			}
		})
	}
}

// An LG may hold its answer to Play for half a minute, and show the clip meanwhile, or never: a message and a
// pattern are seen to play before the answer comes, and one that hangs is loaded again.
func TestOurClipsOnAnLGThatHoldsPlay(t *testing.T) {
	for _, c := range []struct {
		name  string
		load  lg.Load
		hangs int
	}{
		{"and shows the clip", lg.Load{Held: 30 * time.Second}, 0},
		{"and hangs", lg.Load{}, 1},
	} {
		for what, args := range map[string][]string{"Showing message": {"message", "--for", "5s", "Dinner"}, "1/9: White": {"test-screen"}} {
			t.Run(args[0]+" "+c.name, func(t *testing.T) {
				h, tv := screenHome(t, c.load)
				if args[0] == "message" {
					messageRenderer(t, h)
				}
				tv.HangStarts(c.hangs)
				p := h.Start(args...)
				asked := time.Now()
				waitScreen(t, h, p, what)
				if took := time.Since(asked); took > 20*time.Second {
					t.Errorf("it took %v", took)
				}
				if args[0] == "test-screen" {
					p.Write("stop\n")
				}
				if r := p.Wait(); r.Code != 0 || r.Err != "" {
					t.Errorf("%+v", r)
				}
				st := tv.State()
				loads := 0
				for _, action := range st.DLNA.Actions {
					if action == "SetAVTransportURI" {
						loads++
					}
				}
				if loads != 1+c.hangs || st.DLNA.State != "STOPPED" || st.App != "com.webos.app.hdmi1" {
					t.Errorf("%d loads; it left the TV %s, with %s", loads, st.DLNA.State, st.App)
				}
				log, _ := os.ReadFile(h.Path("state/rimokon/rimokon.log"))
				if said := strings.Contains(string(log), " WARN ") && strings.Contains(string(log), "giving it once more"); said != (c.hangs > 0) {
					t.Errorf("the log:\n%s", log)
				}
			})
		}
	}
}

func TestMessageDLNAExpires(t *testing.T) {
	h := contract.New(t)
	tv, err := dlnasim.Start(dlnasim.Options{Host: contract.Loopback(t, 1900), Name: "TV"})
	must(t, err)
	t.Cleanup(func() { must(t, tv.Close()) })
	h.ConfigTOML("default='den'\n[cast]\ndlna_port=0\n[tv.den]\nkind='dlna'\nhost=" + contract.TOMLString(tv.Host()) + "\n")
	messageRenderer(t, h)
	p := h.Start("message", "--for", "5s", "Dinner")
	waitScreen(t, h, p, "Showing message")
	start := time.Now()
	first := tv.State().URI
	if r := p.Wait(); r.Code != 0 || time.Since(start) < 4500*time.Millisecond || tv.State().State != "STOPPED" {
		t.Fatalf("expiry: %+v (%s)", r, tv.State().State)
	}
	p = h.Start("message", "Dinner")
	waitScreen(t, h, p, "Showing message")
	if tv.State().URI == first {
		t.Fatal("message URL reused")
	}
	p.Signal(syscall.SIGINT)
	if r := p.Wait(); r.Code != -int(syscall.SIGINT) || tv.State().State != "STOPPED" {
		t.Fatalf("interrupt: %+v", r)
	}
}

func TestMessageCastOwnership(t *testing.T) {
	for name, takeover := range map[string]bool{"ours": false, "taken over": true} {
		t.Run(name, func(t *testing.T) {
			h := contract.New(t)
			tv := contract.NewSim(t, func() (contract.Simulator, error) {
				return castsim.Start(castsim.Options{Host: contract.Loopback(t, castsim.CastPort, castsim.HTTPSPort, castsim.HTTPPort)})
			})
			h = h.With("NO_PROXY="+tv.Host(), "no_proxy="+tv.Host())
			h.ConfigTOML("default='den'\n[cast]\ndlna_port=0\n[tv.den]\nkind='chromecast'\nhost=" + contract.TOMLString(tv.Host()) + "\n")
			messageRenderer(t, h)
			p := h.Start("message", "Dinner")
			waitScreen(t, h, p, "Showing message")
			if takeover {
				tv.Set(map[string]any{"foreign": "load"})
			}
			h.Rimokon("message", "--clear").Want(0, "", "")
			if r := p.Wait(); r.Code != 0 {
				t.Fatalf("cast: %+v", r)
			}
			var st struct {
				Messages []struct{ NS, Type string }
				Media    struct{ State string }
			}
			tv.State(&st)
			var actions []string
			for _, m := range st.Messages {
				if m.NS == "media" && m.Type != "GET_STATUS" {
					actions = append(actions, m.Type)
				}
			}
			want := []string{"LOAD"}
			if !takeover {
				want = append(want, "STOP")
			}
			if !slices.Equal(actions, want) || takeover && st.Media.State != "PLAYING" {
				t.Fatalf("Cast effects %v, state %s", actions, st.Media.State)
			}
		})
	}
}

func TestMessageLGInterruptAndTakeover(t *testing.T) {
	for _, phase := range []string{"during-load", "showing", "another-app"} {
		t.Run(phase, func(t *testing.T) {
			var load lg.Load
			if phase == "during-load" {
				load = lg.Load{Held: time.Minute, Unknown: time.Hour}
			}
			h, tv := screenHome(t, load)
			messageRenderer(t, h)
			p := h.Start("message", "Dinner")
			if phase == "during-load" {
				h.Within(30*time.Second, "message loading", func() bool { return p.Ended() || tv.State().DLNA.State == "PLAYING" })
				if p.Ended() {
					t.Fatalf("message never loaded: %v", p.Wait())
				}
			} else {
				waitScreen(t, h, p, "Showing message")
			}
			if phase == "another-app" {
				must(t, tv.Set(map[string]any{"app": "youtube.leanback.v4"}))
			}
			p.Signal(syscall.SIGINT)
			if r := p.Wait(); r.Code != -int(syscall.SIGINT) {
				t.Fatalf("interrupt: %+v", r)
			}
			st := tv.State()
			if phase == "another-app" {
				if len(st.Launches) != 0 || st.App != "youtube.leanback.v4" {
					t.Fatal("restored over a new app")
				}
			} else if st.DLNA.State != "STOPPED" || len(st.Launches) != 1 {
				t.Fatal("message not stopped and input restored")
			}
		})
	}
}

func TestMessageDoesNotWakeLG(t *testing.T) {
	for power, why := range map[string]string{
		"Active Standby": "is off, so the message wasn't shown. To turn it on: rimokon -t living on",
		"Screen Off":     "has its picture off, so the message wasn't shown. To turn it on: rimokon -t living tv screen on",
		"off":            "is off or can't be reached, so the message wasn't shown. To turn it on: rimokon -t living on",
	} {
		t.Run(power, func(t *testing.T) {
			h, tv := screenHome(t)
			must(t, tv.Set(map[string]any{"power": power}))
			h.ForbidTools("ffmpeg")
			h.Rimokon("message", "Dinner").Want(3, "", "rimokon: the living TV "+why+"\n")
			st := tv.State()
			if st.Power != power || len(st.Launches) != 0 || slices.Contains(st.DLNA.Actions, "SetAVTransportURI") {
				t.Fatalf("tried to show a message when power was %q", st.Power)
			}
		})
	}
}

func TestMessageSamsungStandby(t *testing.T) {
	h := contract.New(t)
	tv := contract.NewSim(t, func() (contract.Simulator, error) {
		return samsung.Start(samsung.Options{Host: contract.Loopback(t, samsung.Ports...)})
	})
	h.ConfigTOML("default='den'\n[tv.den]\nkind='samsung'\nhost=" + contract.TOMLString(tv.Host()) + "\n")
	tv.Set(map[string]any{"power": "standby"})
	h.ForbidTools("ffmpeg")
	h.Rimokon("message", "Dinner").Want(3, "", "rimokon: the den TV is off, so the message wasn't shown. To turn it on: rimokon -t den on\n")
}

const nobody = "127.0.0.9" // a loopback address nothing answers on

func TestMessageCastHostWinsOverDriverAddress(t *testing.T) {
	h, tv := screenHome(t)
	must(t, tv.Set(map[string]any{"power": "Screen Off"}))
	h.ForbidTools("ffmpeg")
	h.With("RIMOKON_CAST_HOST="+tv.Host(), "RIMOKON_LG_HOST="+nobody).Rimokon("message", "Dinner").
		Want(3, "", "rimokon: the living TV has its picture off, so the message wasn't shown. To turn it on: rimokon -t living tv screen on\n")
}

func TestMessageDoesNotRetryARejectedKey(t *testing.T) {
	h, tv := screenHome(t)
	before := tv.State().Registrations
	must(t, tv.Set(map[string]any{"forget": true, "pairing": "deny"}))
	h.ForbidTools("ffmpeg")
	r := h.Rimokon("message", "Dinner")
	st := tv.State()
	if r.Code != 1 || !strings.Contains(r.Err, "pair") || st.Registrations != before+1 || st.Paired != 0 || len(st.DLNA.Actions) != 0 {
		t.Fatalf("forgotten key: %+v, registrations %d, paired %d", r, st.Registrations-before, st.Paired)
	}
}

func TestMessageRefusesAnotherLGAtTheSavedAddress(t *testing.T) {
	for _, via := range []string{"saved", "RIMOKON_CAST_HOST", "RIMOKON_LG_HOST", "both", "different LG override", "no key"} {
		t.Run(via, func(t *testing.T) {
			h, tv := screenHome(t)
			h.ConfigTOML("default='living'\n[tv.living]\nkind='lg'\nhost=" + contract.TOMLString(tv.Host()) + "\nmac='aa:bb:cc:dd:ee:ff'\n")
			h.Stub("ip", `echo "$3 dev lan0 lladdr `+lg.DefaultMAC+` REACHABLE"`)
			h.ForbidTools("ffmpeg")
			before := tv.State()
			switch via {
			case "RIMOKON_CAST_HOST", "RIMOKON_LG_HOST":
				h = h.With(via + "=" + tv.Host())
			case "both":
				h = h.With("RIMOKON_CAST_HOST="+tv.Host(), "RIMOKON_LG_HOST="+tv.Host())
			case "different LG override":
				h = h.With("RIMOKON_CAST_HOST="+tv.Host(), "RIMOKON_LG_HOST="+nobody)
			case "no key":
				must(t, os.Remove(h.Path("config/rimokon/keys/living.lg-client-key")))
				h = h.With("RIMOKON_CAST_HOST=" + tv.Host())
			}
			r := h.Rimokon("message", "Dinner")
			st := tv.State()
			if r.Code != 1 || r.Err != "rimokon: message failed: another device answers at the TV's address. Run rimokon setup to confirm the TV\n" ||
				st.Registrations != before.Registrations || len(st.Launches) != 0 || len(st.DLNA.Actions) != 0 {
				t.Fatalf("wrong receiver: %d extra registrations, actions %v, %+v", st.Registrations-before.Registrations, st.DLNA.Actions, r)
			}
		})
	}
}

func TestMessageCastDeliveryBoundary(t *testing.T) {
	for _, phase := range []string{"unreachable", "unreachable DLNA", "refused load"} {
		t.Run(phase, func(t *testing.T) {
			h := contract.New(t)
			kind, ports := "chromecast", []int{castsim.CastPort, castsim.HTTPSPort, castsim.HTTPPort}
			if phase == "unreachable DLNA" {
				kind, ports = "dlna", []int{1900}
			}
			host := contract.Loopback(t, ports...)
			h.ConfigTOML("default='den'\n[cast]\ndlna_port=0\n[tv.den]\nkind='" + kind + "'\nhost=" + contract.TOMLString(host) + "\n")
			messageRenderer(t, h)
			if phase != "refused load" {
				r := h.Rimokon("message", "Dinner")
				if r.Code != 3 || !strings.HasSuffix(r.Err, "the den TV is off or can't be reached, so the message wasn't shown. Turn it on with its own remote.\n") {
					t.Fatalf("before sending: %+v", r)
				}
				return
			}
			tv := contract.NewSim(t, func() (contract.Simulator, error) {
				return castsim.Start(castsim.Options{Host: host})
			})
			tv.Set(map[string]any{"refuse_load": true})
			r := h.Rimokon("message", "Dinner")
			var st struct{ Messages []struct{ Type string } }
			tv.State(&st)
			if r.Code != 1 || !strings.Contains(r.Err, "the TV didn't accept the message\n") || !slices.ContainsFunc(st.Messages, func(m struct{ Type string }) bool { return m.Type == "LOAD" }) {
				t.Fatalf("after sending: %+v, actions %v", r, st.Messages)
			}
		})
	}
}

func TestMessageInterruptWhileReading(t *testing.T) {
	h := contract.New(t)
	p := h.Start("message", "--stdin", "--save", h.Path("out.png"))
	// Send the signal after the child has installed its cancellation handler.
	p.Write("part")
	time.Sleep(200 * time.Millisecond)
	// The writer stays open just as it would for an interactive message.
	p.Signal(syscall.SIGINT)
	select {
	case <-time.After(2 * time.Second):
		if !p.Ended() {
			p.CloseInput()
			p.Wait()
			t.Fatal("Ctrl-C blocked on the input writer")
		}
	case <-t.Context().Done():
		t.Fatal(t.Context().Err())
	}
	if r := p.Wait(); r.Code != -int(syscall.SIGINT) {
		t.Fatalf("interrupt: %+v", r)
	}
}

func TestMessageInterruptDuringRender(t *testing.T) {
	h, tv := screenHome(t)
	h.Stub("ffmpeg", `echo rendering > "$HOME/rendering"
exec sleep 45`)
	p := h.Start("message", "Dinner")
	h.Until("rendering", func() bool { _, err := os.Stat(h.Path("rendering")); return err == nil })
	p.Signal(syscall.SIGINT)
	if r := p.Wait(); r.Code != -int(syscall.SIGINT) || slices.Contains(tv.State().DLNA.Actions, "SetAVTransportURI") {
		t.Errorf("interrupted render: %+v", r)
	}
	if files, _ := filepath.Glob(h.Path("run/cast/message-*")); len(files) != 0 {
		t.Fatal("temporary message files left behind")
	}
}

func TestMessageLeavesAChangedAppDuringLoading(t *testing.T) {
	h, tv := screenHome(t, lg.Load{Held: time.Second, Unknown: time.Second})
	messageRenderer(t, h)
	p := h.Start("message", "--for", "5s", "Dinner")
	h.Within(15*time.Second, "receiver loading", func() bool { return p.Ended() || tv.State().DLNA.State == "PLAYING" })
	if p.Ended() {
		t.Fatalf("message never started %v", p.Wait())
	}
	must(t, tv.Set(map[string]any{"app": "youtube.leanback.v4"}))
	r := p.Wait()
	st := tv.State()
	if r.Code != 1 || !strings.Contains(r.Err, "another app") || !strings.Contains(r.Err, "before") || st.App != "youtube.leanback.v4" || len(st.Launches) != 0 {
		t.Fatalf("overrode the app opened during load: %s, %v, %+v", st.App, st.Launches, r)
	}
}

// While a message is on, the app in front is one of the LG's own players, and not someone's
// choice: which one depends on the model.
func TestMessageIsShownByAnyOfTheLGsPlayers(t *testing.T) {
	h, tv := screenHome(t, lg.Load{Held: time.Second, Unknown: time.Second})
	messageRenderer(t, h)
	for _, player := range []string{"com.webos.app.mediaplayer", "com.webos.app.mediadiscovery", "com.webos.app.photovideo"} {
		must(t, tv.Set(map[string]any{"app": "com.webos.app.hdmi1"}))
		before := len(tv.State().Launches)
		p := h.Start("message", "--for", "1m", "Dinner")
		h.Within(15*time.Second, "receiver loading", func() bool { return p.Ended() || tv.State().DLNA.State == "PLAYING" })
		must(t, tv.Set(map[string]any{"app": player}))
		waitScreen(t, h, p, "Showing message")
		h.Rimokon("message", "--clear").Want(0, "", "")
		r := p.Wait()
		if st := tv.State(); r.Code != 0 || r.Err != "" || st.App != "com.webos.app.hdmi1" || len(st.Launches) != before+1 {
			t.Fatalf("%s: %+v, then %s, %v", player, r, st.App, st.Launches)
		}
	}
}

func messageRendering(t *testing.T) (*contract.Home, *lg.Sim, *contract.Process) {
	t.Helper()
	h, tv := screenHome(t)
	ff, err := message.FFmpeg(context.Background())
	contract.Need(t, err == nil, "message needs FFmpeg")
	h.Stub("ffmpeg", `touch "$HOME/rendering"
while ! test -e "$HOME/go"; do sleep 0.05; done
exec `+textfmt.ShellQuote(ff)+` "$@"`)
	p := h.Start("message", "--for", "5s", "Dinner")
	h.Within(10*time.Second, "render", func() bool { _, err := os.Stat(h.Path("rendering")); return err == nil })
	return h, tv, p
}

func TestMessageTVTurnedOffDuringRendering(t *testing.T) {
	h, tv, p := messageRendering(t)
	must(t, tv.Set(map[string]any{"power": "Active Standby"}))
	h.File("go", "", 0600)
	r := p.Wait()
	if r.Code != 3 || !strings.Contains(r.Err, "the living TV is off") || slices.Contains(tv.State().DLNA.Actions, "SetAVTransportURI") {
		t.Fatalf("TV went into standby before sending: %+v", r)
	}
}

func TestMessageRestoresAppOpenedDuringRendering(t *testing.T) {
	h, tv, p := messageRendering(t)
	must(t, tv.Set(map[string]any{"app": "youtube.leanback.v4"}))
	h.File("go", "", 0600)
	r := p.Wait()
	st := tv.State()
	if r.Code != 0 || !strings.Contains(r.Out, "Showing message") || !slices.Contains(st.DLNA.Actions, "SetAVTransportURI") || len(st.Launches) != 1 || st.App != "youtube.leanback.v4" {
		t.Fatalf("message missing or wrong app restored: code %d, loads %v, launches %v", r.Code, st.DLNA.Actions, st.Launches)
	}
}
