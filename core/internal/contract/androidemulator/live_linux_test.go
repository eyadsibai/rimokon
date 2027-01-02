package androidemulator

import (
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func pipeEvent(out string, pred func(map[string]any) bool) (bool, error) {
	matched := false
	for {
		line, rest, complete := strings.Cut(out, "\n")
		if !complete {
			return matched, nil
		}
		out = rest
		if strings.TrimSpace(line) == "" {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			return false, err
		}
		if event == nil {
			return false, fmt.Errorf("pipe event is not a JSON object")
		}
		matched = matched || pred(event)
	}
}

// appLine is the app in front as a status prints it.
func appLine(status string) string { return match(status, `(?m)^app: +(\S+)$`) }

func TestAppLine(t *testing.T) {
	for status, want := range map[string]string{"tv:      A TV\npower:   Active\napp:     " + settings + "\nvolume:  3\n": settings,
		"power:   Active\napp:     ?\n": "?", "power:   Standby\n": ""} {
		if got := appLine(status); got != want {
			t.Errorf("app %q of %q, want %q", got, status, want)
		}
	}
}

// offersToListen says whether the pipe's ready line has the key for talking to the TV.
func offersToListen(event map[string]any) bool {
	keys, _ := event["hold_keys"].([]any)
	return slices.Contains(keys, any("VOICE"))
}

// listenAnswer is what came of a pipe's hold VOICE: that the TV listens, or why it doesn't. "" is nothing yet.
func listenAnswer(out, errs string) string {
	if why := match(errs, `(?m)\bvoice: (.+)$`); why != "" {
		return why
	}
	if listens, _ := pipeEvent(out, func(e map[string]any) bool { return e["talk"] == "listening" }); listens {
		return "it listens"
	}
	return ""
}

func TestListenAnswer(t *testing.T) {
	const ready, listens = `{"ready": true, "hold_keys": ["UP", "VOICE"]}` + "\n", `{"talk": "listening"}` + "\n"
	for _, c := range []struct{ out, errs, want string }{
		{"", "", ""},
		{ready, "", ""},
		{ready, "rimokon: pipe: key: the TV didn't take that\n", ""},
		{ready + listens, "", "it listens"},
		{ready + `{"talk": "over"}` + "\n", "", ""}, // (why is on its way)
		{ready + `{"talk": "over"}` + "\n", "rimokon: pipe: voice: the TV refused to listen\n", "the TV refused to listen"},
		{ready + listens + `{"talk": "over"}` + "\n", "rimokon: pipe: voice: the connection to the TV closed\n", "the connection to the TV closed"},
	} {
		if got := listenAnswer(c.out, c.errs); got != c.want {
			t.Errorf("answer %q to %q and %q, want %q", got, c.out, c.errs, c.want)
		}
	}
	for out, want := range map[string]bool{ready: true, `{"ready": true, "hold_keys": ["UP"]}` + "\n": false, `{"power": "Active"}` + "\n": false} {
		if got, err := pipeEvent(out, offersToListen); err != nil || got != want {
			t.Errorf("%s offers to listen: %t (%v)", out, got, err)
		}
	}
}

func TestAndroidSDKEmulator(t *testing.T) {
	e := newEmulator(t)
	e.paired()
	t.Run("status", func(t *testing.T) {
		e := *e
		e.t = t
		out := e.command("status").ok(t)
		for _, pattern := range []string{`(?m)^tv: +.+$`, `(?m)^power: +Active$`, `(?m)^app: +([\w.]+|\?)$`, `(?m)^volume: +\d+`} {
			if !regexp.MustCompile(pattern).MatchString(out) {
				t.Errorf("status lacks %s", pattern)
			}
		}
		// The app is the one adb says is in front, in every command: each has a connection of its own, on which the
		// TV can say its app a moment after the rest (#82)
		e.openSettings()
		e.wait("Settings in status", 20*time.Second, func() bool { return appLine(e.command("status").ok(t)) == settings })
		for i := range 5 {
			if app := appLine(e.command("status").ok(t)); app != settings {
				t.Errorf("status %d of 5 says %q is in front, want %s", i+1, app, settings)
			}
		}
		e.goHome()
		e.wait("another app in status", 20*time.Second, func() bool {
			app := appLine(e.command("status").ok(t))
			return app != settings && app != "?" && app != ""
		})
	})
	t.Run("keys and activities", func(t *testing.T) {
		e := *e
		e.t = t
		e.openSettings()
		var before focusIdentity
		e.wait("focused Settings view", 20*time.Second, func() bool { f, ok := e.focused(); before = f; return ok })
		e.command("key", "DOWN").ok(t)
		e.wait("focus to move", 20*time.Second, func() bool { f, ok := e.focused(); return ok && f != before })
		e.command("key", "UP").ok(t)
		e.wait("focus to return", 20*time.Second, func() bool { f, ok := e.focused(); return ok && f == before })
		e.command("key", "BACK").ok(t)
		e.wait("BACK leaves Settings", 20*time.Second, func() bool { p := e.resumed(); return p != "" && p != settings })
		e.openSettings()
		e.command("key", "HOME").ok(t)
		e.wait("HOME leaves Settings", 20*time.Second, func() bool { p := e.resumed(); return p != "" && p != settings })
	})
	t.Run("launch installed app", func(t *testing.T) {
		e := *e
		e.t = t
		if !installedPackage(e.shell("pm list packages "+youtube), youtube) {
			t.Skip("YouTube not installed in image")
		}
		if !waitUntil(45*time.Second, func() bool {
			return strings.Contains(e.shell("pm resolve-activity --brief -a android.intent.action.VIEW -d 'market://launch?id="+youtube+"'"), "com.android.vending/")
		}) {
			t.Skip("Play Store does not resolve launch links")
		}
		e.goHome()
		e.command("app", "youtube").ok(t)
		e.wait("YouTube in front", 30*time.Second, func() bool { return e.resumed() == youtube })
		e.wait("YouTube in status", 20*time.Second, func() bool { return strings.Contains(e.command("status").ok(t), youtube) })
		e.goHome()
	})
	t.Run("missing app", func(t *testing.T) {
		e := *e
		e.t = t
		e.goHome()
		r := e.command("app", "com.example.not.installed")
		if r.code == 0 {
			e.wait("Play Store in front", 20*time.Second, func() bool { return e.resumed() == "com.android.vending" })
		} else if !strings.Contains(r.err, "couldn't open com.example.not.installed") {
			t.Fatal("missing app refusal differs")
		}
		e.goHome()
	})
	t.Run("type text", func(t *testing.T) {
		e := *e
		e.t = t
		e.openSearchField()
		e.typeWithIMETrace(t, "rimokon test").ok(t)
		e.wait("typed text in the field", 20*time.Second, func() bool { return e.fieldHas("rimokon test") })
		e.goHome()
	})
	t.Run("type text over adb", func(t *testing.T) {
		e := *e
		e.t = t
		e.throughADB()
		e.openSearchField()
		// The TV's shell reads it from adb's stdin: a space, quotes, and what input text takes for a space
		const text = `Den 9 it's "ok" 50% %s $HOME;`
		e.command("type", "--adb", text).ok(t)
		e.wait("text typed over adb in the field", 20*time.Second, func() bool { return e.fieldHas(text) })
		if r := e.command("type", "--adb", "مرحبا"); r.code == 0 || !strings.Contains(r.err, "plain ASCII") {
			t.Errorf("Arabic over adb: exit %d, stderr %q", r.code, r.err)
		}
		e.goHome()
	})
	t.Run("volume and mute", func(t *testing.T) {
		e := *e
		e.t = t
		start := integer(t, e.command("vol").ok(t))
		target := 5
		if start == 5 {
			target = 8
		}
		if strings.TrimSpace(e.command("vol", strconv.Itoa(target)).ok(t)) != strconv.Itoa(target) {
			t.Fatal("volume set response differs")
		}
		e.wait("music volume to change", 20*time.Second, func() bool { v, _ := e.musicVolume(); return v >= 0 && v != start })
		e.command("vol", "up").ok(t)
		e.wait("volume up", 20*time.Second, func() bool { return integer(t, e.command("vol").ok(t)) == target+1 })
		e.command("mute").ok(t)
		e.wait("muted", 20*time.Second, func() bool { _, m := e.musicVolume(); return m })
		if !strings.Contains(e.command("status").ok(t), "(muted)") {
			t.Fatal("status lacks muted")
		}
		e.command("unmute").ok(t)
		e.wait("unmuted", 20*time.Second, func() bool { _, m := e.musicVolume(); return !m })
		if strings.Contains(e.command("status").ok(t), "(muted)") {
			t.Fatal("status still says muted")
		}
	})
	t.Run("twenty keys, each in a command of its own", func(t *testing.T) {
		e := *e
		e.t = t
		e.command("vol", "2").ok(t)
		for _, keys := range []struct {
			name string
			to   int
		}{{"VOLUMEUP", 12}, {"VOLUMEDOWN", 2}} {
			for range 10 {
				e.command("key", keys.name).ok(t)
			}
			// One that was lost would leave the volume short, and one taken twice past it
			e.wait(fmt.Sprintf("the volume at %d after ten %s keys", keys.to, keys.name), 20*time.Second, func() bool { return integer(t, e.command("vol").ok(t)) == keys.to })
		}
	})
	t.Run("JSON status", func(t *testing.T) {
		e := *e
		e.t = t
		var got struct {
			TV struct {
				ID, Backend, App string
				Reachable, On    bool
				Volume           *int
			} `json:"tv"`
		}
		e.openSettings()
		e.wait("Settings in status", 20*time.Second, func() bool { return appLine(e.command("status").ok(t)) == settings })
		for range 5 {
			must(t, json.Unmarshal([]byte(e.command("-t", "emulator", "status", "--json").ok(t)), &got))
			v := got.TV
			if v.ID != "emulator" || v.Backend != "androidtv" || !v.Reachable || !v.On || v.Volume == nil || v.App != settings {
				t.Fatalf("status JSON has missing/wrong fields (app %q)", v.App)
			}
		}
	})
	t.Run("doctor", func(t *testing.T) {
		e := *e
		e.t = t
		var got struct {
			OK     bool `json:"ok"`
			Checks []struct{ Group, Status, Title, Detail string }
		}
		must(t, json.Unmarshal([]byte(e.command("doctor", "--json").ok(t)), &got))
		ofTV := map[string]string{}
		for _, c := range got.Checks {
			if c.Group == "tv emulator" {
				ofTV[c.Title] = c.Status
			}
			if c.Status == "fail" {
				t.Errorf("%s: %s: %s", c.Group, c.Title, c.Detail)
			}
		}
		if !got.OK || ofTV["paired"] != "ok" || ofTV["answers"] != "ok" {
			t.Errorf("doctor: ok %v, and for the TV %v", got.OK, ofTV)
		}
	})
	t.Run("pipe", func(t *testing.T) {
		e := *e
		e.t = t
		e.openSettings()
		p := e.live("pipe")
		seen := func(pred func(map[string]any) bool) func(string) bool {
			return func(out string) bool {
				found, err := pipeEvent(out, pred)
				must(t, err)
				return found
			}
		}
		p.wait("ready", seen(func(e map[string]any) bool { return e["ready"] == true }))
		p.wait("power Active", seen(func(e map[string]any) bool { return e["power"] == "Active" }))
		p.wait("Settings app", seen(func(e map[string]any) bool { return e["app"] == settings }))
		before := strings.LastIndex(p.text(), "\n") + 1
		p.send("key HOME")
		other := seen(func(e map[string]any) bool { app, ok := e["app"].(string); return ok && app != "" && app != settings })
		p.wait("another app", func(out string) bool { return len(out) >= before && other(out[before:]) })
		e.wait("HOME from pipe", 20*time.Second, func() bool { app := e.resumed(); return app != "" && app != settings })
		p.finish()
	})
	// Nobody has compared yet what a TV does when it's talked to with what the simulator does (#188). So this asks
	// Google's own service whether it offers to listen and how it answers, and writes that into the log. Whatever it
	// answers, the remote must go on.
	t.Run("talking to it", func(t *testing.T) {
		e := *e
		e.t = t
		e.records()
		p := e.live("pipe")
		p.wait("ready", func(out string) bool {
			ready, err := pipeEvent(out, func(e map[string]any) bool { return e["ready"] == true })
			must(t, err)
			return ready
		})
		offered, err := pipeEvent(p.text(), offersToListen)
		must(t, err)
		t.Logf("Google's remote service offers to listen: %t", offered)
		if offered {
			began, answer := time.Now(), ""
			p.send("hold VOICE")
			waitUntil(30*time.Second, func() bool { answer = listenAnswer(p.text(), p.errors()); return answer != "" })
			t.Logf("asked to listen, after %v: %s", time.Since(began).Round(time.Millisecond), cmp.Or(answer, "no answer"))
			time.Sleep(3 * time.Second) // for the words, and for what the TV makes of them
			t.Logf("3 s later %s is in front; the pipe said %q, and on stderr %q", e.resumed(), p.text(), p.errors())
			p.send("release VOICE")
		} else if r := e.command("voice"); r.code != 2 {
			t.Errorf("rimokon voice: exit %d, stderr %q", r.code, r.err)
		}
		t.Logf("what the TV's own log has of it:\n%s", e.shell("logcat -d -t 3000 | grep -iE 'voice|assistant|tv\\.remote' | tail -40 || true"))
		e.openSettings()
		p.send("key HOME")
		e.wait("HOME from the pipe after talking", 20*time.Second, func() bool { app := e.resumed(); return app != "" && app != settings })
		p.finish()
	})
	// An Android TV isn't asked before a key whether it hears (#760), as Google's own service ended the connection when it
	// was, with the TV on and in standby (2 January 2027). This asks again, in case a newer one answers, and writes that into
	// the log. Whatever it answers, a key has to work after that.
	t.Run("asked whether it hears", func(t *testing.T) {
		e := *e
		e.t = t
		e.openSettings()
		a, err := e.asker()
		must(t, err)
		t.Logf("Google's remote service, while the TV is on: %s", a.hears(5, 3*time.Second))
		if err := a.press(keyHome); err != nil {
			e.command("key", "HOME").ok(t)
		}
		e.wait("HOME after the questions", 20*time.Second, func() bool { app := e.resumed(); return app != "" && app != settings })
	})
	t.Run("off and on", func(t *testing.T) {
		e := *e
		e.t = t
		e.command("off").ok(t)
		e.wait("standby", 30*time.Second, func() bool { w := e.wakefulness(); return w == "Asleep" || w == "Dozing" })
		r := e.command("status")
		if r.code != 0 || !regexp.MustCompile(`(?m)^power: +Standby$`).MatchString(r.out) {
			t.Fatal("status doesn't say Standby")
		}
		if a, err := e.asker(); err != nil { // (for the log only, as above)
			t.Logf("Google's remote service, in standby: %v", err)
		} else {
			t.Logf("Google's remote service, in standby: %s", a.hears(5, 3*time.Second))
		}
		e.command("on").ok(t)
		e.wait("Awake", 30*time.Second, func() bool { return e.wakefulness() == "Awake" })
		e.wait("status Active", 30*time.Second, e.active)
	})
	t.Run("a volume limit", func(t *testing.T) {
		e := *e
		e.t = t
		e.keepsTheLimit()
	})
	t.Run("the key stays the same", func(t *testing.T) {
		e := *e
		e.t = t
		e.staysKnown()
	})
}
