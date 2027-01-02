//go:build linux

package rimokon

import (
	"encoding/json"
	"fmt"
	"hash/crc32"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// rimokon omarchy: what Rimokon adds to an Omarchy desktop, in four parts. Omarchy and Hyprland are
// stand-ins. The latter's takes its keys from the files as they are when it's told to read them, as
// the real one does; whether that takes them is TestHyprlandTakesTheFile's.

const (
	hyprMain = ".config/hypr/hyprland.lua"
	hyprOwn  = ".config/hypr/rimokon.lua"
	theirs   = "require(\"default.hypr.omarchy\")\n\n-- Add any other personal Hyprland configuration below.\no.bind(\"SUPER + F1\", \"Lights\", \"lights\")\n"
	anything = `(?s).*`
	readsOwn = `require("default.hypr.require_optional").module("hypr.rimokon") -- added by ` + "`rimokon omarchy install`; `rimokon omarchy remove` takes it away"
	addMenu  = "{\n" + begin + "ROWS" + end + "}\n"
)

// newDesk is a home on an Omarchy desktop, with nothing of Rimokon's in it.
func newDesk(t *testing.T) *contract.Home {
	t.Helper()
	h := contract.New(t)
	must(t, os.MkdirAll(h.Path(".config/hypr"), 0o700))
	h.File(hyprMain, theirs, 0o644)
	h.File("plugins", "[]", 0o600)
	h.File("their-binds", `{"modmask":64,"submap":"","key":"RETURN","description":"Terminal"}`, 0o600)
	h.Stub("omarchy", `[ "$1 $2" = "plugin list" ] && exec cat "$HOME/plugins"
echo "$*" >> "$HOME/omarchy-did"
[ ! -e "$HOME/no-network" ] || { echo "no network" >&2; exit 1; }
case "$1 $2" in
  "plugin add"|"plugin enable"|"plugin update") v=$(cat "$HOME/widget-version" 2>/dev/null || echo 0.6.0)
    mkdir -p "$HOME/.config/omarchy/plugins/eyad.rimokon/.git"
    echo "{\"version\":\"$v\"}" > "$HOME/.config/omarchy/plugins/eyad.rimokon/manifest.json"
    echo '[{"id":"eyad.rimokon","enabled":true}]' > "$HOME/plugins" ;;
  "plugin remove") rm -r "$HOME/.config/omarchy/plugins/eyad.rimokon"; echo '[]' > "$HOME/plugins" ;;
esac`)
	h.Stub("hyprctl", `cd "$HOME/.config/hypr"
case "$*" in
  reload) echo reload >> "$HOME/hyprland-did"
    : > "$HOME/our-binds"
    [ -e "$HOME/deaf" ] || ! grep -q '^require.*hypr\.rimokon' hyprland.lua ||
      awk -F'"' '/^o\.bind\(/ { mods = 0; n = split($2, words, " [+] "); split("SHIFT 1 CTRL 4 ALT 8 SUPER 64", m, " ")
        for (i = 1; i <= n; i++) { known = 0; for (j = 1; j < 8; j += 2) if (words[i] == m[j]) { mods += m[j + 1]; known = 1 }; if (!known) key = words[i] }
        printf ",{\"modmask\":%d,\"submap\":\"\",\"key\":\"%s\",\"description\":\"%s\"}", mods, key, $4 }' rimokon.lua > "$HOME/our-binds" ;;
  "-j binds") echo "[$(cat "$HOME/their-binds" "$HOME/our-binds" 2>/dev/null)]" ;;
  *) exit 1 ;;
esac`)
	return h
}

// failed is a run that changes nothing it says on stdout: its exit code, and what went to stderr, in the program's
// name, whichever that is here.
func failed(t *testing.T, r *contract.Result, code int, why string) {
	t.Helper()
	if got := ownName.ReplaceAllString(r.Err, "rimokon: "); r.Code != code || r.Out != "" || got != why {
		t.Errorf("exit %d, stdout %q, stderr %q; want exit %d and %q", r.Code, r.Out, got, code, why)
	}
}

var ownName = regexp.MustCompile(`(?m)^rimokon: `)

// says is a file of the home, "" when there's none.
func says(h *contract.Home, name string) string {
	b, _ := os.ReadFile(h.Path(name))
	return string(b)
}

func allRows(t *testing.T) string { return strings.Replace(addMenu, "ROWS", rows(t), 1) }

func TestOmarchy_AddsAllOfItAndTakesItAway(t *testing.T) {
	t.Parallel()
	for name, main := range map[string]string{
		"as it comes":               theirs,
		"without a last new line":   strings.TrimSuffix(theirs, "\n"),
		"an empty one":              "",
		"with the line commented":   theirs + "-- " + readsOwn + "\n",
		"written on another system": strings.ReplaceAll(theirs, "\n", "\r\n"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newDesk(t)
			h.File(hyprMain, main, 0o640)
			h.Rimokon("omarchy").Want(0, contract.Golden(t, "omarchy-status-before.txt"), "")
			h.Rimokon("omarchy", "install", "--yes").Want(0, contract.Golden(t, "omarchy-install.txt"), "")
			h.Rimokon("omarchy", "status").Want(0, contract.Golden(t, "omarchy-status-after.txt"), "")
			glue := ""
			if main != "" && !strings.HasSuffix(main, "\n") {
				glue = "\n"
			}
			if got := says(h, hyprMain); strings.TrimSuffix(got, "\n") != main+glue+readsOwn {
				t.Errorf("hyprland.lua is %q", got)
			}
			if got := says(h, hyprOwn); got != contract.Golden(t, "hypr-rimokon.lua") {
				t.Errorf("rimokon.lua is\n%s", got)
			}
			if got := menu(t, h); got != allRows(t) {
				t.Errorf("the menu is %q", got)
			}
			if got := says(h, "omarchy-did"); got != "plugin add https://github.com/eyadsibai/omarchy-rimokon-plugin --enable --yes\n" {
				t.Errorf("omarchy was asked %q", got)
			}
			if st, err := os.Stat(h.Path(hyprMain)); err != nil || st.Mode().Perm() != 0o640 {
				t.Errorf("hyprland.lua's mode: %v, %v", st.Mode(), err)
			}

			// Again: nothing is left to do
			h.Rimokon("omarchy", "install", "--yes").Want(0, "It's all there and up to date.\n", "")
			if did := says(h, "hyprland-did"); did != "reload\n" {
				t.Errorf("Hyprland read its settings %d times", strings.Count(did, "\n"))
			}

			h.Rimokon("omarchy", "remove", "--yes").Want(0, contract.Golden(t, "omarchy-remove.txt"), "")
			if got := says(h, hyprMain); got != main {
				t.Errorf("hyprland.lua was %q and is %q", main, got)
			}
			if _, err := os.Stat(h.Path(hyprOwn)); !os.IsNotExist(err) {
				t.Errorf("rimokon.lua is still there: %v", err)
			}
			if got := menu(t, h); strings.Contains(got, "rimokon") {
				t.Errorf("the menu is %q", got)
			}
			if got := says(h, "omarchy-did"); !strings.HasSuffix(got, "\nplugin remove eyad.rimokon --yes\n") {
				t.Errorf("omarchy was asked %q", got)
			}
			h.Rimokon("omarchy").Want(0, contract.Golden(t, "omarchy-status-before.txt"), "")
			h.Rimokon("omarchy", "remove", "--yes").Want(0, "Nothing of it is there.\n", "")
		})
	}
}

