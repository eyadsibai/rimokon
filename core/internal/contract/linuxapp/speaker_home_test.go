//go:build linux

package linuxapp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/denonavr"
	"github.com/eyadsibai/rimokon/core/internal/sim/heos"
	"github.com/eyadsibai/rimokon/core/internal/sim/musiccast"
	"github.com/eyadsibai/rimokon/core/internal/sim/sonos"
)

// The Linux remote on a speaker with no TV's controls (#667): in a home that has only speakers, and
// picked in one that has a TV.

// speakerStatus is what rimokon says of a home with a Sonos in the kitchen and a HEOS in the office, on
// one of them. den is a TV, if there is one.
func speakerStatus(on, playback string, den bool, speakers ...string) string {
	kinds, called := map[string]string{"kitchen": "sonos", "office": "heos"}, map[string]string{"kitchen": "Sonos", "office": "HEOS"}
	type object = map[string]any
	list := []object{}
	for _, name := range speakers {
		list = append(list, object{"id": name, "kind": kinds[name], "kind_name": called[name], "host": "127.250.250.250", "current": name == on})
	}
	status := object{"tv": object{"id": "", "reachable": false}, "tvs": []object{}, "speakers": list, "setup": object{"configured": true},
		"speaker": object{"id": on, "kind": kinds[on], "kind_name": called[on], "host": "127.250.250.250", "reachable": true, "volume": 25, "can_level": true, "muted": false,
			"playback": playback, "can_play_pause": kinds[on] == "sonos"},
		"scenes": []object{{"name": "movie", "description": "Lights down"}}}
	if den {
		status["tv"] = object{"id": "den", "backend": "lg", "reachable": true, "on": true, "volume": 12}
		status["tvs"] = []object{{"id": "den", "kind": "lg", "host": "127.250.250.250", "default": true}}
	}
	text, err := json.Marshal(status)
	if err != nil {
		panic(err)
	}
	return string(text)
}

// newSpeakerRemote is the app's copy with the tests' probes, not started.
func newSpeakerRemote(t *testing.T) *controls {
	t.Helper()
	s := &controls{newSmoke(t), map[string]int{}}
	s.withProbes()
	s.withLook()
	return s
}

// onSpeaker waits for the remote to show this speaker, and what it says of it.
func (s *controls) onSpeaker(name, state string) looked {
	s.t.Helper()
	l := s.sees("remote", name+": "+state, func(l looked) bool { return l.text(name) && l.text(state) })
	if len(l.Keys) != 0 || l.Switches != 0 || l.Boxes != 0 || slices.Contains(l.Buttons, "Movie") || slices.Contains(l.Buttons, "Cast") {
		s.t.Errorf("on a speaker it still has a TV's controls: %d keys, %d switches, %d boxes, %q", len(l.Keys), l.Switches, l.Boxes, l.Buttons)
	}
	return l
}

// realRimokon has the app run the real program, and keeps what it asked.
func (s *smoke) realRimokon() {
	s.t.Helper()
	s.write("bin/rimokon", "#!/bin/sh\nprintf '%s\\n' \"rimokon $*\" >> \"$HOME/calls.log\"\nexec '"+contract.New(s.t).Path("install/bin/rimokon")+"' \"$@\"\n", 0755)
}

func (s *smoke) nothingForATV() {
	s.t.Helper()
	for _, call := range strings.Split(s.calls(), "\n") {
		if strings.Contains(call, " tv ") || strings.Contains(call, "apps --json") || strings.HasPrefix(call, "rimokon -t") {
			s.t.Errorf("a remote on a speaker ran %q", call)
		}
	}
}

