//go:build linux || darwin

package rimokon

import (
	"context"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/caster"
	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/castv2"
)

// unsure is what's said of a message when the TV doesn't say whether it still has it.
const unsure = "the TV doesn't say whether the message is still on it. If it is, end it with the TV's remote\n"

// The TV goes away while the message is on it. Nobody can know then whether it still has it. That's said, also to
// whoever clears the message from another window, and nothing is left behind here.
func TestMessageWhoseTVGoesAway(t *testing.T) {
	for _, kind := range []string{"dlna", "lg", "chromecast"} {
		t.Run(kind, func(t *testing.T) {
			var h *contract.Home
			var tv io.Closer
			switch kind {
			case "dlna":
				h, tv = dlnaMessageHome(t)
			case "lg":
				h, tv = screenHome(t)
			case "chromecast":
				h, tv = castMessageHome(t, kind)
			}
			messageRenderer(t, h)
			p := h.Start("message", "--for", "1m", "Dinner")
			waitScreen(t, h, p, "Showing message")
			must(t, tv.Close())
			if r := h.Rimokon("message", "--clear"); r.Code != 1 || r.Out != "" || !strings.HasSuffix(r.Err, unsure) {
				t.Errorf("--clear: %+v", r)
			}
			if r := p.Wait(); r.Code != 1 || !strings.HasSuffix(r.Err, unsure) {
				t.Errorf("the message: %+v", r)
			}
			if files, _ := filepath.Glob(h.Path("run/cast/message-*")); len(files) != 0 {
				t.Errorf("left behind: %v", files)
			}
			h.Rimokon("message", "--clear").Want(0, "", "")
		})
	}
}

// A TV may give the message's address back in another form than it was told. It's the message all the same, and it
// goes when it's cleared.
func TestMessageOnATVThatNamesItInOtherWords(t *testing.T) {
	h, tv := dlnaMessageHome(t)
	messageRenderer(t, h)
	tv.Names(url.QueryEscape)
	p := h.Start("message", "--for", "1m", "Dinner")
	waitScreen(t, h, p, "Showing message")
	if state := tv.State().State; state != "PLAYING" {
		t.Errorf("it isn't on: %s", state)
	}
	h.Rimokon("message", "--clear").Want(0, "", "")
	if r := p.Wait(); r.Code != 0 || r.Err != "" {
		t.Errorf("%+v", r)
	}
	if state := tv.State().State; state != "STOPPED" {
		t.Errorf("it's still on: %s", state)
	}
}

// One that names nothing may have somebody else's video on by the end. So it's told nothing more, and the command
// says what to do.
func TestMessageOnATVThatNamesNothing(t *testing.T) {
	h, tv := dlnaMessageHome(t)
	messageRenderer(t, h)
	tv.Names(func(string) string { return "" })
	if r := h.Rimokon("message", "--for", "5s", "Dinner"); r.Code != 1 || !strings.HasPrefix(r.Out, "Showing message") || !strings.HasSuffix(r.Err, unsure) {
		t.Errorf("%+v", r)
	}
	if st := tv.State(); st.State != "PLAYING" || len(sincePlay(st.Actions)) != 0 {
		t.Errorf("%s, told %v", st.State, sincePlay(st.Actions))
	}
}

// A TV that refuses to take the message off keeps it. The command says so, and what to do.
func TestMessageThatATVDoesntEnd(t *testing.T) {
	h, tv := dlnaMessageHome(t)
	messageRenderer(t, h)
	p := h.Start("message", "--for", "10m", "Dinner")
	waitScreen(t, h, p, "Showing message")
	tv.IgnoreStop(true)
	const says = ": couldn't stop the message on the TV. End it with the TV's remote\n"
	if r := h.Rimokon("message", "--clear"); r.Code != 1 || r.Out != "" || !strings.HasSuffix(r.Err, says) {
		t.Errorf("--clear: %+v", r)
	}
	if r := p.Wait(); r.Code != 1 || !strings.HasSuffix(r.Err, says) {
		t.Errorf("the message: %+v", r)
	}
	if state := tv.State().State; state != "PLAYING" {
		t.Errorf("the message is %s", state)
	}
}