// Each part on its own, in any order.
func TestOmarchy_OnePart(t *testing.T) {
	t.Parallel()
	h := newDesk(t)
	is := func(when, what string, want ...string) {
		t.Helper()
		own := says(h, hyprOwn)
		for part, there := range map[string]bool{"widget": strings.Contains(says(h, "plugins"), "rimokon"), "menu": strings.Contains(says(h, menuFile), begin),
			"windows": strings.Contains(own, "o.window("), "keys": strings.Contains(own, "o.bind("), "line": strings.Contains(says(h, hyprMain), readsOwn)} {
			if there != slices.Contains(want, part) {
				t.Errorf("%s %s: %s is there: %t", when, what, part, there)
			}
		}
	}
	for _, step := range []struct {
		do   string
		want []string
	}{
		{"install windows", []string{"windows", "line"}},
		{"install menu", []string{"windows", "line", "menu"}},
		{"install keys", []string{"windows", "line", "menu", "keys"}},
		{"remove windows", []string{"line", "menu", "keys"}},
		{"install widget", []string{"line", "menu", "keys", "widget"}},
		{"install keys windows", []string{"windows", "line", "menu", "keys", "widget"}},
		{"remove keys menu", []string{"windows", "line", "widget"}},
		{"remove windows", []string{"widget"}},
		{"remove widget", nil},
	} {
		if r := h.Rimokon(append([]string{"omarchy"}, append(strings.Fields(step.do), "--yes")...)...); r.Code != 0 || r.Err != "" {
			t.Errorf("%s: %+v", step.do, r)
		}
		is("after", step.do, step.want...)
	}
	if got := says(h, hyprMain); got != theirs {
		t.Errorf("in the end hyprland.lua is %q", got)
	}
}

// A key that does something already stays with that, and the plan says so; so does one that asks the
// widget, without the widget.
func TestOmarchy_KeysThatArentFree(t *testing.T) {
	t.Parallel()
	h := newDesk(t)
	h.File("their-binds", `{"modmask":65,"submap":"","key":"r","description":"Record the screen"},{"modmask":64,"submap":"","key":"XF86AudioMute","description":""},`+
		`{"modmask":72,"submap":"resize","key":"P","description":"Only while resizing"}`, 0o600)
	r := h.Rimokon("omarchy", "install", "keys", "--yes")
	if r.Code != 0 || !strings.Contains(r.Out, "left out: Super+Shift+R does something already: Record the screen\n") || !strings.Contains(r.Out, "left out: Super+Play needs the widget\n") {
		t.Errorf("without the widget: %+v", r)
	}
	if got := chordsIn(says(h, hyprOwn)); !slices.Equal(got, []string{"SUPER + ALT + P"}) {
		t.Errorf("without the widget the keys are %q", got)
	}
	r = h.Rimokon("omarchy", "install", "widget", "keys", "--yes")
	if r.Code != 0 || !strings.Contains(r.Out, "left out: Super+Mute does something already: something of your own\n") {
		t.Errorf("with the widget: %+v", r)
	}
	if got := chordsIn(says(h, hyprOwn)); !slices.Equal(got, []string{"SUPER + ALT + P", "SUPER + XF86AudioRaiseVolume", "SUPER + XF86AudioLowerVolume", "SUPER + XF86AudioPlay"}) {
		t.Errorf("with the widget the keys are %q", got)
	}
	// One that somebody gave another task later: said, and only the keys are to be renewed
	h.File("their-binds", `{"modmask":72,"submap":"","key":"P","description":"Print"}`, 0o600)
	if r := h.Rimokon("omarchy"); !strings.Contains(r.Out, "Super+Alt+P also does something else: Print\n") {
		t.Errorf("once it's taken: %+v", r)
	}
	if r := h.Rimokon("omarchy", "install", "keys", "--yes"); r.Code != 0 || slices.Contains(chordsIn(says(h, hyprOwn)), "SUPER + ALT + P") {
		t.Errorf("renewed: %+v", r)
	}
	// Without the widget its keys do nothing: they go with it, and it says so
	h.Rimokon("omarchy", "remove", "widget", "--yes").Want(0, "  widget   omarchy plugin remove eyad.rimokon\n           and the keys that ask it: Super+Volume up · Super+Volume down · Super+Mute · Super+Play\n"+
		"  gone: the keys that ask the widget\n  gone: widget\n", "")
	if got := chordsIn(says(h, hyprOwn)); !slices.Equal(got, []string{"SUPER + SHIFT + R"}) {
		t.Errorf("without the widget again the keys are %q", got)
	}
}

