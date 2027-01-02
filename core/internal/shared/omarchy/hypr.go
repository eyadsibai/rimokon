package omarchy

import (
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
)

// What Rimokon adds to Hyprland's settings: one file of its own, rimokon.lua, and one line at the
// end of the user's hyprland.lua that reads it. The file is written whole each time. It holds how
// Rimokon's windows open, keys for the TV, or both; what it holds is read back from it.

// WindowClass is what Rimokon's windows are called to the desktop: the name of their .desktop file.
const WindowClass = "rimokon"

const (
	hyprHead = "-- Rimokon on Hyprland: written by `rimokon omarchy install`, each time anew."
	hyprMark = "-- Rimokon's mark, by which it sees whether this file was changed: "
	hyprRead = `require("default.hypr.require_optional").module("hypr.rimokon")`
	hyprLine = hyprRead + " -- added by `rimokon omarchy install`; `rimokon omarchy remove` takes it away"

	hyprWindows = "-- Windows: "
)

// Titles of Rimokon's windows, in the languages they come in (apps/linux/i18n): the remote and the
// caster belong to one program, so their class alone doesn't tell them apart.
var (
	RemoteTitles  = []string{"Rimokon remote", "جهاز تحكم ريموكون"}
	CasterTitles  = []string{"Rimokon Cast", "بث ريموكون"}
	PaletteTitles = []string{"Rimokon palette", "لوحة أوامر ريموكون"}
)

// Key is a key binding that Rimokon suggests.
type Key struct {
	Chord  string // as Hyprland's settings have it: "SUPER + SHIFT + R"
	Does   string // what Omarchy's list of the keys says
	Widget bool   // it asks the widget on the bar, so it does nothing without it
	Needs  string // a program without which it does nothing; "" for none
	lua    string // the command, as the file has it
	opts   string // Hyprland's options for it
}

// Keys are the keys Rimokon suggests. Each was free in Omarchy when it was chosen; whether it's free
// on this computer is asked before it's offered (Taken). What changes with the TV's state, a level or
// play and pause, goes through the widget, which knows it and shows what the key did.
func Keys() []Key {
	const held, once = ", { locked = true, repeating = true }", ", { locked = true }"
	return []Key{
		{Chord: "SUPER + SHIFT + R", Does: "TV remote", lua: `run("rimokon remote --window --toggle")`},
		{Chord: "SUPER + ALT + P", Does: "TV palette: rooms, apps and scenes", lua: `run("rimokon palette")`},
		{Chord: "SUPER + XF86AudioRaiseVolume", Does: "TV volume up", Widget: true, lua: `bar("volumeUp")`, opts: held},
		{Chord: "SUPER + XF86AudioLowerVolume", Does: "TV volume down", Widget: true, lua: `bar("volumeDown")`, opts: held},
		{Chord: "SUPER + XF86AudioMute", Does: "TV mute", Widget: true, lua: `bar("toggleMute")`, opts: once},
		{Chord: "SUPER + XF86AudioPlay", Does: "TV play or pause", Widget: true, lua: `bar("playPause")`, opts: once},
		{Chord: "SUPER + ALT + D", Does: "TV as a display", Widget: true, Needs: "sunshine", lua: `bar("toggleScreen")`},
	}
}

var keyNames = strings.NewReplacer(" + ", "+", "SUPER", "Super", "SHIFT", "Shift", "ALT", "Alt",
	"XF86AudioRaiseVolume", "Volume up", "XF86AudioLowerVolume", "Volume down", "XF86AudioMute", "Mute", "XF86AudioPlay", "Play")

// Name is the keys as people call them: Super+Shift+R, Super+Volume up.
func (k Key) Name() string { return keyNames.Replace(k.Chord) }

func (k Key) line() string {
	return fmt.Sprintf("o.bind(%q, %q, %s%s)", k.Chord, k.Does, k.lua, k.opts)
}

// Bind is one of Hyprland's key bindings, as hyprctl -j binds has it.
type Bind struct {
	Mods   int    `json:"modmask"`
	Key    string `json:"key"`
	Submap string `json:"submap"`
	Does   string `json:"description"`
}

var modifiers = map[string]int{"SHIFT": 1, "CTRL": 4, "ALT": 8, "SUPER": 64}

// on says whether b is bound to k's keys.
func (b Bind) on(k Key) bool {
	mods, key := 0, ""
	for _, word := range strings.Split(k.Chord, " + ") {
		if m, ok := modifiers[word]; ok {
			mods |= m
		} else {
			key = word
		}
	}
	return b.Submap == "" && b.Mods == mods && strings.EqualFold(b.Key, key)
}

