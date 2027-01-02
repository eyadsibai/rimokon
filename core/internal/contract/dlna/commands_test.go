//go:build linux || darwin

package dlna

import (
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// rimokon status: the TV is on while its player answers (many TVs answer volume only while
// playing), the app is the player's state, the volume as the TV says it
func TestStatus(t *testing.T) {
	t.Parallel()
	tv := newRenderer(t)
	h := newHome(t, tv.host)
	h.Rimokon("status").Want(0, "power:   Active\napp:     stopped\nvolume:  21\n", "")
	tv.took(t, "GetTransportInfo", "GetVolume", "GetMute")
	tv.set("PAUSED_PLAYBACK", "")
	h.Rimokon("tv", "status").Want(0, "power:   Active\napp:     paused_playback\nvolume:  ?\n", "")
	tv.took(t, "GetTransportInfo", "GetVolume", "GetMute")
}

// Every remote's mute key goes by what the status says: with "muted" always false it could mute this TV, and not unmute it (#759)
func TestStatus_Muted(t *testing.T) {
	t.Parallel()
	tv := newRenderer(t)
	h := newHome(t, tv.host)
	for muted, says := range map[string]string{"0": "21", "1": "21 (muted)", "": "21", "maybe": "21"} {
		tv.change(func() { tv.muted = muted })
		h.Rimokon("status").Want(0, "power:   Active\napp:     stopped\nvolume:  "+says+"\n", "")
		tv.took(t, "GetTransportInfo", "GetVolume", "GetMute")
	}
	tv.change(func() { tv.muted = "0" })
	h.Rimokon("mute").Want(0, "", "")
	if out := h.Rimokon("status", "--json").Out; !strings.Contains(out, `"volume": 21,
    "muted": true`) {
		t.Errorf("after mute the status says\n%s", out)
	}
	h.Rimokon("unmute").Want(0, "", "")
	h.Rimokon("status").Want(0, "power:   Active\napp:     stopped\nvolume:  21\n", "")
	tv.refuses("GetMute")
	h.Rimokon("status").Want(0, "power:   Active\napp:     stopped\nvolume:  21\n", "")
}

// Aggregate status stays quiet when a renderer is absent; explicit TV status explains the failure.
func TestStatus_NoAnswer(t *testing.T) {
	t.Parallel()
	host := contract.Loopback(t, 1900)
	h := newHome(t, host)
	const why = "rimokon: the TV didn't answer DLNA discovery. Is it on? If it is, the firewall is " +
		"probably dropping the reply. Fix it once with: rimokon firewall\n"
	h.Rimokon("status").Want(0, "", why)
	h.Rimokon("tv", "status").Want(1, "", why)
}

func TestVolume(t *testing.T) {
	t.Parallel()
	tv := newRenderer(t)
	h := newHome(t, tv.host)
	h.Rimokon("vol").Want(0, "21\n", "")
	tv.took(t, "GetVolume", "GetMute")
	h.Rimokon("volume", "30").Want(0, "", "")
	tv.took(t, "SetVolume DesiredVolume=30")
	h.Rimokon("tv", "vol", "130").Want(2, "", "rimokon: the volume is a number from 0 to 100, up or down\n")
	tv.took(t)
	h.Rimokon("mute").Want(0, "", "")
	tv.took(t, "SetMute DesiredMute=1")
	h.Rimokon("unmute").Want(0, "", "")
	tv.took(t, "SetMute DesiredMute=0")
	h.Rimokon("tv", "mute").Want(0, "", "")
	tv.took(t, "SetMute DesiredMute=1")
	tv.set("STOPPED", "")
	h.Rimokon("vol").Want(0, "?\n", "")
	tv.took(t, "GetVolume", "GetMute")
	logLine(t, h, `rimokon INFO \[\d+\] volume: exit 0 in \S+`)
}

// DLNA itself has no steps, and every remote's Louder and Quieter is one: it goes from the level that the TV says.
func TestVolume_Steps(t *testing.T) {
	t.Parallel()
	tv := newRenderer(t) // it says 21
	h := newHome(t, tv.host)
	h.Rimokon("vol", "up").Want(0, "", "")
	tv.took(t, "GetVolume", "SetVolume DesiredVolume=22")
	h.Rimokon("vol", "+").Want(0, "", "")
	tv.took(t, "GetVolume", "SetVolume DesiredVolume=23")
	h.Rimokon("vol", "down").Want(0, "", "")
	tv.took(t, "GetVolume", "SetVolume DesiredVolume=22")
	for at, want := range map[string]string{"0": "0", "100": "99"} {
		tv.set("PLAYING", at)
		h.Rimokon("vol", "down").Want(0, "", "")
		tv.took(t, "GetVolume", "SetVolume DesiredVolume="+want)
	}
	tv.set("STOPPED", "") // as many TVs are while nothing plays
	h.Rimokon("vol", "up").Want(1, "", "rimokon: the TV didn't say its volume, so it can't go up or down by a step; try again while it plays something, or give a number\n")
	tv.took(t, "GetVolume")
}

func TestVolume_NotANumber(t *testing.T) {
	t.Parallel()
	tv := newRenderer(t)
	h := newHome(t, tv.host)
	for _, args := range [][]string{{"vol", "5", "6"}, {"vol", "-3"}, {"vol", "loud"}} {
		h.Rimokon(args...).Want(2, "", "rimokon: the volume is a number from 0 to 100, up or down\n")
	}
	tv.took(t)
}

func TestNoAnswer(t *testing.T) {
	t.Parallel()
	host := contract.Loopback(t, 1900)
	h := newHome(t, host)
	const why = "rimokon: the TV didn't answer DLNA discovery. Is it on? If it is, the firewall is " +
		"probably dropping the reply. Fix it once with: rimokon firewall\n"
	h.Rimokon("vol").Want(1, "", why)
	h.Rimokon("mute").Want(1, "", why)
	logLine(t, h, `rimokon ERROR \[\d+\] mute: exit 1 in \S+(?:: .*)?`)
}

// rimokon tv host: its address, or RIMOKON_CAST_HOST's
func TestHost(t *testing.T) {
	t.Parallel()
	h := newHome(t, "127.0.0.9")
	h.Rimokon("tv", "host").Want(0, "127.0.0.9\n", "")
	h.With("RIMOKON_CAST_HOST=127.0.0.10").Rimokon("tv", "host").Want(0, "127.0.0.10\n", "")
}

// With no address, every command that asks the TV says where to put one
func TestNoAddress(t *testing.T) {
	t.Parallel()
	h := newHome(t, "")
	want := "rimokon: set the TV's host in " + h.Path("config/rimokon/config.toml") + " (or run: rimokon setup)\n"
	for _, args := range [][]string{{"vol"}, {"mute"}, {"tv", "host"}, {"tv", "status"}, {"on"}} {
		h.Rimokon(args...).Want(1, "", want)
	}
	h.Rimokon("status").Want(0, "", want)
	h.With("RIMOKON_CAST_HOST=127.0.0.10").Rimokon("tv", "host").Want(0, "127.0.0.10\n", "")
}

// What such a TV can't do is said without asking it, and the log has what was asked for, not its words
func TestCastingOnly(t *testing.T) {
	t.Parallel()
	tv := newRenderer(t)
	h := newHome(t, tv.host)
	for _, tc := range []struct {
		what string
		args []string
	}{
		{"turn off", []string{"off"}}, {"turn off", []string{"tv", "off"}}, {"open apps", []string{"app", "netflix"}},
		{"press keys", []string{"key", "UP"}}, {"play or pause what's on it", []string{"play"}},
		{"play or pause what's on it", []string{"pause"}}, {"switch inputs", []string{"input", "2"}},
		{"open a link", []string{"open", "https://example.com"}}, {"play a YouTube video", []string{"youtube", "dQw4w9WgXcQ"}},
		{"take a screenshot", []string{"shot"}}, {"pair; it works without", []string{"pair"}}, {"list its apps", []string{"tv", "apps"}},
		{"close apps", []string{"close", "netflix"}}, {"type", []string{"type", "hi"}}, {"show a message", []string{"notify", "hi"}},
	} {
		h.Rimokon(tc.args...).Want(2, "", "rimokon: the box (dlna) can't "+tc.what+"\n")
	}
	h.Rimokon("tv", "dance").Want(2, "", "rimokon: unknown command 'dance'; see: rimokon tv --help\n")
	tv.took(t)
	logLine(t, h, `rimokon ERROR \[\d+\] type: exit 2 in \S+: the box \(dlna\) can't type`)
	logLine(t, h, `rimokon ERROR \[\d+\] tv apps: exit 2 in \S+: the box \(dlna\) can't list its apps`)
	// The word typed is the user's own: the log has … for it
	logLine(t, h, `rimokon ERROR \[\d+\] tv: exit 2 in \S+: unknown command '…'; see: rimokon tv --help`)
}

// It can't be turned on, and one whose player answers is on
func TestCastingOnly_On(t *testing.T) {
	t.Parallel()
	tv := newRenderer(t)
	h := newHome(t, tv.host)
	h.Rimokon("on").Want(0, "", "")
	h.Rimokon("tv", "on").Want(0, "", "")
	tv.took(t, "GetTransportInfo", "GetTransportInfo")
}

func TestCastingOnly_NoCommand(t *testing.T) {
	t.Parallel()
	h := newHome(t, "127.0.0.9")
	r := h.Rimokon("tv")
	r.Want(0, h.Rimokon("tv", "--help").Out, "")
	if !strings.Contains(r.Out, "a TV set up for DLNA casting") {
		t.Errorf("the help is %q", r.Out)
	}
}

func TestAppsAll(t *testing.T) {
	t.Parallel()
	h := newHome(t, "127.0.0.9")
	h.Rimokon("apps", "--all").Want(2, "", "rimokon: the box (dlna) can't list its apps\n")
	h.Rimokon("apps", "--all", "--json").Want(2, "", "rimokon: the box (dlna) can't list its apps\n")
}

// rimokon status --json: the TV's half as rimokon status has it, a volume it doesn't say is null
func TestStatusJSON(t *testing.T) {
	t.Parallel()
	tv := newRenderer(t)
	h := newHome(t, tv.host)
	h.Rimokon("status", "--json").Want(0, statusJSON(t, "status-stopped.json", tv.host), "")
	tv.set("PLAYING", "")
	h.Rimokon("status", "--json").Want(0, statusJSON(t, "status-playing.json", tv.host), "")
}

// rimokon status --json for a TV that doesn't answer: it isn't reachable. A test of its own, as
// each test may have 127.0.0.1 only once (on macOS it's the one loopback address).
func TestStatusJSON_Unreachable(t *testing.T) {
	t.Parallel()
	off := contract.Loopback(t, 1900)
	h := newHome(t, off)
	h.Rimokon("status", "--json").Want(0, statusJSON(t, "status-off.json", off), "")
}

func statusJSON(t *testing.T, name, host string) string {
	t.Helper()
	return strings.ReplaceAll(contract.StatusGolden(t, name), "HOST", host)
}

// A TV that answers its player's state but not its volume (many do, unless they're playing):
// it answers all the same, without a line for the volume
func TestStatus_NoVolume(t *testing.T) {
	t.Parallel()
	tv := newRenderer(t)
	h := newHome(t, tv.host)
	tv.refuses("GetVolume")
	h.Rimokon("status").Want(0, "power:   Active\napp:     stopped\n", "")
	h.Rimokon("tv", "status").Want(0, "power:   Active\napp:     stopped\n", "")
	tv.took(t, "GetTransportInfo", "GetVolume", "GetTransportInfo", "GetVolume")
	tv.set("PLAYING", "21") // (its volume null, as for one that doesn't say it)
	h.Rimokon("status", "--json").Want(0, statusJSON(t, "status-playing.json", tv.host), "")
	tv.set("STOPPED", "21")
	// The TV may reject GetVolume even when it reports playback status.
	h.Rimokon("vol").WantMatch(1, "", `rimokon: TV rejected GetVolume: .*UPnPError.*\n`)
	// And one whose player doesn't say its state is said to be in "?"
	tv.refuses("GetTransportInfo")
	h.Rimokon("status").Want(0, "power:   Active\napp:     ?\nvolume:  21\n", "")
}

// Check the port setting before running any command.
func TestBadPort(t *testing.T) {
	t.Parallel()
	tv := newRenderer(t)
	h := newHome(t, tv.host).With("RIMOKON_DLNA_PORT=x")
	for _, args := range [][]string{{"vol"}, {"vol", "7"}, {"mute"}, {"tv", "unmute"}} {
		h.Rimokon(args...).Want(1, "", "rimokon: RIMOKON_DLNA_PORT isn't a number: 'x'\n")
	}
	h.Rimokon("status").Want(0, "", "rimokon: RIMOKON_DLNA_PORT isn't a number: 'x'\n")
	h.Rimokon("tv", "status").Want(1, "", "rimokon: RIMOKON_DLNA_PORT isn't a number: 'x'\n")
	tv.took(t)
}

// A sleep timer: such a TV can't be turned off
func TestSleepTimer(t *testing.T) {
	t.Parallel()
	h := newHome(t, "127.0.0.9")
	refused := "rimokon: the box (dlna) can't turn off\n"
	h.Rimokon("tv", "off", "--in", "5m").Want(2, "", refused)
	h.Rimokon("off", "--in", "5m").Want(2, "", refused)
	h.Rimokon("tv", "off", "--cancel").Want(0, "box has no sleep timer\n", "")
}