func chordsIn(own string) (chords []string) {
	for _, line := range strings.Split(own, "\n") {
		if rest, ok := strings.CutPrefix(line, `o.bind("`); ok {
			chord, _, _ := strings.Cut(rest, `"`)
			chords = append(chords, chord)
		}
	}
	return chords
}

// The wireless screen has a key only where the program behind it is.
func TestOmarchy_TheKeyForTheWirelessScreen(t *testing.T) {
	t.Parallel()
	h := newDesk(t)
	h.Stub("sunshine", "exit 0")
	if r := h.Rimokon("omarchy", "install", "--yes"); r.Code != 0 || !slices.Contains(chordsIn(says(h, hyprOwn)), "SUPER + ALT + D") {
		t.Errorf("%+v", r)
	}
}

// Files that aren't as Rimokon left them.
func TestOmarchy_FilesSomebodyChanged(t *testing.T) {
	t.Parallel()
	const all = "omarchy install windows keys --yes"
	run := func(h *contract.Home, line string) *contract.Result { return h.Rimokon(strings.Fields(line)...) }

	t.Run("somebody's own rimokon.lua", func(t *testing.T) {
		t.Parallel()
		h := newDesk(t)
		h.File(hyprOwn, "-- mine\n", 0o644)
		failed(t, run(h, all), 1, "rimokon: windows: ~/.config/hypr/rimokon.lua is there, and isn't Rimokon's\nrimokon: keys: ~/.config/hypr/rimokon.lua is there, and isn't Rimokon's\n")
		if says(h, hyprOwn) != "-- mine\n" || says(h, hyprMain) != theirs {
			t.Error("a file was changed")
		}
		// The rest goes on without them
		if r := run(h, "omarchy install --yes"); r.Code != 0 || !strings.Contains(says(h, menuFile), begin) || says(h, hyprOwn) != "-- mine\n" {
			t.Errorf("%+v", r)
		}
	})
	t.Run("changed by hand", func(t *testing.T) {
		t.Parallel()
		h := newDesk(t)
		run(h, all).WantMatch(0, anything, "")
		mine := strings.Replace(says(h, hyprOwn), "pin = true", "pin = false", 1)
		h.File(hyprOwn, mine, 0o644)
		if r := run(h, "omarchy"); !strings.Contains(r.Out, "in the middle (changed by hand)\n") {
			t.Errorf("%+v", r)
		}
		if r := run(h, "omarchy install --yes"); r.Code != 0 || says(h, hyprOwn) != mine {
			t.Errorf("what somebody changed is theirs until they name it: %+v", r)
		}
		if r := run(h, all); r.Code != 0 || !strings.Contains(r.Out, "  your changes to rimokon.lua are kept in ~/.config/hypr/rimokon.lua.old\n") ||
			says(h, hyprOwn+".old") != mine || !strings.Contains(says(h, hyprOwn), "pin = true") {
			t.Errorf("%+v", r)
		}
	})
	t.Run("from an older version", func(t *testing.T) {
		t.Parallel()
		h := newDesk(t)
		run(h, all).WantMatch(0, anything, "")
		now := says(h, hyprOwn)
		body, _, _ := strings.Cut(strings.Replace(now, `"TV remote"`, `"Remote"`, 1), "-- Rimokon's mark")
		head := "-- Rimokon's mark, by which it sees whether this file was changed: "
		h.File(hyprOwn, fmt.Sprintf("%s%s%08x\n", body, head, crc32.ChecksumIEEE([]byte(body))), 0o644)
		if r := run(h, "omarchy"); strings.Count(r.Out, "from another version of Rimokon\n") != 2 {
			t.Errorf("%+v", r)
		}
		if r := run(h, "omarchy install --yes"); r.Code != 0 || !strings.Contains(says(h, hyprOwn), `"TV remote"`) || says(h, hyprOwn+".old") != "" {
			t.Errorf("%+v", r)
		}
	})
	t.Run("the line that reads it is gone", func(t *testing.T) {
		t.Parallel()
		h := newDesk(t)
		run(h, all).WantMatch(0, anything, "")
		h.File(hyprMain, theirs, 0o644)
		if r := run(h, "omarchy"); strings.Count(r.Out, "written, but ~/.config/hypr/hyprland.lua doesn't read it\n") != 2 {
			t.Errorf("%+v", r)
		}
		if r := run(h, "omarchy install --yes"); r.Code != 0 || says(h, hyprMain) != theirs+readsOwn+"\n" {
			t.Errorf("%+v, and hyprland.lua is %q", r, says(h, hyprMain))
		}
	})
}