// Bound says whether k's keys do what Rimokon's file has them do.
func Bound(binds []Bind, k Key) bool {
	return slices.ContainsFunc(binds, func(b Bind) bool { return b.on(k) && b.Does == k.Does })
}

// Taken is what else k's keys do in Hyprland now, and whether they do anything else. ours is
// whether Rimokon's file has k already: then one binding that does the same is that one.
func Taken(binds []Bind, k Key, ours bool) (by string, taken bool) {
	for _, b := range binds {
		if !b.on(k) {
			continue
		}
		if ours && b.Does == k.Does {
			ours = false
			continue
		}
		if b.Does != "" {
			return b.Does, true
		}
		by, taken = "something of your own", true
	}
	return by, taken
}

// Hypr is what Hyprland's settings have of Rimokon now.
type Hypr struct {
	File string // rimokon.lua
	Main string // the user's hyprland.lua

	There   bool  // there is a hyprland.lua
	Written bool  // Rimokon's file is there
	Foreign bool  // a file of that name is there that Rimokon didn't write
	Edited  bool  // somebody has changed Rimokon's file since
	Read    bool  // hyprland.lua has the line that reads it
	Windows bool  // the file says how the windows open
	Keys    []Key // and has these keys

	text string // what the file says
}

var boundKey = regexp.MustCompile(`(?m)^o\.bind\("([^"]+)"`)

// ReadHypr looks at Hyprland's settings in home; it changes nothing.
func ReadHypr(home string) (Hypr, error) {
	dir := filepath.Join(home, ".config", "hypr")
	h := Hypr{File: filepath.Join(dir, "rimokon.lua"), Main: filepath.Join(dir, "hyprland.lua")}
	main, err := os.ReadFile(h.Main)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return h, err
	}
	h.There = err == nil
	h.Read = lineAt(string(main)) >= 0
	text, err := os.ReadFile(h.File)
	if errors.Is(err, fs.ErrNotExist) {
		return h, nil
	}
	if err != nil {
		return h, err
	}
	h.text = string(text)
	if !strings.HasPrefix(h.text, hyprHead+"\n") {
		h.Foreign = true
		return h, nil
	}
	h.Written = true
	body, mark, found := strings.Cut(h.text, hyprMark)
	h.Edited = !found || strings.TrimSpace(mark) != markOf(body)
	h.Windows = strings.Contains(body, "\n"+hyprWindows)
	for _, found := range boundKey.FindAllStringSubmatch(body, -1) {
		for _, k := range Keys() {
			if k.Chord == found[1] {
				h.Keys = append(h.Keys, k)
			}
		}
	}
	return h, nil
}

// Current says whether the file is what this version of Rimokon writes for what it holds.
func (h Hypr) Current() bool { return h.Written && h.text == HyprText(h.Windows, h.Keys) }

// HasKey says whether the file has k.
func (h Hypr) HasKey(k Key) bool {
	for _, own := range h.Keys {
		if own.Chord == k.Chord {
			return true
		}
	}
	return false
}

func markOf(text string) string { return fmt.Sprintf("%08x", crc32.ChecksumIEEE([]byte(text))) }

// HyprText is rimokon.lua with these parts.
func HyprText(windows bool, keys []Key) string {
	var b strings.Builder
	b.WriteString(hyprHead + `
-- To change something, write it in hyprland.lua, below the line that reads this file.
-- To take all of it away: rimokon omarchy remove

-- Nothing to do once Rimokon is uninstalled
if o.cmd_missing("rimokon") then return end
`)
	if windows {
		one := func(titles []string) string {
			return fmt.Sprintf(`{ class = "^%s$", title = "^(%s)$" }`, WindowClass, strings.Join(titles, "|"))
		}
		fmt.Fprintf(&b, `
%sthe remote stays at the right edge, on every workspace; the caster and the palette open in the middle
o.window("^%s$", { float = true })
o.window(%s, {
  pin = true,
  -- Halfway up, below the bar: it grows and shrinks from its middle, and so stays on the screen
  move = { "monitor_w-window_w-40", "(monitor_h-window_h)/2+13" },
  tag = "-omarchy-titlebar", -- it has a header of its own, to drag and to close it
})
o.window(%s, { center = true })
o.window(%s, {
  center = true,
  stay_focused = true,
  no_anim = true,
  tag = "-omarchy-titlebar", -- it comes and goes like a menu
})
`, hyprWindows, WindowClass, one(RemoteTitles), one(CasterTitles), one(PaletteTitles))
	}
	if len(keys) > 0 {
		b.WriteString(`
-- Keys
local function run(command) -- and say in a notification why it failed
  return "said=$(" .. command .. [[ 2>&1) || omarchy-notification-send -g 󰔂 Rimokon "$(echo "$said" | sed '$!d; s/^rimokon: //')"]]
end
local function bar(method) -- of Rimokon on the bar, which shows what it did
  return "omarchy-shell eyad.rimokon " .. method .. " || omarchy-notification-send -g 󰔂 Rimokon 'This key works while Rimokon is on the bar'"
end
`)
		for _, k := range keys {
			b.WriteString(k.line() + "\n")
		}
	}
	b.WriteString("\n")
	return b.String() + hyprMark + markOf(b.String()) + "\n"
}

