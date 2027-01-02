//go:build linux || darwin

package firetv

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"net"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
	"github.com/eyadsibai/rimokon/core/internal/sim/simtest"
	"github.com/eyadsibai/rimokon/core/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

func newTV(t *testing.T, tv map[string]any) *Sim {
	t.Helper()
	s, err := Start(Options{Port: FreePort, DIALPort: FreePort, SSDPPort: FreePort, Gate: simkit.NewGate(), TV: tv})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func (s *Sim) test(t *testing.T, changes map[string]any) {
	t.Helper()
	if err := s.Set(changes); err != nil {
		t.Fatal(err)
	}
}

// line runs a line, as a service without a terminal of its own gives it.
func (s *Sim) line(line string) reply {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.script(line)
}

func TestTheShellsLanguage(t *testing.T) {
	s := newTV(t, nil)
	for line, want := range map[string]reply{
		`echo a  b`:                      {out: "a b\n"},
		`echo 'a  b' "c'd" e'f'g`:        {out: "a  b c'd efg\n"},
		`echo a; echo b`:                 {out: "a\nb\n"},
		"echo a\necho b":                 {out: "a\nb\n"},
		`echo a && echo b || echo c`:     {out: "a\nb\n"},
		`nothing || echo b`:              {out: "b\n", err: "/system/bin/sh: nothing: not found\n"},
		`nothing && echo b`:              {err: "/system/bin/sh: nothing: not found\n", code: 127},
		`nothing && echo b || echo c`:    {out: "c\n", err: "/system/bin/sh: nothing: not found\n"},
		`nothing 2>/dev/null; echo $?`:   {out: "127\n"},
		`nothing >/dev/null 2>&1`:        {code: 127},
		`nothing 2>&1 | grep -c x`:       {err: "grep: bad arguments\n", code: 2},
		`echo a; exit 3; echo b`:         {out: "a\n", code: 3, exit: true},
		`nothing </dev/null; exit $?`:    {err: "/system/bin/sh: nothing: not found\n", code: 127, exit: true},
		`echo a | grep a`:                {out: "a\n"},
		`echo a | grep b`:                {code: 1},
		`echo ab | grep -o a`:            {out: "a\n"},
		`echo Ab | grep -i -q a`:         {},
		`echo a.b | grep -F a.b`:         {out: "a.b\n"},
		`echo axb | grep -F a.b`:         {code: 1},
		`echo ab | grep -E 'x|b$'`:       {out: "ab\n"},
		`echo ab | grep 'x|b'`:           {err: "grep: bad arguments\n", code: 2}, // without -E, | is a letter
		`echo ab | grep -v b`:            {code: 1},
		`echo "$?"`:                      {out: "0\n"},
		"echo $(id)":                     {err: "/system/bin/sh: syntax error: " + errSyntax.Error() + "\n", code: 1},
		"echo `id`":                      {err: "/system/bin/sh: syntax error: " + errSyntax.Error() + "\n", code: 1},
		`echo "$HOME"`:                   {err: "/system/bin/sh: syntax error: " + errSyntax.Error() + "\n", code: 1},
		`echo 'not closed`:               {err: "/system/bin/sh: syntax error: " + errSyntax.Error() + "\n", code: 1},
		`echo a > /sdcard/file`:          {err: "/system/bin/sh: syntax error: " + errSyntax.Error() + "\n", code: 1},
		`cat /proc/uptime | grep -q ' '`: {},
	} {
		got := s.line(line)
		got.said = "" // see TestErrorsComeInTheirPlace
		if got != want {
			t.Errorf("%q: %+v, want %+v", line, got, want)
		}
	}
	if u := s.State().Unknown; !slices.Contains(u, "nothing") || !slices.Contains(u, "echo `id`") || slices.Contains(u, "echo a") {
		t.Errorf("unknown: %q", u)
	}
}

// A service without frames has one stream, where a line's output and its errors come as they were written.
func TestErrorsComeInTheirPlace(t *testing.T) {
	s := newTV(t, nil)
	for line, want := range map[string]string{
		`echo a; nothing; echo b`:     "a\n/system/bin/sh: nothing: not found\nb\n",
		`nothing && echo a || echo b`: "/system/bin/sh: nothing: not found\nb\n",
		"echo `id`":                   "/system/bin/sh: syntax error: " + errSyntax.Error() + "\n",
	} {
		if got := s.line(line).said; got != want {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
}

// What a service's bytes are: in frames with the status, as they were written, and through a terminal.
func TestWhatEachServiceAnswers(t *testing.T) {
	s := newTV(t, nil)
	const line = "echo a; nothing; exit 3"
	for name, c := range map[string]struct {
		fireOS int
		how    service
		want   string
	}{
		"in frames":           {7, service{v2: true, raw: true}, "\x01\x02\x00\x00\x00a\n\x02\x23\x00\x00\x00/system/bin/sh: nothing: not found\n\x03\x01\x00\x00\x00\x03"},
		"the older shell":     {7, service{}, "a\n/system/bin/sh: nothing: not found\n"},
		"Android 5's shell":   {5, service{}, "a\r\n/system/bin/sh: nothing: not found\r\n"},
		"and its exec, as is": {5, service{raw: true}, "a\n/system/bin/sh: nothing: not found\n"},
	} {
		s.test(t, map[string]any{"fire_os": c.fireOS})
		if got, then := s.run(line, c.how); string(got) != c.want || then != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
	s.test(t, map[string]any{"breaks": "half"})
	if got, then := s.run("echo abcd", service{raw: true}); string(got) != "ab" || then != "half" {
		t.Errorf("broken off: %q, then %q", got, then)
	}
	if got, then := s.run("echo abcd", service{raw: true}); string(got) != "abcd\n" || then != "" {
		t.Errorf("and the next: %q, then %q", got, then)
	}
}

func TestPowerKeys(t *testing.T) {
	s := newTV(t, nil)
	press := func(keys string, want string) {
		t.Helper()
		if r := s.line("input keyevent " + keys); r != (reply{}) {
			t.Errorf("%s: %+v", keys, r)
		}
		if got := s.State().Power; got != want {
			t.Errorf("after %s: %s, want %s", keys, got, want)
		}
		if got := s.line("dumpsys power | grep mWakefulness=").out; got != "  mWakefulness="+want+"\n" {
			t.Errorf("after %s it says %q", keys, got)
		}
	}
	press("224", "Awake")
	press("KEYCODE_SLEEP", "Asleep")
	press("223", "Asleep")
	press("3 24 23", "Asleep") // a TV that sleeps hears only what wakes it
	if st := s.State(); st.OtherLoud != 20 {
		t.Errorf("the volume of a sleeping stick's TV is %d", st.OtherLoud)
	}
	press("26", "Awake")
	press("26", "Asleep")
	press("224", "Awake")
	s.test(t, map[string]any{"power": "Dreaming", "app": "com.netflix.ninja", "other_on": false})
	press("3", "Awake") // a screensaver takes it
	if st := s.State(); st.App != "com.netflix.ninja" || st.OtherOn {
		t.Errorf("HOME did more than end the screensaver: %s, %t", st.App, st.OtherOn)
	}
	press("3", "Awake")
	if st := s.State(); st.App != launcher || !st.OtherOn {
		t.Errorf("HOME: %s, the other TV on: %t", st.App, st.OtherOn)
	}
	for _, bad := range []string{"", " NOSUCHKEY", " 0", " 9999"} {
		if r := s.line("input keyevent" + bad); r.err == "" {
			t.Errorf("input keyevent%s: %+v", bad, r)
		}
	}
}

func TestVolumeOfASetAndAStick(t *testing.T) {
	s := newTV(t, map[string]any{"kind": "set"})
	s.line("input keyevent 24 24 25 164")
	if st := s.State(); st.Volume != 11 || !st.Muted || st.OtherLoud != 20 {
		t.Errorf("a set: %d, muted %t, the other's %d", st.Volume, st.Muted, st.OtherLoud)
	}
	s.test(t, map[string]any{"kind": "stick"})
	s.line("input keyevent 24 24 25")
	if st := s.State(); st.Volume != 11 || st.OtherLoud != 21 {
		t.Errorf("a stick: %d, the other's %d", st.Volume, st.OtherLoud)
	}
}

// By Android version: what the sound dump has, and which command sets the level, or says that it does.
func TestSoundByVersion(t *testing.T) {
	const ask = `dumpsys audio | grep -A 9 STREAM_MUSIC`
	s := newTV(t, nil)
	if r := s.line(ask); r.code == 0 {
		t.Error("grep -A isn't in every version, and worked")
	}
	lines := func() string {
		_, rest, _ := strings.Cut(s.line("dumpsys audio").out, "- STREAM_MUSIC:\n")
		own, _, _ := strings.Cut(rest, "- STREAM_ALARM")
		return own
	}
	for _, c := range []struct {
		fireOS     int
		kind, want string
		set        string // the command that sets the level ("": none does)
	}{
		{5, "set", "   Mute count: 0\n   Max: 15\n   Current: 2 (speaker): 10, 400 (hdmi): 3, 40000000 (default): 5\n", ""},
		{6, "set", "   Muted: false\n   Min: 0\n   Max: 15\n   Current: 2 (speaker): 10, 400 (hdmi): 3, 40000000 (default): 5\n   Devices: speaker\n", ""},
		{7, "stick", "   Muted: false\n   Min: 0\n   Max: 15\n   Current: 400 (hdmi): 15, 2 (speaker): 3, 40000000 (default): 5\n   Devices: hdmi\n", "media volume"},
		{8, "set", "   Muted: false\n   Muted Internally: false\n   Min: 0\n   Max: 15\n   streamVolume:10\n   Current: 2 (speaker): 10, 400 (hdmi): 3, 40000000 (default): 5\n   Devices: speaker\n", "cmd media_session volume"},
		{14, "set", "   Muted: false\n   Muted Internally: false\n   Min: 0\n   Max: 15\n   streamVolume:10\n   Current: 2 (speaker): 10, 400 (hdmi): 3, 40000000 (default): 5\n   Devices: speaker(2)\n", "cmd media_session volume"},
		{14, "stick", "   Muted: false\n   Muted Internally: false\n   Min: 0\n   Max: 15\n   streamVolume:15\n   Current: 400 (hdmi): 15, 2 (speaker): 3, 40000000 (default): 5\n   Devices: hdmi(400)\n", "cmd media_session volume"},
	} {
		s.test(t, map[string]any{"fire_os": c.fireOS, "kind": c.kind, "volume": 10})
		if got := lines(); got != c.want {
			t.Errorf("Fire OS %d: %q", c.fireOS, got)
		}
		for _, set := range []string{"media volume", "cmd media_session volume"} {
			r := s.line(set + " --show --stream 3 --set 4")
			want := 10
			if set == c.set && c.kind == "set" && c.fireOS < 14 { // Android 14 says that it will, and doesn't
				want = 4
			}
			if got := s.State().Volume; got != want || (set == c.set) != strings.Contains(r.out, "will set volume to index=4") {
				t.Errorf("Fire OS %d: %s: %d, %+v", c.fireOS, set, got, r)
			}
			s.test(t, map[string]any{"volume": 10})
		}
	}
	if r := s.line("cmd media_session volume --stream 3 --set 99"); r.code == 0 || !strings.Contains(r.err, "should be in [0..15]") {
		t.Errorf("too loud: %+v", r)
	}
}

func TestAppOnScreenByVersion(t *testing.T) {
	s := newTV(t, map[string]any{"app": "com.netflix.ninja"})
	for fireOS, want := range map[int]string{
		5:  "    mResumedActivity: ActivityRecord{1f2e3d4 u0 com.netflix.ninja/.MainActivity t2720}\n",
		7:  "    mResumedActivity: ActivityRecord{1f2e3d4 u0 com.netflix.ninja/.MainActivity t2720}\n",
		8:  "  ResumedActivity: ActivityRecord{1f2e3d4 u0 com.netflix.ninja/.MainActivity t2720}\n",
		14: "  ResumedActivity: ActivityRecord{1f2e3d4 u0 com.netflix.ninja/.MainActivity t2720}\n",
	} {
		s.test(t, map[string]any{"fire_os": fireOS, "power": "Awake"})
		if got := s.line("dumpsys activity activities | grep ResumedActivity").out; got != want {
			t.Errorf("Fire OS %d: %q", fireOS, got)
		}
		s.test(t, map[string]any{"power": "Asleep"})
		if r := s.line("dumpsys activity activities | grep ResumedActivity"); r.code != 1 {
			t.Errorf("Fire OS %d, asleep: %+v", fireOS, r)
		}
	}
}

func TestOpeningAndClosingApps(t *testing.T) {
	s := newTV(t, nil)
	open := func(pkg, category string) reply {
		return s.line("monkey -p " + pkg + " -c android.intent.category." + category + " --pct-syskeys 0 1")
	}
	if r := open("com.netflix.ninja", "LAUNCHER"); r.code != 0 || s.State().App != "com.netflix.ninja" {
		t.Errorf("Netflix: %+v", r)
	}
	for _, c := range [][2]string{{"com.disney.disneyplus", "LAUNCHER"}, {"org.example.sideloaded", "LEANBACK_LAUNCHER"}, {"org.example.gone", "LAUNCHER"}} {
		if r := open(c[0], c[1]); r.out != "** No activities found to run, monkey aborted.\n" || s.State().App != "com.netflix.ninja" {
			t.Errorf("%v: %+v", c, r)
		}
	}
	if r := s.line("monkey -p com.netflix.ninja -c android.intent.category.LAUNCHER 1"); !strings.Contains(r.err, "SYS_KEYS has no physical keys") {
		t.Errorf("without --pct-syskeys: %+v", r)
	}
	s.line("am force-stop com.netflix.ninja")
	if got := s.State().App; got != launcher {
		t.Errorf("closed, and %s is on screen", got)
	}
	const link = "https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=10s"
	view := "am start -a android.intent.action.VIEW -d '" + link + "' -p "
	if r := s.line(view + YouTube); r.code != 0 || r.err != "" || s.State().VideoURL != link || s.State().App != YouTube {
		t.Errorf("a link: %+v", r)
	}
	if r := s.line(view + "com.example.other"); !strings.Contains(r.err, "Error: Activity not started") {
		t.Errorf("a link in an app that isn't there: %+v", r)
	}
	if got := s.State().Launches; !slices.Equal(got, []string{"com.netflix.ninja", YouTube}) {
		t.Errorf("launches: %v", got)
	}
	const query = "cmd package query-activities --components -a android.intent.action.MAIN -c "
	if got := s.line(query + leanback).out; got != YouTube+"/dev.cobalt.app.MainActivity\ncom.netflix.ninja/.MainActivity\ncom.disney.disneyplus/com.bamtechmedia.dominguez.main.MainActivity\n" {
		t.Errorf("the launcher's: %q", got)
	}
	if got := s.line(query + leanback + " -p org.example.sideloaded").out; got != "No activities found\n" {
		t.Errorf("of one app: %q", got)
	}
	s.test(t, map[string]any{"fire_os": 5})
	if r := s.line(query + leanback); r.code != 127 {
		t.Errorf("Android 5 has cmd: %+v", r)
	}
	if got := s.line("pm list packages -3").out; strings.Contains(got, "firebat") || !strings.Contains(got, "package:com.netflix.ninja\n") {
		t.Errorf("the packages that didn't come with it: %q", got)
	}
}

func TestTypingAndDeleting(t *testing.T) {
	s := newTV(t, nil)
	s.line(`input text 'hello%sworld'"'"'s;$(no)'`)
	s.line("input keyevent 67 67")
	if got := s.State().Text; got != "hello world's;$(n" {
		t.Errorf("typed %q", got)
	}
	if r := s.line("input text 'é'"); r.code == 0 || s.State().Text != "hello world's;$(n" {
		t.Errorf("past ASCII: %+v", r)
	}
}

func TestWhatPlaysByVersion(t *testing.T) {
	s := newTV(t, map[string]any{"app": "com.netflix.ninja"})
	film := map[string]any{"package": "com.netflix.ninja", "title": "A Film", "subtitle": "Part 2", "state": 2, "position": 65.5, "jump": 10}
	for fireOS, want := range map[int][2]string{
		5:  {"  simulated player com.netflix.ninja/simulated player\n", "state=2"},
		6:  {"    simulated player com.netflix.ninja/simulated player (uid=10050)\n", "state=2"},
		7:  {"    simulated player com.netflix.ninja/simulated player (userId=0)\n", "state=2"},
		14: {"    simulated player com.netflix.ninja/simulated player (userId=0)\n", "state=PAUSED(2)"},
	} {
		s.test(t, map[string]any{"fire_os": fireOS, "playing": film})
		got := s.line("dumpsys media_session").out
		for _, part := range []string{want[0], "PlaybackState {" + want[1] + ", position=65500,", "description=A Film, Part 2, null\n", "active=true\n"} {
			if !strings.Contains(got, part) {
				t.Errorf("Fire OS %d has no %q in %q", fireOS, part, got)
			}
		}
	}
	s.line("input keyevent 90 90 89")
	if got := s.State().Playing.Position; got != 75.5 {
		t.Errorf("after two forward and one back it's at %v", got)
	}
	s.line("input keyevent 126")
	if p := s.State().Playing; p.State != 3 || p.Position < 75.5 {
		t.Errorf("after play: %+v", p)
	}
	s.line("input keyevent 3")
	if s.State().Playing != nil {
		t.Error("it plays on behind the home screen")
	}
}

// An OK on the screen counts though the computer has left: the key is saved, and lets it in next time.
func TestAnAnswerAfterTheComputerLeft(t *testing.T) {
	for prompt, saved := range map[string]int{Allowed: 1, AllowedMute: 1, AllowedOnce: 0, HungUp: 0} {
		s := newTV(t, nil)
		c, err := net.Dial("tcp4", s.Addr())
		if err != nil {
			t.Fatal(err)
		}
		if err := writePacket(c, packet{"CNXN", legacyVersion, maxPayload, []byte("host::\x00")}, true); err != nil {
			t.Fatal(err)
		}
		if p, err := readPacket(c, maxPayload, true); err != nil || p.verb != "AUTH" {
			t.Fatalf("%s, %v", p.verb, err)
		}
		if err := writePacket(c, packet{"AUTH", authPublicKey, 0, testKey()}, true); err != nil {
			t.Fatal(err)
		}
		until(t, func() bool { return s.State().Prompts == 1 })
		c.Close()
		until(t, func() bool { return s.State().Open == 0 })
		s.test(t, map[string]any{"prompt": prompt})
		if st := s.State(); st.Paired != saved || st.Authenticated != 0 {
			t.Errorf("%s: %d keys saved, %d let in", prompt, st.Paired, st.Authenticated)
		}
	}
}

func until(t *testing.T, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it didn't come to that")
		}
	}
}

// testKey is a real key's public half, as adb writes it, for tests that never sign with it.
func testKey() []byte { return publicKeyOf(simulatedKey()) }

func TestSetRefusesAllOrNothing(t *testing.T) {
	s := newTV(t, nil)
	before := s.State()
	for _, bad := range []map[string]any{
		{"fire_os": 9}, {"kind": "box"}, {"power": "on"}, {"prompt": "yes"}, {"breaks": "all"}, {"volume": 16}, {"volume": -1},
		{"hold": "all"}, {"nosuch": 1}, {"text": "x", "volume": "loud"}, {"apps": []any{map[string]any{"package": "x"}}, "kind": "box"},
	} {
		if s.Set(bad) == nil {
			t.Errorf("took %v", bad)
		}
	}
	if after := s.State(); !reflect.DeepEqual(after, before) {
		t.Errorf("changed from %+v to %+v", before, after)
	}
	r, err := simtest.HTTP.Get(fmt.Sprintf("http://%s:%d/_sim/state", s.Host(), s.ControlPort()))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var got State
	if err := json.NewDecoder(r.Body).Decode(&got); err != nil || !reflect.DeepEqual(got, before) {
		t.Errorf("/_sim/state says %+v, %v", got, err)
	}
}

// Debugging off is a closed port; on again, it's the same one, and the TV still knows its keys.
func TestDebuggingOffClosesThePort(t *testing.T) {
	if off := newTV(t, map[string]any{"debugging": false}); off.Port() == 0 { // a Mac doesn't refuse a connection to that
		t.Error("nobody knows the port of a TV whose debugging was off from the start")
	}
	s := newTV(t, nil)
	where := s.Addr()
	s.test(t, map[string]any{"debugging": false})
	if c, err := net.Dial("tcp4", where); err == nil {
		c.Close()
		t.Error("the port is open with debugging off")
	}
	s.test(t, map[string]any{"debugging": true})
	c, err := net.Dial("tcp4", where)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	until(t, func() bool { return s.State().Open == 1 })
	s.test(t, map[string]any{"drop": true})
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Error("the connection is still there")
	}
}

func TestDIAL(t *testing.T) {
	s := newTV(t, map[string]any{"name": "Kitchen & <co>", "fire_os": 6})
	c, err := net.Dial("udp4", net.JoinHostPort(s.Host(), strconv.Itoa(s.SSDPPort())))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprintf(c, "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 1\r\nST: %s\r\n\r\n", dialService)
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	b := make([]byte, 2048)
	n, err := c.Read(b)
	if err != nil {
		t.Fatal(err)
	}
	_, where, _ := strings.Cut(string(b[:n]), "LOCATION: ")
	where, _, _ = strings.Cut(where, "\r\n")
	r, err := simtest.HTTP.Get(where)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	for _, want := range []string{"<friendlyName>Kitchen &amp; &lt;co&gt;</friendlyName>", "<manufacturer>Amazon</manufacturer>", "<modelName>AFTMM</modelName>"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("no %s in %s", want, body)
		}
	}
	if got := r.Header.Get("Application-URL"); got != "http://"+s.Host()+":8009/apps/" {
		t.Errorf("Application-URL: %q", got)
	}
}

func TestThePicture(t *testing.T) {
	s := newTV(t, nil)
	if _, err := png.Decode(bytes.NewReader([]byte(s.line("screencap -p").out))); err != nil {
		t.Error(err)
	}
	if n := len(s.line("screencap -p").out); n < 3*int(maxPayload) {
		t.Errorf("%d bytes fit in too few messages to test that", n)
	}
	s.test(t, map[string]any{"no_picture": true})
	if r := s.line("screencap -p"); r.out != "" || r.code == 0 {
		t.Errorf("no picture: %+v", r)
	}
}

// A test's simulator is never anybody else's TV.
func TestItStaysOnThisMachine(t *testing.T) {
	for _, host := range []string{"0.0.0.0", "192.0.2.5", "localhost"} {
		if s, err := Start(Options{Host: host}); err == nil {
			s.Close()
			t.Errorf("it took %s", host)
		}
	}
}