// A hyprland.lua that belongs to somebody's dotfiles is changed where it is; one that can't be
// written says what to do, and nothing is half done.
func TestOmarchy_ManagedSettings(t *testing.T) {
	t.Parallel()
	h := newDesk(t)
	must(t, os.MkdirAll(h.Path("dotfiles"), 0o700))
	must(t, os.Rename(h.Path(hyprMain), h.Path("dotfiles/hyprland.lua")))
	must(t, os.Symlink(h.Path("dotfiles/hyprland.lua"), h.Path(hyprMain)))
	h.Rimokon("omarchy", "install", "windows", "--yes").WantMatch(0, anything, "")
	if st, err := os.Lstat(h.Path(hyprMain)); err != nil || st.Mode()&os.ModeSymlink == 0 || says(h, "dotfiles/hyprland.lua") != theirs+readsOwn+"\n" {
		t.Errorf("the link: %v, %v; the file: %q", st.Mode(), err, says(h, "dotfiles/hyprland.lua"))
	}
	h.Rimokon("omarchy", "remove", "--yes").WantMatch(0, anything, "")

	must(t, os.Chmod(h.Path("dotfiles"), 0o500))
	defer os.Chmod(h.Path("dotfiles"), 0o700)
	r := h.Rimokon("omarchy", "install", "windows", "--yes")
	if r.Code != 1 || !strings.Contains(r.Err, "hyprland.lua isn't writable (managed by another tool?); add this line to it yourself: "+`require("default.hypr.require_optional").module("hypr.rimokon")`) {
		t.Errorf("%+v", r)
	}
	if says(h, hyprOwn) != "" || says(h, "dotfiles/hyprland.lua") != theirs {
		t.Errorf("half done: %q, %q", says(h, hyprOwn), says(h, "dotfiles/hyprland.lua"))
	}
	// Their tool has added the line: then only Rimokon's own file is written
	must(t, os.Chmod(h.Path("dotfiles"), 0o700))
	h.File("dotfiles/hyprland.lua", theirs+`require("default.hypr.require_optional").module("hypr.rimokon")`+"\n", 0o444)
	must(t, os.Chmod(h.Path("dotfiles"), 0o500))
	h.Rimokon("omarchy", "install", "windows", "--yes").WantMatch(0, anything, "")
	if !strings.Contains(says(h, hyprOwn), "o.window(") {
		t.Errorf("rimokon.lua is %q", says(h, hyprOwn))
	}
}

// Hyprland says nothing about a file it can't read: when the keys don't come, all is put back.
func TestOmarchy_HyprlandDoesntTakeIt(t *testing.T) {
	t.Parallel()
	h := newDesk(t)
	h.Rimokon("omarchy", "install", "windows", "--yes").WantMatch(0, anything, "")
	main, own := says(h, hyprMain), says(h, hyprOwn)
	h.File("deaf", "", 0o600)
	r := h.Rimokon("omarchy", "install", "keys", "--yes")
	if r.Code != 1 || !strings.Contains(r.Err, ": keys: Hyprland didn't take the keys, so its settings are as they were.") {
		t.Errorf("%+v", r)
	}
	if says(h, hyprMain) != main || says(h, hyprOwn) != own {
		t.Errorf("hyprland.lua is %q, rimokon.lua %q", says(h, hyprMain), says(h, hyprOwn))
	}
	if did := says(h, "hyprland-did"); did != strings.Repeat("reload\n", 3) {
		t.Errorf("Hyprland did %q", did)
	}
}

// Over SSH, or before the first login, there's no Hyprland to ask which keys are free.
func TestOmarchy_WithoutHyprland(t *testing.T) {
	t.Parallel()
	h := newDesk(t)
	h.Stub("hyprctl", "echo \"HYPRLAND_INSTANCE_SIGNATURE not set!\" >&2; exit 1")
	failed(t, h.Rimokon("omarchy", "install", "keys", "--yes"), 1, "rimokon: keys: Hyprland doesn't answer, so it can't say which keys are free; try again on the desktop\n")
	if r := h.Rimokon("omarchy", "install", "--yes"); r.Code != 0 || !strings.Contains(says(h, hyprOwn), "o.window(") || strings.Contains(says(h, hyprOwn), "o.bind(") {
		t.Errorf("%+v", r)
	}
	must(t, os.Remove(h.Path(hyprMain)))
	failed(t, h.Rimokon("omarchy", "install", "windows", "--yes"), 1, "rimokon: windows: there's no ~/.config/hypr/hyprland.lua\n")
	if r := h.Rimokon("omarchy"); !strings.Contains(r.Out, "  ! windows  there's no ~/.config/hypr/hyprland.lua\n") {
		t.Errorf("with no hyprland.lua: %+v", r)
	}
}