// ErrReadOnly is a hyprland.lua, or its folder, that another tool keeps.
var ErrReadOnly = errors.New("isn't writable (managed by another tool?)")

// Write puts these parts into rimokon.lua, with the line in hyprland.lua that reads it; with none,
// both go. A file that somebody changed is kept beside it: kept is its new name.
func (h Hypr) Write(windows bool, keys []Key) (kept string, err error) {
	if h.Foreign {
		return "", fmt.Errorf("%s isn't Rimokon's: move it out of the way first", h.File)
	}
	none := !windows && len(keys) == 0
	if h.Read == none { // the line has to be added, or taken out
		if err := rewritable(h.Main); err != nil {
			return "", err
		}
	}
	if h.Edited {
		kept, err = h.keepEdits()
		if err != nil {
			return "", err
		}
	}
	if none {
		if err := h.line(false); err != nil {
			return kept, err
		}
		if err := os.Remove(h.File); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return kept, err
		}
		return kept, nil
	}
	if err := Replace(h.File, HyprText(windows, keys)); err != nil {
		return kept, err
	}
	return kept, h.line(true)
}

// Restore puts both files back to how they were when h was read, after a Write.
func (h Hypr) Restore() error {
	var err error
	if h.Written {
		err = Replace(h.File, h.text)
	} else if err = os.Remove(h.File); errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	now, lerr := os.ReadFile(h.Main)
	if lerr == nil {
		was := h.Read
		h.Read = lineAt(string(now)) >= 0
		lerr = h.line(was)
	}
	return errors.Join(err, lerr)
}

// line puts the line that reads rimokon.lua at the end of hyprland.lua, or takes it out. The rest of
// the file stays as it is to the byte: one that didn't end with a new line doesn't get one.
func (h Hypr) line(want bool) error {
	if h.Read == want {
		return nil
	}
	b, err := os.ReadFile(h.Main)
	if err != nil {
		return err
	}
	text := string(b)
	if want {
		if text == "" || strings.HasSuffix(text, "\n") {
			return Replace(h.Main, text+hyprLine+"\n")
		}
		return Replace(h.Main, text+"\n"+hyprLine)
	}
	for at := lineAt(text); at >= 0; at = lineAt(text) {
		end := strings.IndexByte(text[at:], '\n')
		if end < 0 { // the last line, without a new line: the one before it was ours too
			text = strings.TrimSuffix(text[:at], "\n")
		} else {
			text = text[:at] + text[at+end+1:]
		}
	}
	return Replace(h.Main, text)
}

// lineAt is where the line that reads rimokon.lua begins; -1 without one. One that's commented out
// isn't one.
func lineAt(text string) int {
	at := 0
	for _, l := range strings.SplitAfter(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), hyprRead) {
			return at
		}
		at += len(l)
	}
	return -1
}

// rewritable says why file can't be written anew (Replace), nil when it can.
func rewritable(file string) error {
	target, err := filepath.EvalSymlinks(file)
	if err != nil {
		return err
	}
	const write = 2 // W_OK
	if syscall.Access(target, write) != nil || syscall.Access(filepath.Dir(target), write) != nil {
		return fmt.Errorf("%s %w; add this line to it yourself: %s", file, ErrReadOnly, hyprRead)
	}
	return nil
}

// Replace writes text to file in one step, so that a program that reads it never sees half of it.
// A link stays one: what it points at is written. Its mode stays too.
func Replace(file, text string) error {
	if target, err := filepath.EvalSymlinks(file); err == nil {
		file = target
	}
	mode := fs.FileMode(0o644)
	if st, err := os.Stat(file); err == nil {
		mode = st.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), "."+filepath.Base(file)+".")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // gone already once it's renamed
	_, err = tmp.WriteString(text)
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}

// keepEdits chooses a fresh name for each save. An old backup can be a link
// or the only copy of an earlier edit.
func (h Hypr) keepEdits() (string, error) {
	base := h.File + ".old"
	name := base
	for n := 1; ; n++ {
		f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, fs.ErrExist) {
			name = fmt.Sprintf("%s.%d", base, n)
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.WriteString(h.text)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			os.Remove(name)
			return "", err
		}
		return name, nil
	}
}