// Only one message at a time can be on. Another is refused, and told which TV has the first and how to end it.
func TestMessageWhileAnotherIsOn(t *testing.T) {
	h, tv := dlnaMessageHome(t)
	h.ConfigTOML("default='den'\n[cast]\ndlna_port=0\n[tv.den]\nkind='dlna'\nhost=" + contract.TOMLString(tv.Host()) +
		"\n[tv.kitchen]\nkind='dlna'\nhost='127.0.0.10'\n")
	messageRenderer(t, h)
	p := h.Start("message", "--for", "1m", "Dinner")
	waitScreen(t, h, p, "Showing message")
	for _, tv := range []string{"den", "kitchen"} {
		r := h.Rimokon("-t", tv, "message", "Supper")
		if r.Code != 1 || r.Out != "" || !strings.HasSuffix(r.Err, "a message is already on the den TV. To end it: rimokon -t den message --clear\n") {
			t.Errorf("%s: %+v", tv, r)
		}
	}
	if st := tv.State(); st.State != "PLAYING" {
		t.Errorf("the first is %s", st.State)
	}
	p.Signal(syscall.SIGINT)
	if r := p.Wait(); r.Code != -int(syscall.SIGINT) || r.Err != "" {
		t.Errorf("%+v", r)
	}
}

// showsHere has this process show a message on den, where it can be told more than by a simulated TV. The error that
// it ends with comes on the channel.
func showsHere(t *testing.T, h *contract.Home, tv caster.MessageTarget) (end context.CancelFunc, ended chan error) {
	t.Helper()
	for key, value := range map[string]string{"HOME": h.Dir, "PATH": h.Path("bin"), "TMPDIR": h.Path("tmp"), "XDG_CONFIG_HOME": h.Path("config"),
		"XDG_STATE_HOME": h.Path("state"), "XDG_CACHE_HOME": h.Path("cache"), "XDG_RUNTIME_DIR": h.Path("run"), "RIMOKON_NO_DISCOVERY": "1",
		"RIMOKON_DLNA_PORT": "0", "NO_PROXY": tv.Host, "no_proxy": tv.Host} {
		t.Setenv(key, value)
	}
	file := h.Path("dinner.mp4")
	must(t, os.WriteFile(file, []byte("simulated message"), 0o600))
	tv.Name = "den"
	tv.Remember = func(context.Context) caster.ScreenForeground { return caster.ScreenForeground{} }
	ctx, end := context.WithCancel(t.Context())
	ended = make(chan error, 1)
	go func() {
		ended <- caster.ShowMessage(ctx, tv, false, 10*time.Minute, io.Discard, func(context.Context, string) (string, error) { return file, nil })
	}()
	return end, ended
}

// Turned off while the message was on it, a TV may still say that it's off, but nothing of its video. The message has
// gone with the picture: that's no error.
func TestMessageOnATVThatOnlySaysItsOff(t *testing.T) {
	h, tv := dlnaMessageHome(t)
	var off atomic.Bool
	_, ended := showsHere(t, h, caster.MessageTarget{Host: tv.Host(), Check: func(context.Context) error {
		if off.Load() {
			return device.ErrOff
		}
		return nil
	}})
	h.Within(20*time.Second, "the message", func() bool { return tv.State().State == "PLAYING" })
	off.Store(true)
	must(t, tv.Set(map[string]any{"power": "off"}))
	must(t, caster.ClearMessage(t.Context(), "den"))
	must(t, <-ended)
}

// A TV may go silent between two questions at the message's end: it still named the message as it was asked first, and no more
// right before the Stop. Then it isn't told to stop, as the video may be somebody else's by now.
func TestMessageOnATVThatGoesSilentAtItsEnd(t *testing.T) {
	h, tv := dlnaMessageHome(t)
	var ending atomic.Bool
	_, ended := showsHere(t, h, caster.MessageTarget{Host: tv.Host(), Check: func(context.Context) error {
		if ending.Load() { // the last thing that's asked before whose video it is
			var asked atomic.Bool
			tv.Names(func(uri string) string {
				if asked.Swap(true) {
					return ""
				}
				return uri
			})
		}
		return nil
	}})
	h.Within(20*time.Second, "the message", func() bool { return tv.State().State == "PLAYING" })
	ending.Store(true)
	if r := h.Rimokon("message", "--clear"); r.Code != 1 || r.Out != "" || !strings.HasSuffix(r.Err, ": "+unsure) {
		t.Errorf("--clear: %+v", r)
	}
	if err := <-ended; err == nil || err.Error()+"\n" != unsure {
		t.Errorf("the message ended with %v, not %q", err, unsure)
	}
	if st := tv.State(); st.State != "PLAYING" || len(sincePlay(st.Actions)) != 0 {
		t.Errorf("%s, told %v", st.State, sincePlay(st.Actions))
	}
}