// What it asks on a terminal, and what each answer does.
func TestOmarchy_Asks(t *testing.T) {
	t.Parallel()
	const ask = "Add all of it? [Y/n, or the ones you want: widget menu windows keys] "
	for _, c := range []struct {
		name, line string
		answers    []contract.Answer
		own, menu  bool   // rimokon.lua and the menu's rows are there
		did        string // what omarchy did
	}{
		{"no", "omarchy install", []contract.Answer{{After: ask, Type: "n"}}, false, false, ""},
		{"Enter", "omarchy install", []contract.Answer{{After: ask, Type: ""}}, true, true, "plugin add https://github.com/eyadsibai/omarchy-rimokon-plugin --enable\n"},
		{"two of them", "omarchy install", []contract.Answer{{After: ask, Type: "what"}, {After: ask, Type: "Menu, windows"}}, true, true, ""},
		{"one that was named", "omarchy install windows", []contract.Answer{{After: "Add it? [Y/n] ", Type: "y"}}, true, false, ""},
		{"Ctrl-C", "omarchy install", []contract.Answer{{After: ask, Type: "\x03"}}, false, false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newDesk(t)
			r := h.OnATerminal(c.answers, strings.Fields(c.line)...)
			if (says(h, hyprOwn) != "") != c.own || strings.Contains(says(h, menuFile), begin) != c.menu || says(h, "omarchy-did") != c.did {
				t.Errorf("rimokon.lua is %q, the menu %q, omarchy did %q; the terminal shows %q", says(h, hyprOwn), says(h, menuFile), says(h, "omarchy-did"), r.Out)
			}
		})
	}
	// Without the widget, the keys that ask it aren't there either
	t.Run("not the widget", func(t *testing.T) {
		t.Parallel()
		h := newDesk(t)
		h.OnATerminal([]contract.Answer{{After: ask, Type: "keys"}}, "omarchy", "install")
		if got := chordsIn(says(h, hyprOwn)); !slices.Equal(got, []string{"SUPER + SHIFT + R", "SUPER + ALT + P"}) {
			t.Errorf("the keys are %q", got)
		}
	})
	// After an update of Rimokon: what's there already is renewed, not added
	t.Run("out of date", func(t *testing.T) {
		t.Parallel()
		h := newDesk(t)
		h.File("widget-version", "0.5.0", 0o600)
		h.Rimokon("omarchy", "install", "--yes").WantMatch(0, anything, "")
		h.File("widget-version", "0.6.0", 0o600)
		h.OnATerminal([]contract.Answer{{After: "Renew it? [Y/n] ", Type: ""}}, "omarchy", "install")
		if did := says(h, "omarchy-did"); !strings.HasSuffix(did, "\nplugin update eyad.rimokon\nrestart shell\n") {
			t.Errorf("omarchy did %q", did)
		}
		withMenu(t, h, strings.Replace(allRows(t), "rimokon tv on", "rimokon on", 1))
		h.File(hyprMain, theirs, 0o644)
		h.OnATerminal([]contract.Answer{{After: "Renew all of it? [Y/n, or the ones you want: menu windows keys] ", Type: ""}}, "omarchy", "install")
		if says(h, hyprMain) != theirs+readsOwn+"\n" || menu(t, h) != allRows(t) {
			t.Errorf("hyprland.lua is %q, the menu %q", says(h, hyprMain), menu(t, h))
		}
	})
	t.Run("taking away", func(t *testing.T) {
		t.Parallel()
		h := newDesk(t)
		h.Rimokon("omarchy", "install", "--yes").WantMatch(0, anything, "")
		h.OnATerminal([]contract.Answer{{After: "Take all of it away? [Y/n, or the ones you want: widget menu windows keys] ", Type: "n"}}, "omarchy", "remove")
		if says(h, hyprOwn) != contract.Golden(t, "hypr-rimokon.lua") {
			t.Error("a no took something away")
		}
		h.OnATerminal([]contract.Answer{{After: "Take all of it away? [Y/n, or the ones you want: widget menu windows keys] ", Type: ""}}, "omarchy", "remove")
		if says(h, hyprOwn) != "" || says(h, hyprMain) != theirs {
			t.Error("a yes left something")
		}
	})
}

// Without a terminal nothing is changed unasked: it says what it would do.
func TestOmarchy_NobodyToAsk(t *testing.T) {
	t.Parallel()
	h := newDesk(t)
	plan := contract.Golden(t, "omarchy-plan.txt")
	h.Rimokon("omarchy", "install").Want(1, plan+"Nothing was changed. To add it without a question: rimokon omarchy install --yes\n", "")
	h.Rimokon("omarchy", "install", "--print").Want(0, plan, "")
	h.Rimokon("omarchy", "install", "windows", "--yes").WantMatch(0, anything, "")
	r := h.Rimokon("omarchy", "remove")
	if r.Code != 1 || !strings.HasSuffix(r.Out, "Nothing was changed. To take it away without a question: rimokon omarchy remove --yes\n") || says(h, hyprOwn) == "" {
		t.Errorf("%+v", r)
	}
	if says(h, menuFile) != "" || says(h, "omarchy-did") != "" {
		t.Error("something was changed")
	}
}

// The widget that can't be fetched doesn't stop the rest; and how an old one is renewed.
func TestOmarchy_TheWidget(t *testing.T) {
	t.Parallel()
	h := newDesk(t)
	h.File("no-network", "", 0o600)
	r := h.Rimokon("omarchy", "install", "--yes")
	if r.Code != 1 || !strings.Contains(r.Err, ": widget: that didn't work; try: omarchy plugin add https://github.com/eyadsibai/omarchy-rimokon-plugin --enable") || says(h, menuFile) == "" {
		t.Errorf("without the network: %+v", r)
	}
	if got := chordsIn(says(h, hyprOwn)); !slices.Equal(got, []string{"SUPER + SHIFT + R", "SUPER + ALT + P"}) {
		t.Errorf("without the widget the keys are %q", got)
	}
	must(t, os.Remove(h.Path("no-network")))
	h.File("widget-version", "0.5.0", 0o600)
	h.Rimokon("omarchy", "install", "widget", "--yes").WantMatch(0, anything, "")
	// Scripts and the widget itself ask for one part: its line, and by the exit code whether something's to be done
	h.Rimokon("omarchy", "status", "widget").Want(1, "  ! widget   on the bar, but older than this Rimokon (0.5.0, and 0.6.0 is out)\n", "")
	h.Rimokon("omarchy", "status", "menu", "windows").WantMatch(0, `^  ✓ menu .*\n  ✓ windows .*\n$`, "")
	if r := h.Rimokon("omarchy"); r.Code != 1 || !strings.Contains(r.Out, "on the bar, but older than this Rimokon (0.5.0, and 0.6.0 is out)\n") {
		t.Errorf("an old one: %+v", r)
	}
	// Omarchy updates none whose files were changed. Trying that again leads nowhere: it says what does
	h.File("no-network", "", 0o600)
	r = h.Rimokon("omarchy", "install", "widget", "--yes")
	if r.Code != 1 || !strings.HasSuffix(r.Err, ": widget: that didn't work, and Omarchy says why above. If you changed its files, first run rimokon omarchy remove widget, then this again; your changes are gone then\n") {
		t.Errorf("an update that fails: %+v", r)
	}
	must(t, os.Remove(h.Path("no-network")))
	// The newer one isn't in the plugin's repository yet: it isn't said to be there, and the bar isn't started again for it
	h.File("omarchy-did", "", 0o600)
	r = h.Rimokon("omarchy", "install", "widget", "--yes")
	if r.Code != 1 || !strings.Contains(r.Err, ": widget: it's still 0.5.0, as nothing newer is out yet or you left it; try again later\n") || says(h, "omarchy-did") != "plugin update eyad.rimokon --yes\n" {
		t.Errorf("with nothing newer: %+v, and omarchy did %q", r, says(h, "omarchy-did"))
	}
	h.File("omarchy-did", "", 0o600)
	h.File("widget-version", "0.6.0", 0o600)
	h.Rimokon("omarchy", "install", "widget", "--yes").WantMatch(0, anything, "")
	if got, want := says(h, "omarchy-did"), "plugin update eyad.rimokon --yes\nrestart shell\n"; got != want {
		t.Errorf("omarchy did %q, want %q", got, want)
	}
	// One that was copied there, as install.sh does it, is nothing that Omarchy can update: it says what to do instead
	h.File(".config/omarchy/plugins/eyad.rimokon/manifest.json", `{"version":"0.5.0"}`, 0o600)
	must(t, os.Remove(h.Path(".config/omarchy/plugins/eyad.rimokon/.git")))
	h.File("omarchy-did", "", 0o600)
	failed(t, h.Rimokon("omarchy", "install", "widget", "--yes"), 1, "rimokon: widget: on the bar, but older than this Rimokon (0.5.0, and 0.6.0 is out). "+
		"Omarchy can't update a copy, so first run rimokon omarchy remove widget, then this again\n")
	if r := h.Rimokon("doctor"); !strings.Contains(r.Out, "→ rimokon omarchy remove widget, then rimokon omarchy install widget\n") || says(h, "omarchy-did") != "" {
		t.Errorf("a copy: %+v, and omarchy did %q", r, says(h, "omarchy-did"))
	}
}

