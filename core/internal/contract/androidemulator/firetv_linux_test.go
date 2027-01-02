package androidemulator

import (
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// console is the port of the emulator's console. The one after it is its ADB service's.
func (e *emulator) console() int {
	e.t.Helper()
	port, err := strconv.Atoi(strings.TrimPrefix(e.identity.serial, "emulator-"))
	must(e.t, err)
	return port
}

// adbKey is the key of the adb program here, which the emulator has known from its start.
func (e *emulator) adbKey() []byte {
	e.t.Helper()
	for _, name := range []string{".android/adbkey", "adbkey"} {
		if key, err := os.ReadFile(filepath.Join(e.cache, "android-home", name)); err == nil {
			return key
		}
	}
	e.t.Fatal("the adb program has no key")
	return nil
}

// asFireTV gives e's commands settings of their own, where the emulator is a Fire TV, and this key for it, if any.
func (e *emulator) asFireTV(key []byte) {
	e.t.Helper()
	dir, err := os.MkdirTemp(e.home, "firetv-")
	must(e.t, err)
	e.t.Cleanup(func() { must(e.t, os.RemoveAll(dir)) })
	to := filepath.Join(dir, "rimokon")
	must(e.t, os.MkdirAll(filepath.Join(to, "keys"), 0o700))
	conf := fmt.Sprintf("default = 'emulator'\n[tv.emulator]\nkind = 'firetv'\nhost = '127.0.0.1'\napi_port = %d\n", e.console()+1)
	must(e.t, os.WriteFile(filepath.Join(to, "config.toml"), []byte(conf), 0o600))
	if key != nil {
		must(e.t, os.WriteFile(filepath.Join(to, "keys/emulator.firetv-adb-key"), key, 0o600))
	}
	e.rimokonEnv = append(slices.Clone(e.rimokonEnv), "XDG_CONFIG_HOME="+dir)
}

// allow ticks "Always allow from this computer" in the question on the screen, and allows it.
func (e *emulator) allow() {
	e.t.Helper()
	tap := func(what string, is func(uiNode) bool) {
		e.t.Helper()
		e.wait(what, 30*time.Second, func() bool {
			nodes := e.ui()
			i := slices.IndexFunc(nodes, is)
			if i >= 0 {
				e.tap(nodes[i])
			}
			return i >= 0
		})
	}
	tap("the box in the question", func(n uiNode) bool { return strings.HasSuffix(n.Class, "CheckBox") })
	yes := regexp.MustCompile(`(?i)^(allow|ok)$`)
	tap("the button that allows it", func(n uiNode) bool {
		return strings.HasSuffix(n.Class, "Button") && yes.MatchString(strings.TrimSpace(n.Text))
	})
}

// The ADB client that controls a Fire TV, and what a Fire TV is asked, against the ADB service and the programs of a
// real Android. The emulator is no Fire TV, so this says nothing about Fire OS itself.
func TestFireTVDriver(t *testing.T) {
	e := newEmulator(t)
	e.asFireTV(e.adbKey())
	if e.wakefulness() != "Awake" {
		e.shell("input keyevent KEYCODE_WAKEUP")
	}
	part := func(name string, test func(t *testing.T, e *emulator)) {
		t.Run(name, func(t *testing.T) {
			its := *e
			its.t = t
			test(t, &its)
		})
	}
	part("status", func(t *testing.T, e *emulator) {
		out := e.command("status").ok(t)
		for _, pattern := range []string{`(?m)^tv: +Fire TV`, `(?m)^power: +Active$`, `(?m)^app: +[\w.]+$`} {
			if !regexp.MustCompile(pattern).MatchString(out) {
				t.Errorf("status lacks %s", pattern)
			}
		}
	})
	part("keys", func(t *testing.T, e *emulator) {
		e.openSettings()
		var before focusIdentity
		e.wait("focused Settings view", 20*time.Second, func() bool { f, ok := e.focused(); before = f; return ok })
		e.command("key", "DOWN").ok(t)
		e.wait("focus to move", 20*time.Second, func() bool { f, ok := e.focused(); return ok && f != before })
		e.command("key", "HOME").ok(t)
		e.wait("HOME leaves Settings", 20*time.Second, func() bool { p := e.resumed(); return p != "" && p != settings })
	})
	part("apps", func(t *testing.T, e *emulator) {
		var apps []struct{ ID string }
		must(t, json.Unmarshal([]byte(e.command("apps", "--all", "--json").ok(t)), &apps))
		if !slices.ContainsFunc(apps, func(a struct{ ID string }) bool { return a.ID == settings }) {
			t.Errorf("the %d apps lack the TV's settings", len(apps))
		}
		e.command("app", settings).ok(t)
		e.wait("Settings in front", 20*time.Second, func() bool { return e.resumed() == settings })
		if out := e.command("tv", "foreground").ok(t); strings.TrimSpace(out) != settings {
			t.Errorf("in front, it says, is %q", out)
		}
		e.command("close", settings).ok(t)
		e.wait("Settings closed", 20*time.Second, func() bool { return e.resumed() != settings })
	})
	part("typing", func(t *testing.T, e *emulator) {
		e.openSearchField()
		e.command("type", "big buck 100%s").ok(t)
		e.wait("the text", 20*time.Second, func() bool { return e.fieldHas("big buck 100%s") })
		e.goHome()
	})
	part("picture", func(t *testing.T, e *emulator) {
		if _, err := png.Decode(strings.NewReader(e.command("shot", "-").ok(t))); err != nil {
			t.Errorf("that's no picture: %v", err)
		}
	})
	part("volume", func(t *testing.T, e *emulator) {
		level, _ := e.musicVolume()
		r := e.command("vol")
		if r.code != 0 {
			t.Skipf("the emulator plays its sound elsewhere, or has no level (%d)", level)
		}
		if got := integer(t, strings.Fields(r.out)[0]); got != level {
			t.Errorf("the volume is %d, it says %d", level, got)
		}
		to := max(1, level-1)
		e.command("vol", strconv.Itoa(to)).ok(t)
		e.wait("the new volume", 20*time.Second, func() bool { got, _ := e.musicVolume(); return got == to })
		for _, command := range []string{"mute", "unmute"} {
			e.command(command).ok(t)
			if _, muted := e.musicVolume(); muted != (command == "mute") {
				t.Errorf("after %s, muted is %t", command, muted)
			}
		}
	})
	part("pipe", func(t *testing.T, e *emulator) {
		e.openSettings()
		p := e.live("pipe")
		for _, c := range []struct {
			field string
			value any
		}{{"ready", true}, {"power", "Active"}, {"app", settings}} {
			p.wait(c.field, func(out string) bool {
				found, err := pipeEvent(out, func(e map[string]any) bool { return e[c.field] == c.value })
				must(t, err)
				return found
			})
		}
		p.send("key HOME")
		e.wait("HOME from the pipe", 20*time.Second, func() bool { app := e.resumed(); return app != "" && app != settings })
		p.finish()
	})
	part("off and on", func(t *testing.T, e *emulator) {
		e.command("off").ok(t)
		e.wait("standby", 30*time.Second, func() bool { w := e.wakefulness(); return w == "Asleep" || w == "Dozing" })
		e.command("on").ok(t)
		e.wait("awake", 30*time.Second, func() bool { return e.wakefulness() == "Awake" })
	})
	part("a computer that it doesn't know", func(t *testing.T, e *emulator) {
		e.asFireTV(nil)
		p := e.live("pair")
		said := func() string { p.mu.Lock(); defer p.mu.Unlock(); return p.out.String() + p.err.String() }
		ended := func() bool {
			select {
			case <-p.done:
				return true
			default:
				return false
			}
		}
		asks := func() bool { return strings.Contains(said(), "Always allow from this computer") }
		e.wait("the question, or an end", 60*time.Second, func() bool { return asks() || ended() })
		if !asks() {
			t.Skip("this image lets any computer in")
		}
		e.allow()
		e.wait("the end of pairing", 60*time.Second, ended)
		if !strings.Contains(said(), "an Android device, but not a Fire TV") { // it's seen only once the computer is allowed
			t.Errorf("pairing ended with %q", said())
		}
		e.command("status").ok(t) // it's remembered
	})
}