// A Cast device that refuses the message has nothing of ours. One that takes it and never answers does, and nobody
// can take it off: that's said, also when the message was ended meanwhile.
func TestMessageThatACastDeviceDoesntTake(t *testing.T) {
	t.Run("refused", func(t *testing.T) {
		h, tv := castMessageHome(t, "chromecast")
		messageRenderer(t, h)
		tv.Set(map[string]any{"refuse_load": true})
		if r := h.Rimokon("message", "Dinner"); r.Code != 1 || r.Out != "" || !strings.HasSuffix(r.Err, ": the TV didn't accept the message\n") {
			t.Errorf("%+v", r)
		}
	})
	for _, how := range []string{"never answered", "ended meanwhile"} {
		t.Run(how, func(t *testing.T) {
			wait := castv2.RequestTimeout
			castv2.RequestTimeout = 2 * time.Second
			t.Cleanup(func() { castv2.RequestTimeout = wait })
			h, tv := castMessageHome(t, "chromecast")
			tv.Set(map[string]any{"hold_load_reply": true})
			end, ended := showsHere(t, h, caster.MessageTarget{Host: tv.Host(), Cast: true})
			h.Within(20*time.Second, "the message", func() bool { return seen(tv).Media.State == "PLAYING" })
			if how == "ended meanwhile" {
				end()
			}
			if err := <-ended; err == nil || err.Error()+"\n" != unsure {
				t.Errorf("it ended with %v, not %q", err, unsure)
			}
		})
	}
}

// The device takes the message just as the command is ended, and then hangs up. It has it, so that's said too.
func TestMessageTakenByACastDeviceThatHangsUp(t *testing.T) {
	h, tv := castMessageHome(t, "chromecast")
	tv.Set(map[string]any{"hold_load_reply": true})
	end, ended := showsHere(t, h, caster.MessageTarget{Host: tv.Host(), Cast: true})
	h.Within(20*time.Second, "the message", func() bool { return seen(tv).Media.State == "PLAYING" })
	end()
	tv.Set(map[string]any{"hold_load_reply": false, "drop_after": 1}) // it answers, and hangs up at the next question
	if err := <-ended; err == nil || err.Error()+"\n" != unsure {
		t.Errorf("it ended with %v, not %q", err, unsure)
	}
	if on := seen(tv).Media.State; on != "PLAYING" {
		t.Errorf("the message is %q", on)
	}
}

// A device that says nothing any more keeps the message waiting at its end. Whoever clears it waits for as long, and is
// told the same: asked again, there's no message to clear any more, and nobody would say that it may still be on.
func TestMessageClearWaitsForASilentCastDevice(t *testing.T) {
	wait := castv2.RequestTimeout
	castv2.RequestTimeout = 6500 * time.Millisecond // it's asked two things
	t.Cleanup(func() { castv2.RequestTimeout = wait })
	h, tv := castMessageHome(t, "chromecast")
	_, ended := showsHere(t, h, caster.MessageTarget{Host: tv.Host(), Cast: true})
	h.Within(20*time.Second, "the message", func() bool { return seen(tv).Media.State == "PLAYING" })
	tv.Set(map[string]any{"silent": true})
	if r := h.Rimokon("message", "--clear"); r.Code != 1 || r.Out != "" || !strings.HasSuffix(r.Err, unsure) {
		t.Errorf("--clear: %+v", r)
	}
	if err := <-ended; err == nil || err.Error()+"\n" != unsure {
		t.Errorf("the message ended with %v, not %q", err, unsure)
	}
}

// Ctrl-C ends that wait at once. The message goes all the same.
func TestMessageClearIsInterrupted(t *testing.T) {
	h, tv := dlnaMessageHome(t)
	var clears, asked atomic.Bool
	answers := make(chan struct{})
	_, ended := showsHere(t, h, caster.MessageTarget{Host: tv.Host(), Check: func(context.Context) error {
		if clears.Load() {
			asked.Store(true)
			<-answers
		}
		return nil
	}})
	h.Within(20*time.Second, "the message", func() bool { return tv.State().State == "PLAYING" })
	clears.Store(true)
	p := h.Start("message", "--clear")
	h.Within(20*time.Second, "the message's end", asked.Load)
	p.Signal(syscall.SIGINT)
	if r := p.Wait(); r.Code != -int(syscall.SIGINT) || r.Out != "" || r.Err != "" {
		t.Errorf("--clear: %+v", r)
	}
	close(answers)
	must(t, <-ended)
	if state := tv.State().State; state != "STOPPED" {
		t.Errorf("the message is %s", state)
	}
}