// One that's installed but off the bar is renewed first if it's old: on the bar it would run commands that are gone.
func TestOmarchy_TheWidgetThatsOff(t *testing.T) {
	t.Parallel()
	const manifest, git = ".config/omarchy/plugins/eyad.rimokon/manifest.json", ".config/omarchy/plugins/eyad.rimokon/.git"
	const old = "installed, but not on the bar, and older than this Rimokon (0.5.0, and 0.6.0 is out)"
	off := func(version string) *contract.Home {
		h := newDesk(t)
		must(t, os.MkdirAll(h.Path(git), 0o700))
		h.File(manifest, `{"version":"`+version+`"}`, 0o600)
		h.File("plugins", `[{"id":"eyad.rimokon","enabled":false}]`, 0o600)
		return h
	}
	for name, tc := range map[string]struct{ version, says, does, plan string }{
		"current": {"0.6.0", "installed, but not on the bar", "plugin enable eyad.rimokon\n", "           runs omarchy plugin enable eyad.rimokon\n"},
		"old": {"0.5.0", old, "plugin update eyad.rimokon --yes\nplugin enable eyad.rimokon\nrestart shell\n", "           runs omarchy plugin update eyad.rimokon\n" +
			"           runs omarchy plugin enable eyad.rimokon\n           and starts Omarchy's shell again, for the new version\n"},
	} {
		h := off(tc.version)
		// Off it does no harm: nothing for a script or the doctor
		h.Rimokon("omarchy", "status", "widget").Want(0, "  - widget   "+tc.says+"\n", "")
		if r := h.Rimokon("omarchy", "install", "widget", "--print"); !strings.HasSuffix(r.Out, tc.plan) {
			t.Errorf("%s: the plan is %q", name, r.Out)
		}
		h.Rimokon("omarchy", "install", "widget", "--yes").WantMatch(0, `(?s).*\n  ✓ widget   on the bar\n$`, "")
		if got := says(h, "omarchy-did"); got != tc.does {
			t.Errorf("%s: omarchy did %q, want %q", name, got, tc.does)
		}
	}

	// Nothing newer is out yet: it stays off
	h := off("0.5.0")
	h.File("widget-version", "0.5.0", 0o600)
	r := h.Rimokon("omarchy", "install", "widget", "--yes")
	if r.Code != 1 || !strings.HasSuffix(r.Err, ": widget: it's still 0.5.0, as nothing newer is out yet or you left it; try again later\n") ||
		says(h, "omarchy-did") != "plugin update eyad.rimokon --yes\n" {
		t.Errorf("with nothing newer: %+v, and omarchy did %q", r, says(h, "omarchy-did"))
	}

	// A copy can't be updated, asked for it or for everything
	h = off("0.5.0")
	must(t, os.Remove(h.Path(git)))
	const copied = "rimokon: widget: " + old + ". Omarchy can't update a copy, so first run rimokon omarchy remove widget, then this again\n"
	failed(t, h.Rimokon("omarchy", "install", "widget", "--yes"), 1, copied)
	if r := h.Rimokon("omarchy", "install", "--yes"); r.Code != 1 || ownName.ReplaceAllString(r.Err, "rimokon: ") != copied || says(h, "omarchy-did") != "" {
		t.Errorf("a copy, with the rest: %+v, and omarchy did %q", r, says(h, "omarchy-did"))
	}
}