// The real rimokon and each kind's simulator, in a home with that speaker and nothing else.
func TestRemoteInAHomeWithOnlyASpeaker(t *testing.T) {
	const host = "127.0.0.1"
	type speaker struct {
		table       string
		port        int // the Sonos's, which its table can't say
		volume      func() int
		muted       func() bool
		playback    func() string
		kind, brand string
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []string{"sonos", "heos", "musiccast"} {
		t.Run(kind, func(t *testing.T) {
			s := newSpeakerRemote(t)
			s.env = append(s.env, "RIMOKON_TEST_KEY_WAIT=3600") // no press is too late on a slow computer
			var sp speaker
			switch kind {
			case "sonos":
				sim, err := sonos.Start(sonos.Options{Host: host, Port: sonos.FreePort})
				must(err)
				t.Cleanup(func() { sim.Close() })
				sp = speaker{port: sim.Port(), volume: func() int { return sim.State().Volume }, muted: func() bool { return sim.State().Muted }, playback: func() string { return sim.State().Playback }}
			case "heos":
				sim, err := heos.Start(heos.Options{Host: host, Port: heos.FreePort, ControlPort: heos.FreePort})
				must(err)
				t.Cleanup(func() { sim.Close() })
				sp = speaker{table: fmt.Sprintf("port = %d\n", sim.Port()), volume: func() int { return sim.State().Volume["-1234"] }, muted: func() bool { return sim.State().Muted["-1234"] }}
			case "musiccast":
				sim, err := musiccast.Start(musiccast.Options{Host: host})
				must(err)
				t.Cleanup(func() { sim.Close() })
				sp = speaker{table: fmt.Sprintf("port = %d\n", sim.Port()), volume: func() int { return sim.State().Zones["main"].Volume * 100 / 161 }, muted: func() bool { return sim.State().Zones["main"].Mute }}
			}
			s.write("config/rimokon/config.toml", fmt.Sprintf("[speaker.living_room]\nkind = '%s'\nhost = '%s'\n%s", kind, host, sp.table), 0600)
			s.realRimokon()
			s.start("remote", "RIMOKON_TV=", "RIMOKON_SONOS_PORT="+strconv.Itoa(sp.port))
			l := s.onSpeaker("living room", "Speaker")
			if slices.Contains(l.Buttons, "living room") {
				t.Error("one speaker, and it's offered as a choice")
			}
			if casts := slices.Contains(l.Buttons, "Caster…"); casts != (kind == "sonos") {
				t.Errorf("a %s has a button to the Cast window: %t", kind, casts)
			}
			s.call("testFailure", "volume")
			s.until("the speaker's level", func() bool { return sp.volume() == 34 })
			s.call("testFailure", "mute")
			s.until("the speaker is muted", sp.muted)
			if plays := slices.Contains(l.Buttons, "Play") || slices.Contains(l.Buttons, "Pause"); plays != (kind == "sonos") {
				t.Errorf("a %s has Play or Pause: %t", kind, plays)
			}
			if kind == "sonos" {
				for _, press := range []struct{ button, playback, other string }{{"Pause", "PAUSED_PLAYBACK", "Play"}, {"Play", "PLAYING", "Pause"}} {
					s.sees("remote", press.button, func(l looked) bool { return slices.Contains(l.Buttons, press.button) })
					s.one("testPress", "remote", press.button)
					s.until(press.playback, func() bool { return sp.playback() == press.playback })
					s.sees("remote", press.other+" alone", func(l looked) bool {
						return slices.Contains(l.Buttons, press.other) && !slices.Contains(l.Buttons, press.button)
					})
				}
			}
			s.nothingForATV()
			s.quit()
		})
	}
}

// A receiver's level is in dB, which no slider can set: the remote shows what it says, by its own name, and
// has a button for each way.
func TestRemoteInAHomeWithOnlyAReceiver(t *testing.T) {
	sim, err := denonavr.Start(denonavr.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Close)
	s := newSpeakerRemote(t)
	s.write("config/rimokon/config.toml", fmt.Sprintf("[speaker.living_room]\nkind = 'denon-avr'\nhost = '%s'\nport = %d\n", sim.Host(), sim.Port()), 0600)
	s.realRimokon()
	s.start("remote", "RIMOKON_TV=")
	s.onSpeaker("living room", "Speaker")
	l := s.sees("remote", "the receiver's level", func(l looked) bool { return l.text("-34.5 dB") })
	if len(l.Bars) != 0 || !slices.Contains(l.Tips, "Mute the Denon/Marantz (m)") {
		t.Errorf("a receiver has the sliders %v and the buttons %q", l.Bars, l.Tips)
	}
	for _, press := range []struct{ button, level string }{{"Volume up", "-34.0 dB"}, {"Volume down", "-34.5 dB"}} {
		s.one("testPress", "remote", press.button)
		s.sees("remote", press.level, func(l looked) bool { return l.text(press.level) })
	}
	s.one("testPress", "remote", "Mute the Denon/Marantz (m)")
	s.until("the receiver is muted", func() bool { return sim.State().Muted })
	if got := sim.State().Volume; got != 91 {
		t.Errorf("a step up and one down, and it's at %d half steps, not 91", got)
	}
	s.nothingForATV()
	s.quit()
}

func (s *smoke) until(what string, ok func() bool) {
	s.t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	s.t.Fatalf("waited 20 s for %s; it ran\n%s\n%s", what, s.calls(), s.log())
}

func TestRemoteAsksBeforeAnotherSpeaker(t *testing.T) {
	s := newSpeakerRemote(t)
	s.write("status.json", speakerStatus("kitchen", "PLAYING", false, "kitchen", "office"), 0600)
	s.write("speaker-kitchen.json", speakerStatus("kitchen", "PLAYING", false, "kitchen", "office"), 0600)
	s.write("speaker-office.json", speakerStatus("office", "", false, "kitchen", "office"), 0600)
	s.start("remote", "RIMOKON_TV=")
	s.onSpeaker("kitchen", "Speaker")
	ask := func() {
		t.Helper()
		s.one("testPress", "remote", "office")
		s.sees("remote", "the question", func(l looked) bool { return l.text("Switch Remote from kitchen to office?") })
	}
	ask()
	s.call("testFailure", "volume")
	requireCalls(t, s.smoke, "rimokon -s =kitchen vol 34")
	s.one("testPress", "remote", "Stay on kitchen")
	s.waitFor("no question", func(state appState) bool { return !state.Prompts.Remote && state.Speaker == "kitchen" })
	if strings.Contains(s.calls(), "-s =office") {
		t.Fatalf("declined, and the office was asked something:\n%s", s.calls())
	}
	ask()
	s.one("testPress", "remote", "Switch to office")
	l := s.onSpeaker("office", "Speaker")
	if slices.Contains(l.Buttons, "Play") || slices.Contains(l.Buttons, "Pause") {
		t.Errorf("a HEOS has no Play or Pause to press: %q", l.Buttons)
	}
	mark := len(s.calls())
	s.call("testFailure", "volume35")
	requireCalls(t, s.smoke, "rimokon -s =office status --json --remote-controls", "rimokon -s =office vol 35")
	if strings.Contains(s.calls()[mark:], "-s =kitchen") {
		t.Errorf("on the office, the kitchen was asked something:\n%s", s.calls()[mark:])
	}
	s.nothingForATV()
	s.quit()
}

// Taken out of the settings while the remote is on it: it says so, and what's pressed goes nowhere,
// not to the speaker that's left.
func TestRemoteKeepsToASpeakerThatsGone(t *testing.T) {
	s := newSpeakerRemote(t)
	both := speakerStatus("kitchen", "PLAYING", false, "kitchen", "office")
	s.write("status.json", both, 0600)
	s.write("speaker-kitchen.json", both, 0600)
	s.start("remote", "RIMOKON_TV=")
	s.onSpeaker("kitchen", "Speaker")
	s.write("status.json", speakerStatus("office", "", false, "office"), 0600)
	s.write("gone-kitchen", "", 0600)
	l := s.onSpeaker("kitchen", "No longer set up. Pick another speaker or TV")
	if !slices.Contains(l.Buttons, "kitchen · unavailable") || !slices.Contains(l.Buttons, "office") || slices.Contains(l.Buttons, "Pause") {
		t.Errorf("with the kitchen gone it offers %q", l.Buttons)
	}
	for _, kind := range []string{"volume", "mute"} {
		s.call("testFailure", kind)
	}
	time.Sleep(6 * time.Second) // past the next status, which tells of the office
	s.onSpeaker("kitchen", "No longer set up. Pick another speaker or TV")
	for _, call := range []string{"vol 34", "mute", "-s =office"} {
		if strings.Contains(s.calls(), call) {
			t.Errorf("with the kitchen gone, %q ran:\n%s", call, s.calls())
		}
	}
	// Set up again: the same speaker, with no need to pick it
	s.remove("gone-kitchen")
	s.write("status.json", both, 0600)
	s.onSpeaker("kitchen", "Speaker")
	s.call("testFailure", "volume")
	requireCalls(t, s.smoke, "rimokon -s =kitchen vol 34")
	s.nothingForATV()
	s.quit()
}

// A TV set up while the remote is on the first speaker there was: the remote goes to the TV, as it did
// before there was a remote for a speaker. A speaker somebody picked stays.
func TestRemoteGoesToATVSetUpLater(t *testing.T) {
	for _, picked := range []bool{false, true} {
		t.Run(fmt.Sprintf("picked %t", picked), func(t *testing.T) {
			s := newSpeakerRemote(t)
			s.write("status.json", speakerStatus("kitchen", "", false, "kitchen", "office"), 0600)
			env := []string{"RIMOKON_TV="}
			if picked {
				env = append(env, "RIMOKON_WINDOW_SPEAKER=kitchen")
			}
			s.start("remote", env...)
			s.onSpeaker("kitchen", "Speaker")
			s.write("status.json", speakerStatus("kitchen", "", true, "kitchen", "office"), 0600)
			state := s.waitFor("the TV set up", func(state appState) bool { return state.Target == "den" && (picked || state.Connected) })
			if picked && (state.Speaker != "kitchen" || state.Connected) || !picked && state.Speaker != "" {
				t.Errorf("with a TV set up: %#v", state)
			}
			s.quit()
		})
	}
}

// The real command and a home with a TV: the remote opens on the speaker, asks before it moves to the
// TV and back, and each gets only what's meant for it. The caster stays on the TV all along.
func TestRemoteOnASpeakerBesideATV(t *testing.T) {
	small, rimokon := newHandoff(t, false)
	s := &controls{small, map[string]int{}}
	s.withLook()
	s.write("config/rimokon/config.toml", "default = 'den'\n[tv.den]\nkind = 'lg'\nhost = '127.250.250.250'\nspeaker = 'office'\n"+
		"[speaker.kitchen]\nkind = 'sonos'\nhost = '127.250.250.251'\n[speaker.office]\nkind = 'heos'\nhost = '127.250.250.252'\n", 0600)
	s.write("status-den.json", speakerStatus("office", "", true, "kitchen", "office"), 0600)
	s.write("speaker-kitchen.json", speakerStatus("kitchen", "PLAYING", true, "kitchen", "office"), 0600)
	remote := func(options ...string) []string { return append(options, "remote", "--window") }

	s.wantRimokon(rimokon, remote("-s", "kit"), 0, "the remote is controlling kitchen\n", "")
	s.onSpeaker("kitchen", "Speaker")
	s.wantRimokon(rimokon, []string{"-t", "den", "cast", "--window"}, 0, "the caster is controlling den\n", "")
	s.wantRimokon(rimokon, remote("-s", "=kitchen"), 0, "the remote is controlling kitchen\n", "")
	s.call("testFailure", "volume")
	requireCalls(t, s.smoke, "rimokon -t =den -s =kitchen status --json --remote-controls", "rimokon -s =kitchen vol 34")
	s.one("testPress", "remote", "Pause")
	requireCalls(t, s.smoke, "rimokon -s =kitchen sonos pause")
	if calls := s.calls(); strings.Contains(calls, "tv pipe") || strings.Contains(calls, "apps --json") || strings.Contains(calls, "tv on") {
		t.Errorf("the remote opened on a speaker, and the TV got something:\n%s", calls)
	}

	const askDen = "the remote asks whether to switch from kitchen to den; it stays on kitchen until you accept\n"
	s.wantRimokon(rimokon, remote("-t", "den"), 0, askDen, "")
	state := s.waitFor("the question", func(state appState) bool { return state.Pending == "den" && state.Prompts.Remote })
	if state.Speaker != "kitchen" || state.Connected {
		t.Fatalf("it moved before the answer: %#v", state)
	}
	s.one("testPress", "remote", "Switch to den")
	s.waitFor("the TV", func(state appState) bool { return state.Connected && state.Speaker == "" && state.Target == "den" })
	s.pressReaches("UP", "den", "kitchen")
	mark := len(s.calls())
	s.call("testFailure", "volume35")
	requireCalls(t, s.smoke, "rimokon -t =den vol 35")
	if strings.Contains(s.calls()[mark:], "-s =kitchen") || s.exists("told-speaker") {
		t.Errorf("back on the TV, the speaker was still named:\n%s", s.calls()[mark:])
	}

	s.wantRimokon(rimokon, remote("-s", "kitchen"), 0, "the remote asks whether to switch from den to kitchen; it stays on den until you accept\n", "")
	s.sees("remote", "the question", func(l looked) bool { return l.text("Switch Remote from den to kitchen?") })
	s.pressReaches("DOWN", "den", "kitchen")
	s.one("testPress", "remote", "Switch to kitchen")
	s.onSpeaker("kitchen", "Speaker")
	keys := len(s.keysFor("den"))
	s.call("testKey", "LEFT")
	time.Sleep(500 * time.Millisecond)
	if got := s.keysFor("den"); len(got) != keys {
		t.Errorf("on the speaker, a key reached the TV: %q", got)
	}
	if state := s.waitFor("both windows", func(state appState) bool { return len(state.Windows) == 2 }); state.Target != "den" {
		t.Errorf("the caster moved to %q", state.Target)
	}

	s.wantRimokon(rimokon, remote("-s", "attic"), 2, "", "rimokon: no speaker called 'attic' (known: kitchen, office)\n")
}

// What rimokon says for each answer to a request for a speaker. A TV can have its name.
func TestWindowRequestForASpeaker(t *testing.T) {
	h := choicesHome(t)
	h.ConfigTOML("default = 'den'\n[tv.den]\nkind = 'lg'\nhost = '127.250.250.250'\n[speaker.den]\nkind = 'sonos'\nhost = '127.250.250.251'\n")
	h.Stub("qs", `[ "$6" = request ] || exit 0
printf '%s\n' "$7" | sed 's/"id":"[0-9a-f]*",//' > "$HOME/asked"
printf '%s|%s|%s\n' "${RIMOKON_TV:-}" "${RIMOKON_WINDOW_SPEAKER:-}" "${RIMOKON_SPEAKER:-}" > "$HOME/told"
printf "$(cat "$HOME/answer")" "$(printf '%s' "$7" | sed -n 's/.*"id":"\([0-9a-f]*\)".*/\1/p')"`)
	const device = `"toggle":false,"device":{"type":"speaker","name":"den","kind":"sonos"}}`
	for _, tc := range []struct {
		name, answer   string
		args           []string
		code           int
		stdout, stderr string
		asked, told    string
	}{
		{"on it", `{"id":"%s","result":"raised","tv":"den","speaker":"den"}`, []string{"-s", "den"}, 0, "the remote is controlling den\n", "", device, "den|den|"},
		{"on the TV of that name", `{"id":"%s","result":"raised","tv":"den","speaker":""}`, []string{"-s", "den"}, 1, "",
			"rimokon: the remote didn't switch to den (the app answered \"raised\" for \"\")\n", device, "den|den|"},
		{"on the speaker, asked for the TV", `{"id":"%s","result":"raised","tv":"den","speaker":"den"}`, []string{"-t", "den"}, 1, "",
			"rimokon: the remote didn't switch to den (the app answered \"raised\" for \"\")\n", `"toggle":false,"device":{"type":"tv","name":"den","kind":"lg"}}`, "den||"},
		{"an older app", `{"error":"invalid window request"}`, []string{"-s", "den"}, 1, "",
			"rimokon: the Rimokon app that's running is older than this rimokon and can't be told which speaker to use; close its windows, then run this again\n", device, "den|den|"},
		{"a TV named too: its volume goes to the speaker", `{"id":"%s","result":"raised","tv":"den","speaker":""}`, []string{"-t", "den", "-s", "den"}, 0,
			"the remote is controlling den\n", "", `"toggle":false,"device":{"type":"tv","name":"den","kind":"lg"}}`, "den||den"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h.File("answer", tc.answer, 0o600)
			h.Rimokon(append(slices.Clone(tc.args), "remote", "--window")...).Want(tc.code, tc.stdout, tc.stderr)
			read := func(name string) string {
				b, err := os.ReadFile(h.Path(name))
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			if got := read("asked"); got != `{"v":1,"window":"remote",`+tc.asked+"\n" {
				t.Errorf("the app was asked %q", got)
			}
			if got := read("told"); got != tc.told+"\n" {
				t.Errorf("the app is told %q, want %q", got, tc.told)
			}
		})
	}
}

func (s *smoke) remove(name string) {
	s.t.Helper()
	if err := os.Remove(filepath.Join(s.home, name)); err != nil {
		s.t.Fatal(err)
	}
}
