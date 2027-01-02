//go:build linux

package linuxapp

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// What the remote says of its keys, in the list behind "?" and in the words that come up over its
// controls, is what they do.

// person is somebody at the remote: their keys, moves and clicks are Qt's own events in the real window.
type person struct {
	*controls
	device                appState // as it is when nobody did anything
	marks, lines, started int      // the lines to the TV, and the commands, that were looked at
}

// newPerson is the app's copy with somebody at it, not started.
func newPerson(t *testing.T, status string) *person {
	t.Helper()
	s := &person{controls: closedControls(t, status, func(cast string) string { return cast })}
	s.withProbes()
	edit := func(file string, pairs ...string) {
		t.Helper()
		path := filepath.Join(s.app, file)
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		for i := 0; i < len(pairs); i += 2 {
			if strings.Count(text, pairs[i]) != 1 {
				t.Fatalf("not one %q in %s", pairs[i], file)
			}
			text = strings.Replace(text, pairs[i], pairs[i+1], 1)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	edit("Rimokon/Tip.qml", "  delay: 400\n", "  delay: 0\n") // the words come up without the wait
	edit("RemoteWindow.qml", "import QtQuick\n", "import QtQuick\nimport QtTest\n", "      id: scope\n", `      id: scope
      TestEvent { id: testEvent }
      function testKey(cap) {
        let named = { "←": Qt.Key_Left, "↑": Qt.Key_Up, "↓": Qt.Key_Down, "→": Qt.Key_Right, "⏎": Qt.Key_Return, "⌫": Qt.Key_Backspace,
                      "Space": Qt.Key_Space, "Tab": Qt.Key_Tab, "Esc": Qt.Key_Escape }
        if (named[cap] !== undefined) testEvent.keyClick(named[cap], Qt.NoModifier, 0)
        else testEvent.keyClickChar(cap === "−" ? "-" : cap, Qt.NoModifier, 0)
      }
      function testMouse(x, y, click) {
        if (click) testEvent.mouseClick(scope, x, y, Qt.LeftButton, Qt.NoModifier, 0)
        else testEvent.mouseMove(scope, x, y, 0, Qt.NoButton, Qt.NoModifier)
      }
`)
	edit("shell.qml", "    function testLeaveBox(", `    function testHands(): var { return testAll("remote").find(item => item.testMouse !== undefined) }
    function testFront(): string { return String(testHands().Window.active) }
    function testType(keys: string): string { keys.split(" ").forEach(key => testHands().testKey(key)); return "done" }
    function testClick(x: real, y: real): string {
      let hands = testHands()
      hands.testMouse(x, y, true)
      hands.testMouse(0, 0, false)
      return "done"
    }
    function testMove(x: real, y: real): string { testHands().testMouse(x, y, false); return "done" }
    function testMark(name: string): string { remoteLoader.item.pipe.write("mark " + name + "\n"); return "done" }
    // Each control that has words of its own, and the words that come up with the mouse over it
    function testTips(): string {
      let tips = item => Array.from(item.data).filter(thing => thing.delay !== undefined && thing.timeout !== undefined && thing.text)
      let hands = testHands(), controls = testAll("remote").filter(item => tips(item).length > 0)
      let found = controls.map(function(item) {
        let at = item.mapToItem(null, item.width / 2, item.height / 2)
        hands.testMouse(0, 0, false)
        hands.testMouse(at.x, at.y, false)
        let seen = []
        controls.forEach(other => tips(other).forEach(tip => { if (tip.visible) seen.push(tip.text) }))
        return { label: item.iconText !== undefined && item.text || "", words: tips(item)[0].text, seen: seen, x: at.x, y: at.y }
      })
      hands.testMouse(0, 0, false)
      return JSON.stringify(found)
    }
    // The texts of the list behind "?": what's on a key is bold
    function testKeys(): string {
      let list = testAll("remote").find(item => item.needs !== undefined && item.remote !== undefined), texts = []
      let look = function(item) {
        if (!item.visible || item.iconText !== undefined) return
        if (typeof item.text === "string" && item.font !== undefined) texts.push({ text: item.text, bold: item.font.bold, y: item.mapToItem(null, 0, item.height / 2).y })
        Array.from(item.children).forEach(look)
      }
      if (list) look(list)
      return JSON.stringify(texts)
    }
    function testLeaveBox(`)
	return s
}

// pipeSays has the TV's pipe say this when it's ready.
func (s *person) pipeSays(ready string) {
	s.t.Helper()
	const says = `{"ready":true,"pad":"pointer"}`
	beam, err := os.ReadFile(filepath.Join(s.home, "bin/beam"))
	if err != nil || strings.Count(string(beam), says) != 1 {
		s.t.Fatalf("the fixture's pipe is another (%v)", err)
	}
	s.write("bin/beam", strings.Replace(string(beam), says, ready, 1), 0755)
}

// opens starts the remote, and waits until it can be used.
func (s *person) opens(env ...string) {
	s.t.Helper()
	// Words come up over a box to type in as on a desktop, which the platform without a screen leaves out
	s.start("remote", append(env, "QT_QUICK_CONTROLS_HOVER_ENABLED=1")...)
	s.device = s.waitFor("the remote", func(state appState) bool { return state.Connected || state.Speaker != "" })
	s.until("the remote has the keyboard", func() bool { out, err := s.ipc("testFront"); return err == nil && out == "true" })
	s.lines, s.started = len(s.sent()), len(s.ran())
}

func (s *person) done(args ...string) {
	s.t.Helper()
	if out, err := s.ipc(args...); err != nil || out != "done" {
		s.t.Fatalf("%q: %q (%v)\n%s", args, out, err, s.log())
	}
}

func (s *person) types(keys string) { s.t.Helper(); s.done("testType", keys) }

// closes sees that this closes the remote, and the app with it.
func (s *person) closes(args ...string) {
	s.t.Helper()
	_, _ = s.ipc(args...) // the window goes before it can answer
	s.waitExit()
}

func (s *person) clicks(c control) {
	s.t.Helper()
	s.done("testClick", fmt.Sprint(c.X), fmt.Sprint(c.Y))
}

// asksItself is what the app runs without being told to.
var asksItself = regexp.MustCompile(`^(status|apps|log|library list|tv pipe|cast (watch|videos|thumbs))\b`)

// ran is every command so far that somebody asked for, without the program and the device.
func (s *person) ran() []string {
	var all []string
	for _, line := range strings.Split(s.calls(), "\n") {
		words := strings.Fields(line)
		if len(words) > 0 && words[0] == "beam" {
			words = words[1:]
		}
		if len(words) > 1 && (words[0] == "-t" || words[0] == "-s") {
			words = words[2:]
		}
		if text := strings.Join(words, " "); text != "" && words[0] != "pipe<" && !asksItself.MatchString(text) {
			all = append(all, text)
		}
	}
	return all
}

// sent is every line that the TV was sent so far.
func (s *person) sent() []string {
	b, _ := os.ReadFile(filepath.Join(s.home, "keys-living_room"))
	lines := strings.Split(string(b), "\n")
	return lines[:len(lines)-1]
}

// told is what the TV was sent since the last look.
func (s *person) told() string {
	s.t.Helper()
	if s.device.Speaker != "" {
		s.nothingForATV()
		return ""
	}
	s.marks++
	mark := fmt.Sprint("mark ", s.marks)
	s.done("testMark", fmt.Sprint(s.marks))
	at := -1
	s.until(mark, func() bool { at = slices.Index(s.sent(), mark); return at >= 0 })
	got := s.sent()[min(s.lines, at):at]
	s.lines = at + 1
	return strings.Join(got, ", ")
}

// control is something to click: the words on it, those that come up over it, and its place.
type control struct {
	Label, Words string
	Seen         []string
	X, Y         float64
}

// worded is every control that has words, also one under the list of keys.
func (s *person) worded() []control {
	s.t.Helper()
	var all []control
	out, err := s.ipc("testTips")
	if err != nil || json.Unmarshal([]byte(out), &all) != nil || len(all) == 0 {
		s.t.Fatalf("the words over the controls: %q (%v)\n%s", out, err, s.log())
	}
	return all
}

// tips is every control that has words, which come up with the mouse over it, and no others with them.
func (s *person) tips() []control {
	s.t.Helper()
	all := s.worded()
	for _, c := range all {
		if !slices.Equal(c.Seen, []string{c.Words}) {
			s.t.Errorf("over the control of %q these words come up: %q", c.Words, c.Seen)
		}
	}
	return all
}

// namedKeys is where words name a key: "Mute the TV (m)", or "Tab switches".
var namedKeys = regexp.MustCompile(`(?m)\(([^()]+)\)\x{2069}?$|\b(Tab)\b`)

// keys is what the words name, as it's written on the keys.
func (c control) keys() []string {
	var keys []string
	for _, m := range namedKeys.FindAllStringSubmatch(c.Words, -1) {
		keys = append(keys, strings.Fields(m[1]+m[2])...)
	}
	for i, key := range keys {
		if on, ok := map[string]string{"Enter": "⏎", "Backspace": "⌫", "space": "Space", "مسافة": "Space"}[key]; ok {
			keys[i] = on
		}
	}
	return keys
}

// naming is those of the controls whose words name this key.
func naming(key string, all []control) []control {
	return slices.DeleteFunc(slices.Clone(all), func(c control) bool { return !slices.Contains(c.keys(), key) })
}

// list is the list of keys, when it's shown: what each does, by what's on it.
func (s *person) list() map[string]string {
	s.t.Helper()
	var texts []struct {
		Text string
		Bold bool
		Y    float64
	}
	out, err := s.ipc("testKeys")
	if err != nil || json.Unmarshal([]byte(out), &texts) != nil {
		s.t.Fatalf("the list of keys: %q (%v)\n%s", out, err, s.log())
	}
	list := map[string]string{}
	for _, key := range texts {
		for _, words := range texts {
			if key.Bold && !words.Bold && math.Abs(key.Y-words.Y) < 3 {
				for _, on := range strings.Fields(key.Text) {
					list[on] = words.Text
				}
			}
		}
	}
	return list
}

// deed is what a key or a click does, seen from outside: what the TV is sent, what is run (a pattern), or
// what the window shows then. back are the keys that undo it.
type deed struct {
	sends, runs string
	shows       func(looked) bool
	back        string
}

// key is one of the remote's keys.
type key struct {
	on, says string // what's on it, and the id of its words in the list
	deed
	label   string // the id of the words on its control, when two name it
	click   *deed  // what a click on its control does, when that's something else
	unnamed bool   // no control's words name it
}

// does sees that it did this and nothing else.
func (s *person) does(what string, want deed) {
	s.t.Helper()
	if want.shows != nil {
		s.sees("remote", "what "+what+" is for", want.shows)
	}
	if want.runs != "" {
		s.until(what+" runs "+want.runs, func() bool { return len(s.ran()) > s.started })
	}
	ran := s.ran()[s.started:]
	s.started += len(ran)
	if got := strings.Join(ran, ", "); !regexp.MustCompile("^(?:" + want.runs + ")$").MatchString(got) {
		s.t.Errorf("%s ran %q, want %q", what, got, want.runs)
	}
	if got := s.told(); got != want.sends {
		s.t.Errorf("%s sent the TV %q, want %q", what, got, want.sends)
	}
	if want.back != "" {
		s.types(want.back)
		if got := s.told(); got != "" {
			s.t.Errorf("%s, and back again, sent the TV %q", what, got)
		}
	}
	if want.runs != "" { // the next one finds the device as it is
		s.until("the device as it was", func() bool {
			s.call("testAsk")
			state := s.waitFor("the end of it", func(state appState) bool { return !state.PendingActions })
			return state.Muted == s.device.Muted && state.Volume == s.device.Volume
		})
	}
}

func TestTheRemotesKeysDoWhatItSaysOfThem(t *testing.T) {
	t.Parallel()
	en := appWords(t, "en")
	word := func(id string) string { return en[id].(string) }
	boxed := func(l looked) bool { return l.Typing }
	pad := func(l looked) bool { return l.text(word("remote.pad.onShort")) }
	speed := func(x string) func(looked) bool { return func(l looked) bool { return l.text(x + "×") } }
	casts := func(l looked) bool { return slices.Contains(l.Buttons, word("remote.cast.caster")) && len(l.Keys) == 0 }
	remote := func(l looked) bool { return !slices.Contains(l.Buttons, word("remote.cast.caster")) && len(l.Keys) > 0 }
	onPad, onLevel := &deed{sends: "click"}, &deed{runs: `vol [45]\d`}
	audio := []key{
		{on: "+", says: "remote.help.volume", deed: deed{runs: "vol 17"}, click: onLevel},
		{on: "−", says: "remote.help.volume", deed: deed{runs: "vol 7"}, click: onLevel},
		{on: "m", says: "remote.help.mute", deed: deed{runs: "mute"}},
	}
	power := key{on: "p", says: "remote.help.power", deed: deed{runs: "tv off"}}
	keys := []key{
		{on: "←", says: "remote.help.arrows", deed: deed{sends: "key LEFT"}},
		{on: "↑", says: "remote.help.arrows", deed: deed{sends: "key UP"}},
		{on: "↓", says: "remote.help.arrows", deed: deed{sends: "key DOWN"}},
		{on: "→", says: "remote.help.arrows", deed: deed{sends: "key RIGHT"}},
		{on: "⏎", says: "remote.help.ok", deed: deed{sends: "key ENTER"}},
		{on: "⌫", says: "remote.help.back", deed: deed{sends: "key BACK"}},
		{on: "h", says: "remote.help.home", deed: deed{sends: "key HOME"}},
		{on: "Space", says: "remote.help.playPause", deed: deed{sends: "key PLAY"}, click: &deed{sends: "key PAUSE"}}, // one after the other
	}
	for _, page := range []struct {
		name, status, ready string // what `status` and the TV's pipe say
		env, there          string // what it's started with, and the keys that go to the page
		title               string
		keys                []key
		nothing             string // the keys that do nothing here, and aren't in the list
	}{
		{name: "a TV", status: fakeStatus, title: "remote.help.title", keys: slices.Concat(keys, []key{
			{on: "i", says: "remote.key.info", deed: deed{sends: "key INFO"}, unnamed: true},
			{on: "/", says: "remote.help.type", deed: deed{shows: boxed, back: "Esc"}},
			{on: "t", says: "remote.help.type", deed: deed{shows: boxed, back: "Esc"}},
			{on: "c", says: "remote.help.touchpad", deed: deed{shows: pad, back: "c"}, click: onPad},
			{on: "[", says: "remote.help.speed", deed: deed{shows: speed("0.6"), back: "]"}, click: onPad},
			{on: "]", says: "remote.help.speed", deed: deed{shows: speed("1.5"), back: "["}, click: onPad},
			{on: "Tab", says: "remote.help.toCast", deed: deed{shows: casts, back: "Tab"}, label: "remote.tab.cast"},
		}, audio, []key{power})},
		{name: "casting", status: fakeStatus, there: "Tab", title: "remote.help.titleCast", keys: slices.Concat([]key{
			{on: "/", says: "remote.help.search", deed: deed{shows: boxed, back: "Esc"}},
			{on: "t", says: "remote.help.search", deed: deed{shows: boxed, back: "Esc"}},
			{on: "Tab", says: "remote.help.toRemote", deed: deed{shows: remote, back: "Tab"}, label: "remote.tab.remote"},
			{on: "⏎", says: "remote.help.castFirst", unnamed: true}, // from the box
		}, audio, []key{power}), nothing: "← ↑ ↓ → ⌫ h i c [ ]"},
		{name: "a TV over its cable", ready: `{"ready":true,"info":false}`, title: "remote.help.title",
			status: strings.Replace(fakeStatus, `"backend":"lg","reachable":true,"on":true,"volume":12,`, `"backend":"cec","reachable":true,"on":true,"can_cast":false,"can_type":false,"can_level":false,"can_youtube":false,`, 1),
			keys: slices.Concat(keys, []key{
				{on: "+", says: "remote.help.volume", deed: deed{runs: "vol up"}, unnamed: true},
				{on: "−", says: "remote.help.volume", deed: deed{runs: "vol down"}, unnamed: true},
				{on: "m", says: "remote.help.mute", deed: deed{runs: "mute"}},
			}, []key{power}), nothing: "i / t c [ ] Tab"},
		{name: "a speaker", status: speakerStatus("kitchen", "PLAYING", false, "kitchen"), env: "BEAM_TV=", title: "remote.help.title", keys: []key{
			{on: "Space", says: "remote.help.playPause", deed: deed{runs: `\w+ pause`}, unnamed: true},
			{on: "+", says: "remote.help.volume", deed: deed{runs: "vol 30"}, click: onLevel},
			{on: "−", says: "remote.help.volume", deed: deed{runs: "vol 20"}, click: onLevel},
			{on: "m", says: "remote.help.mute", deed: deed{runs: "mute"}},
		}, nothing: "← ↑ ↓ → ⏎ ⌫ h i / t c [ ] Tab p"},
	} {
		t.Run(page.name, func(t *testing.T) {
			t.Parallel()
			s := newPerson(t, page.status)
			if page.ready != "" {
				s.pipeSays(page.ready)
			}
			opens := func(env ...string) {
				t.Helper()
				s.opens(append(env, page.env)...)
				if page.there != "" {
					s.types(page.there)
				}
			}
			opens()
			tips := s.tips()

			// What a control says of a key is what a click on it does
			for _, k := range page.keys {
				on := naming(k.on, tips)
				if k.label != "" {
					on = slices.DeleteFunc(on, func(c control) bool { return c.Label != word(k.label) })
				}
				if k.unnamed && len(on) != 0 || !k.unnamed && len(on) != 1 {
					t.Errorf("%d controls name the key %s: %v", len(on), k.on, on)
					continue
				}
				want := k.deed
				if k.click != nil {
					want = *k.click
				}
				for _, c := range on {
					s.clicks(c)
					s.does(fmt.Sprintf("a click on %q", c.Words), want)
				}
			}
			for _, c := range tips {
				for _, on := range c.keys() {
					if on != "?" && on != "Esc" && !slices.ContainsFunc(page.keys, func(k key) bool { return k.on == on }) {
						t.Errorf("%q names a key that isn't in the list: %s", c.Words, on)
					}
				}
			}

			// What the list says of a key is what it does. One control opens the list, as ? does
			list := func(words map[string]any) map[string]string {
				list := map[string]string{"Esc": words["remote.help.close"].(string)}
				for _, k := range page.keys {
					list[k.on] = words[k.says].(string)
				}
				return list
			}
			if on := naming("?", tips); len(on) != 1 {
				t.Errorf("%d controls name the key ?: %v", len(on), on)
			} else {
				s.clicks(on[0])
				s.does(fmt.Sprintf("a click on %q", on[0].Words), deed{shows: func(l looked) bool { return l.text(word(page.title)) }, back: "Esc"})
			}
			for _, k := range page.keys {
				s.types("?")
				if got, want := s.list(), list(en); !maps.Equal(got, want) {
					t.Fatalf("the list has %v, want %v", got, want)
				}
				s.types(k.on)
				if len(s.list()) != 0 {
					if page.name != "a speaker" || k.on != "Space" { // which plays or pauses behind it
						t.Errorf("%s leaves the list of keys open", k.on)
					}
					s.types("?")
				}
				s.does(k.on, k.deed)
			}
			for _, on := range strings.Fields(page.nothing) {
				before, _ := s.ipc("testLook", "remote")
				s.types(on)
				s.does(on, deed{})
				if after, _ := s.ipc("testLook", "remote"); after != before {
					t.Errorf("%s isn't in the list, and changes the window from %s to %s", on, before, after)
				}
			}

			// Esc closes the list, then the window, as the controls do that name it: the list has one of its own
			s.types("? Esc")
			if len(s.list()) != 0 {
				t.Error("Esc leaves the list of keys open")
			}
			s.types("?")
			if on := naming("Esc", s.worded()); len(on) != 2 {
				t.Errorf("with the list open %d controls name the key Esc: %v", len(on), on)
			} else if s.clicks(on[1]); len(s.list()) != 0 {
				t.Errorf("a click on %q leaves the list of keys open", on[1].Words)
			}
			s.closes("testType", "Esc")
			opens()
			if on := naming("Esc", tips); len(on) != 1 {
				t.Fatalf("%d controls name the key Esc: %v", len(on), on)
			} else {
				s.closes("testClick", fmt.Sprint(on[0].X), fmt.Sprint(on[0].Y))
			}

			// In Arabic the same controls name the same keys
			opens("LANGUAGE=ar")
			for i, c := range s.tips() {
				if i >= len(tips) || !slices.Equal(c.keys(), tips[i].keys()) {
					t.Errorf("in Arabic %q names the keys %q", c.Words, c.keys())
				}
			}
			s.types("?")
			if got, want := s.list(), list(appWords(t, "ar")); !maps.Equal(got, want) {
				t.Errorf("in Arabic the list has %v, want %v", got, want)
			}
			s.quit()
		})
	}
}

// What is said of the power and of the sound goes by how the device is, and so does what the key does.
func TestTheRemotesKeysGoByHowTheTVIs(t *testing.T) {
	t.Parallel()
	en := appWords(t, "en")
	for _, c := range []struct {
		name, status, pipe string
		env, key, words    string
		deed
	}{
		{"off", fakeStatus, `{"power":"Suspend"}`, "", "p", "remote.powerOn", deed{runs: "tv on", sends: "wake"}},
		{"muted", strings.Replace(fakeStatus, `"volume":12`, `"volume":12,"muted":true`, 1), "", "", "m", "remote.tvUnmute", deed{runs: "unmute"}},
		{"a muted speaker", strings.Replace(speakerStatus("kitchen", "", false, "kitchen"), `"muted":false`, `"muted":true`, 1), "", "BEAM_TV=", "m", "remote.speakerUnmute", deed{runs: "unmute"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := newPerson(t, c.status)
			s.opens(c.env)
			if c.pipe != "" {
				s.says("tv", c.pipe)
			}
			words := strings.Replace(en[c.words].(string), "%1", "Sonos", 1)
			var on control
			s.until(words, func() bool {
				tips := s.tips()
				at := slices.IndexFunc(tips, func(c control) bool { return c.Words == words })
				on = tips[max(at, 0)]
				return at >= 0
			})
			if !slices.Equal(on.keys(), []string{c.key}) {
				t.Errorf("%q names the keys %q, want %s", words, on.keys(), c.key)
			}
			s.clicks(on)
			s.does("a click on it", c.deed)
			s.types(c.key)
			s.does(c.key, c.deed)
			s.quit()
		})
	}
}

// The list of keys comes up over everything, also over what's being typed: the keys are the remote's again.
func TestTheListOfKeysEndsTheTyping(t *testing.T) {
	t.Parallel()
	s := newPerson(t, fakeStatus)
	s.pipeSays(`{"ready":true,"pad":"pointer","grid":"Prime Video"}`) // its search, whose letters the remote walks
	s.opens()
	tips := s.tips()
	s.types("/ a b")
	s.does("typing", deed{sends: "text a, text b", shows: func(l looked) bool { return l.Typing }})
	s.clicks(naming("?", tips)[0])
	if len(s.list()) == 0 {
		t.Error("no list of keys over what's typed")
	}
	s.does("the list of keys", deed{shows: func(l looked) bool { return !l.Typing }})
	s.types("h")
	s.does("h, after that", deed{sends: "key HOME"})

	// Reaching for the touchpad ends it too, and Backspace still takes back a letter
	s.types("/ c")
	pad := naming("c", tips)[0]
	s.done("testMove", fmt.Sprint(pad.X), fmt.Sprint(pad.Y))
	s.types("⌫")
	s.does("a letter taken back", deed{sends: "text c, del 1", shows: func(l looked) bool { return !l.Typing }})
	s.clicks(naming("?", tips)[0])
	s.types("⌫")
	s.does("Backspace after the list of keys", deed{sends: "key BACK"})

	// Esc ends one thing at a time
	on := func(l looked) bool { return l.text(appWords(t, "en")["remote.pad.onShort"].(string)) }
	s.types("c")
	s.does("c", deed{shows: on})
	s.types("Esc")
	s.does("Esc", deed{shows: func(l looked) bool { return !on(l) }})
	s.closes("testType", "Esc")
}
