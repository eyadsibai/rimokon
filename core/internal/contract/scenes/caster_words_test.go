//go:build linux || darwin

package scenes

import (
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

func TestCasterWords(t *testing.T) {
	const link = "http://127.0.0.1:9/cast?q=fixture"
	const fromCEC = "rimokon: desk is controlled over HDMI-CEC, which can't cast; cast to another TV: rimokon -t <tv> cast ...\n"
	const seekUsage = "rimokon: usage: rimokon seek <secs|M:SS|H:MM:SS>\n"
	const castUsage = "rimokon: usage: rimokon cast <file|dir|url>... | --library <id>...  or  rimokon cast pause|next|status|...  (rimokon cast --help)\n"
	for _, tc := range []struct {
		name string
		args []string
		in   string
		code int
		out  string
		err  string
	}{
		{"library", []string{"cast", "--library", "jf:movie-a"}, "", 7, "arg <play>\narg <--library>\narg <jf:movie-a>\n", "cast fixture\n"},
		{"stdin", []string{"cast", "--stdin"}, link + "\n", 7, "arg <play>\narg <--stdin>\ninput <" + link + ">\n", "cast fixture\n"},
		{"a file called watch", []string{"cast", "./watch"}, "", 7, "arg <play>\narg <./watch>\n", "cast fixture\n"},
		{"quoted and empty paths", []string{"cast", "My Film.mkv", ""}, "", 7, "arg <play>\narg <My Film.mkv>\narg <>\n", "cast fixture\n"},
		{"no cast input", []string{"cast"}, "", 2, "", castUsage},
		{"relative seek", []string{"seek", "-15"}, "", 7, "arg <seek>\narg <-15>\n", "cast fixture\n"},
		{"empty seek", []string{"seek", ""}, "", 7, "arg <seek>\narg <>\n", "cast fixture\n"},
		{"extra seek input", []string{"seek", "15", "30"}, "", 2, "", seekUsage},
		{"CEC queue", []string{"-t", "desk", "cast", "status"}, "", 7, "arg <status>\n", "cast fixture\n"},
		{"CEC add", []string{"-t", "desk", "cast", "add", "film.mkv"}, "", 2, "", fromCEC},
		{"CEC target group", []string{"-t", "desk", "cast", "add", "film.mkv", "--to=box"}, "", 7, "arg <add>\narg <film.mkv>\narg <--to=box>\n", "cast fixture\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := contract.New(t).Input(tc.in)
			h.ConfigTOML("default = 'box'\n[tv.box]\nkind = 'dlna'\nhost = '127.0.0.9'\n[tv.desk]\nkind = 'cec'\nhost = 'auto'\n")
			h.Stub("cast", `printf 'arg <%s>\n' "$@"
if [ "${2:-}" = --stdin ]; then
    IFS= read -r link
    printf 'input <%s>\n' "$link"
fi
printf 'cast fixture\n' >&2
exit 7`)
			h.Rimokon(tc.args...).Want(tc.code, tc.out, tc.err)
		})
	}
}

// The two foreground caster commands still hand back their tool output. The
// standalone GUI uses window IPC, covered by the Linux app contracts.
func TestCasterDispatchParity(t *testing.T) {
	for _, tc := range []struct {
		args []string
		tool string
	}{
		{[]string{"cast", "pause"}, "cast"},
		{[]string{"seek", "10"}, "cast"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			h := contract.New(t)
			h.ConfigTOML("default = 'box'\n[tv.box]\nkind = 'dlna'\nhost = '127.0.0.40'\n")
			h.Stub(tc.tool, "printf 'out of "+tc.tool+"\\n'; printf 'err of "+tc.tool+"\\n' >&2")
			h.Rimokon(tc.args...).Want(0, "out of "+tc.tool+"\n", "err of "+tc.tool+"\n")
		})
	}
}

func TestCasterKeepsTheForegroundIOAndExitCode(t *testing.T) {
	h := contract.New(t).Input("keep spaces \n")
	h.Stub("cast", `printf 'arg <%s>\n' "$@"
IFS= read -r text
printf 'child received <%s>\n' "$text"
printf 'helper stderr\n' >&2
exit 7`)
	args := []string{"cast", "pause", "extra argument"}
	h.Rimokon(args...).Want(7, "arg <pause>\narg <extra argument>\nchild received <keep spaces >\n", "helper stderr\n")
}

func TestCasterInheritsTheTerminal(t *testing.T) {
	h := contract.New(t)
	h.Stub("cast", `test -t 0 && test -t 1 && test -t 2 && printf 'all streams are terminals\n'`)
	tm := h.Terminal("cast", "pause")
	tm.WantEnd(0)
	if !strings.Contains(tm.Screen(), "all streams are terminals") {
		t.Errorf("terminal shows %q", tm.Screen())
	}
}

func TestCasterParentTERMWaitsForTheChild(t *testing.T) {
	h := contract.New(t)
	h.Stub("cast", `trap 'echo child got TERM; exit 9' TERM
printf 'ready\n'
IFS= read -r text
printf 'child finished <%s>\n' "$text"
exit 7`)
	p := h.Start("cast", "pause")
	h.Until("the foreground child", func() bool { return strings.Contains(p.Out(), "ready\n") })
	p.Signal(syscall.SIGTERM)
	p.Write("finished normally\n")
	p.CloseInput()
	p.Wait().Want(-int(syscall.SIGTERM), "ready\nchild finished <finished normally>\n", "")
}

func TestCasterWordsLogTheSafeFailureReason(t *testing.T) {
	h := contract.New(t)
	h.Stub("cast", `printf 'not a video: private-title.mkv\n' >"$RIMOKON_ERRFILE"
printf 'cast fixture\n' >&2
exit 7`)
	h.Rimokon("cast", "private-title.mkv").Want(7, "", "cast fixture\n")
	log, err := os.ReadFile(h.Path("state", "rimokon", "rimokon.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "not a video") || strings.Contains(string(log), "private-title.mkv") {
		t.Errorf("command log did not retain the safe reason: %q", log)
	}
}

func TestCasterWordsWithShellSettings(t *testing.T) {
	h := contract.New(t)
	h.ConfigTOML("if true; then touch caster-config-ran; RIMOKON_CAST_HWENC=vaapi; fi")
	h.Stub("cast", `touch "$HOME/caster-ran"; printf 'encoder <%s>\n' "${RIMOKON_CAST_HWENC:-}"`)
	h.Rimokon("cast", "status").Want(2, "", "rimokon: "+h.Path("config/rimokon/config.toml")+":1: invalid TOML settings\n")
	if _, err := os.Stat(h.Path("caster-ran")); !os.IsNotExist(err) {
		t.Errorf("cast ran with invalid settings: %v", err)
	}
	if _, err := os.Stat(h.Path("caster-config-ran")); !os.IsNotExist(err) {
		t.Errorf("the invalid settings were executed: %v", err)
	}
}