// The keys that ask the widget go with it. They come back with it, however it came, but not where somebody took them out by
// hand, nor those that do something else by then.
func TestOmarchy_TheWidgetsKeysComeBackWithIt(t *testing.T) {
	t.Parallel()
	h := newDesk(t)
	all := []string{"SUPER + SHIFT + R", "SUPER + ALT + P", "SUPER + XF86AudioRaiseVolume", "SUPER + XF86AudioLowerVolume", "SUPER + XF86AudioMute", "SUPER + XF86AudioPlay"}
	keys := func(when string, want []string) {
		t.Helper()
		if got := chordsIn(says(h, hyprOwn)); !slices.Equal(got, want) {
			t.Errorf("%s the keys are %q, want %q", when, got, want)
		}
	}
	omarchy := func(words ...string) *contract.Result { return h.Rimokon(append([]string{"omarchy"}, words...)...) }
	omarchy("install", "--yes").WantMatch(0, anything, "")
	keys("at first", all)
	omarchy("remove", "widget", "--yes").WantMatch(0, anything, "")
	keys("without it", all[:2])
	omarchy("install", "widget", "--yes").WantMatch(0, `(?s).*\n  ✓ widget   on the bar\n  ✓ keys     Super\+Shift\+R · .* · Super\+Play\n$`, "")
	keys("with it again", all)

	// It came from Omarchy's own command. Another part that's asked for changes no key
	omarchy("remove", "widget", "--yes").WantMatch(0, anything, "")
	must(t, os.MkdirAll(h.Path(".config/omarchy/plugins/eyad.rimokon/.git"), 0o700))
	h.File(".config/omarchy/plugins/eyad.rimokon/manifest.json", `{"version":"0.6.0"}`, 0o600)
	h.File("plugins", `[{"id":"eyad.rimokon","enabled":true}]`, 0o600)
	omarchy("install", "menu", "--yes").WantMatch(0, anything, "")
	keys("for another part", all[:2])
	h.File("their-binds", `{"modmask":64,"submap":"","key":"XF86AudioMute","description":"Quiet"}`, 0o600)
	omarchy("install", "--yes").WantMatch(0, `(?s)^  keys     Super\+Shift\+R .*left out: Super\+Mute does something already: Quiet\n.*`, "")
	keys("where one isn't free", slices.Delete(slices.Clone(all), 4, 5))
	omarchy("install", "--yes").Want(0, "It's all there and up to date.\n", "")

	var without []string
	for _, line := range strings.SplitAfter(says(h, hyprOwn), "\n") {
		if !strings.Contains(line, "XF86") {
			without = append(without, line)
		}
	}
	h.File(hyprOwn, strings.Join(without, ""), 0o644)
	h.Run("hyprctl", "reload")
	omarchy("install", "--yes").Want(0, "It's all there and up to date.\n", "")
	keys("taken out by hand,", all[:2])
}

// Only Omarchy's shell can say whether the widget is on the bar. While it doesn't answer, the rest still goes.
func TestOmarchy_RemovedWhileTheShellIsAway(t *testing.T) {
	t.Parallel()
	h := newDesk(t)
	h.Rimokon("omarchy", "install", "--yes").WantMatch(0, anything, "")
	h.File("plugins", "omarchy-shell: not running", 0o600)
	const why = "rimokon: widget: Omarchy's shell doesn't answer, so it can't be taken off the bar; try again on the desktop\n"
	r := h.Rimokon("omarchy", "remove", "--yes")
	if got := ownName.ReplaceAllString(r.Err, "rimokon: "); r.Code != 1 || got != why || !strings.HasSuffix(r.Out, "  gone: windows\n  gone: keys\n  gone: menu\n") {
		t.Errorf("%+v", r)
	}
	if says(h, hyprMain) != theirs || says(h, hyprOwn) != "" || strings.Contains(says(h, "omarchy-did"), "plugin remove") {
		t.Errorf("hyprland.lua is %q, rimokon.lua %q, and omarchy did %q", says(h, hyprMain), says(h, hyprOwn), says(h, "omarchy-did"))
	}
	failed(t, h.Rimokon("omarchy", "remove", "widget", "--yes"), 1, why)
	h.Rimokon("omarchy", "remove", "menu", "--yes").Want(0, "Nothing of it is there.\n", "")
	must(t, os.RemoveAll(h.Path(".config/omarchy/plugins/eyad.rimokon")))
	h.Rimokon("omarchy", "remove", "--yes").Want(0, "Nothing of it is there.\n", "")
}

// On any other desktop it says so, and the doctor says nothing of it.
func TestOmarchy_AnotherDesktop(t *testing.T) {
	t.Parallel()
	h := contract.New(t)
	if r := h.Rimokon("doctor"); strings.Contains(r.Out, "Omarchy") {
		t.Errorf("the doctor says %q", r.Out)
	}
	for _, line := range []string{"omarchy", "omarchy status", "omarchy install --yes", "omarchy install --print", "omarchy remove --yes"} {
		failed(t, h.Rimokon(strings.Fields(line)...), 1, "rimokon: this isn't an Omarchy desktop (there's no omarchy command)\n")
	}
}

func TestOmarchy_Words(t *testing.T) {
	t.Parallel()
	h := newDesk(t)
	const usage = "usage: rimokon omarchy [status [widget] [menu] [windows] [keys]]\n       rimokon omarchy install [widget] [menu] [windows] [keys] [--yes] [--print]\n       rimokon omarchy remove [widget] [menu] [windows] [keys] [--yes]\n"
	for _, line := range []string{"omarchy instal", "omarchy install bar", "omarchy status bar", "omarchy status --yes", "omarchy remove --print", "omarchy --yes"} {
		h.Rimokon(strings.Fields(line)...).Want(2, "", "rimokon: "+usage)
	}
	if r := h.Rimokon("omarchy", "--help"); r.Code != 0 || !strings.Contains(r.Out, "rimokon omarchy install") {
		t.Errorf("%+v", r)
	}
	if says(h, hyprOwn)+says(h, "omarchy-did") != "" {
		t.Error("something was changed")
	}
}

// The doctor tells of the parts that are there: one that's out of date or broken comes with what to do.
func TestOmarchy_TheDoctor(t *testing.T) {
	t.Parallel()
	h := newDesk(t)
	if r := h.Rimokon("doctor"); strings.Contains(r.Out, "Omarchy") {
		t.Errorf("with nothing of it there: %q", r.Out)
	}
	h.Rimokon("omarchy", "install", "--yes").WantMatch(0, anything, "")
	r := h.Rimokon("doctor")
	_, desk, _ := strings.Cut(r.Out, "Omarchy:\n")
	if parts := strings.SplitN(desk, "\n", 5); len(parts) < 5 || strings.Count(strings.Join(parts[:4], "\n"), "  ✓ ") != 4 {
		t.Errorf("with all of it there: %q", r.Out)
	}
	h.File(hyprMain, theirs, 0o644)
	withMenu(t, h, strings.Replace(allRows(t), "rimokon tv on", "rimokon on", 1))
	if r := h.Rimokon("doctor"); !strings.Contains(r.Out, "rimokon omarchy install windows") || !strings.Contains(r.Out, "rimokon omarchy install menu") {
		t.Errorf("with two that aren't well: %q", r.Out)
	}
}

// Hyprland finds each window by its title, in every language that the windows come in.
func TestOmarchy_ItsWindowsAreFound(t *testing.T) {
	t.Parallel()
	h := newDesk(t)
	h.Rimokon("omarchy", "install", "windows", "--yes").WantMatch(0, anything, "")
	rules := regexp.MustCompile(`class = "([^"]+)", title = "([^"]+)"`).FindAllStringSubmatch(says(h, hyprOwn), -1)
	titles := []string{"remote.windowTitle", "cast.windowTitle", "palette.title"}
	if len(rules) != len(titles) {
		t.Fatalf("the rules are for %q", rules)
	}
	files, err := filepath.Glob(contract.Repo("apps", "linux", "i18n", "*.json"))
	if err != nil || len(files) < 2 {
		t.Fatalf("the windows' languages: %q, %v", files, err)
	}
	for _, file := range files {
		b, err := os.ReadFile(file)
		must(t, err)
		var words map[string]any
		must(t, json.Unmarshal(b, &words))
		for i, key := range titles {
			title, ok := words[key].(string)
			if !ok {
				continue // it's in English there
			}
			for j, rule := range rules {
				if found, err := regexp.MatchString(rule[2], title); err != nil || found != (i == j) {
					t.Errorf("%s: %q is found by %q: %t, %v", filepath.Base(file), title, rule[2], found, err)
				}
			}
		}
	}
}

// Hyprland itself has nothing against the file, read from Omarchy's own settings as on a real desktop. Not in CI, which
// has no Hyprland: RIMOKON_HYPRLAND=1 go test ./internal/contract/rimokon -run TestHyprlandTakesTheFile
func TestHyprlandTakesTheFile(t *testing.T) {
	if os.Getenv("RIMOKON_HYPRLAND") != "1" {
		t.Skip("needs RIMOKON_HYPRLAND=1, Hyprland and Omarchy")
	}
	hyprland, err := exec.LookPath("Hyprland")
	must(t, err)
	h := newDesk(t)
	h.Stub("sunshine", "exit 0")
	settings, err := filepath.Glob("/usr/share/omarchy/config/hypr/*.lua")
	if err != nil || len(settings) == 0 {
		t.Fatalf("Omarchy's own settings: %q, %v", settings, err)
	}
	for _, file := range settings {
		b, err := os.ReadFile(file)
		must(t, err)
		h.File(filepath.Join(".config/hypr", filepath.Base(file)), string(b), 0o644)
	}
	h.Rimokon("omarchy", "install", "--yes").WantMatch(0, anything, "")
	if got := chordsIn(says(h, hyprOwn)); len(got) != 7 {
		t.Fatalf("the keys are %q", got)
	}
	verify := func() (string, int) {
		t.Helper()
		// Now and then it crashes on its way out, whatever the file says
		for range 3 {
			cmd := exec.Command(hyprland, "--verify-config", "-c", h.Path(hyprMain))
			cmd.Env = []string{"HOME=" + h.Dir, "PATH=" + h.Path("bin") + ":" + os.Getenv("PATH"), "XDG_RUNTIME_DIR=" + t.TempDir(), "OMARCHY_PATH=/usr/share/omarchy", "LANG=C.UTF-8"}
			out, _ := cmd.CombinedOutput()
			if code := cmd.ProcessState.ExitCode(); code == 0 || code == 1 {
				return string(out), code
			}
		}
		t.Fatal("it crashed three times")
		return "", 0
	}
	if out, code := verify(); code != 0 || !strings.Contains(out, "config ok") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	// And it does read it: what's wrong in there, it says
	h.File(hyprOwn, strings.Replace(says(h, hyprOwn), "float = true", "flaot = true", 1), 0o644)
	if out, code := verify(); code != 1 || !strings.Contains(out, "flaot") {
		t.Errorf("with a mistake in it, exit %d:\n%s", code, out)
	}
}

func TestOmarchy_KeepsEarlierEditsWhenSavingAgain(t *testing.T) {
	for _, link := range []bool{false, true} {
		t.Run(fmt.Sprintf("link=%t", link), func(t *testing.T) {
			t.Parallel()
			h := newDesk(t)
			h.Rimokon("omarchy", "install", "windows", "keys", "--yes").WantMatch(0, anything, "")
			first := says(h, hyprOwn) + "-- my first edit\n"
			h.File(hyprOwn, first, 0600)
			h.Rimokon("omarchy", "install", "windows", "keys", "--yes").WantMatch(0, anything, "")
			saved := hyprOwn + ".old"
			if link {
				if err := os.Rename(h.Path(saved), h.Path(saved+".kept")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(h.Path(saved+".kept"), h.Path(saved)); err != nil {
					t.Fatal(err)
				}
			}
			second := says(h, hyprOwn) + "-- my second edit\n"
			h.File(hyprOwn, second, 0600)
			h.Rimokon("omarchy", "install", "windows", "keys", "--yes").WantMatch(0, anything, "")
			if says(h, saved) != first {
				t.Error("the earlier backup was overwritten")
			}
			if says(h, saved+".1") != second {
				t.Error("the latest edit was not saved separately")
			}
		})
	}
}
