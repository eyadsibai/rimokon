//go:build linux

package linuxapp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/sim/heos"
)

// The Linux remote on a speaker that others can play along with (#264): a button for who does, which has
// them join and leave.

// grouping is speakerStatus for the kitchen, with whether another speaker could play along with it.
func grouping(t *testing.T, can any, reachable bool) string {
	t.Helper()
	var status map[string]any
	if err := json.Unmarshal([]byte(speakerStatus("kitchen", "PLAYING", false, "kitchen", "office")), &status); err != nil {
		t.Fatal(err)
	}
	speaker := status["speaker"].(map[string]any)
	if speaker["reachable"] = reachable; can != nil {
		speaker["can_group"] = can
	}
	text, err := json.Marshal(status)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

const (
	denAlong = `{"speaker":"kitchen","kind":"sonos","speakers":[{"id":"den","with":true,"can_join":true},{"id":"guest_room","with":false,"can_join":true},{"id":"attic","with":false,"can_join":false}],"others":["Bath","Hall"]}`
	allAlong = `{"speaker":"kitchen","kind":"sonos","speakers":[{"id":"den","with":true,"can_join":true},{"id":"guest_room","with":true,"can_join":true},{"id":"attic","with":false,"can_join":false}],"others":[]}`
	nobody   = `{"speaker":"kitchen","kind":"sonos","speakers":[{"id":"den","with":false,"can_join":true},{"id":"guest_room","with":false,"can_join":true}],"others":[]}`
	takeOut  = "Take kitchen out of the group"
)

func TestRemoteGroupsSpeakers(t *testing.T) {
	s := newSpeakerRemote(t)
	put := func(name, text string) {
		t.Helper()
		s.write("new", text, 0600)
		if err := os.Rename(filepath.Join(s.home, "new"), filepath.Join(s.home, name)); err != nil {
			t.Fatal(err)
		}
	}
	says := func(can any, reachable bool) {
		t.Helper()
		put("status.json", grouping(t, can, reachable))
		put("speaker-kitchen.json", grouping(t, can, reachable))
		if s.proc != nil {
			s.call("testAsk")
		}
	}
	// shown waits for the group's buttons: those that play along, and the others.
	shown := func(what string, along []string, others ...string) looked {
		t.Helper()
		return s.sees("remote", what, func(l looked) bool {
			return slices.Contains(l.Buttons, "Group") && !slices.ContainsFunc([]string{"den", "guest room", "attic", takeOut}, func(b string) bool {
				on, there := slices.Contains(along, b), slices.Contains(along, b) || slices.Contains(others, b)
				return slices.Contains(l.Buttons, b) != there || slices.Contains(l.Chosen, b) != on || slices.Contains(l.Off, b)
			})
		})
	}
	since := func(mark int, want ...string) {
		t.Helper()
		s.until(fmt.Sprintf("%q", want), func() bool {
			var got []string
			for _, call := range s.callsSince(mark) {
				if strings.Contains(call, " speaker ") {
					got = append(got, call)
				}
			}
			return slices.Equal(got, want)
		})
	}
	const ask = "beam -s =kitchen speaker group --json"

	// Where the kind has no groups, or there's no other speaker to play along
	says(nil, true)
	s.start("remote", "BEAM_TV=")
	s.onSpeaker("kitchen", "Speaker")
	for _, can := range []any{nil, false} {
		says(can, true)
		if l := s.onSpeaker("kitchen", "Speaker"); slices.Contains(l.Buttons, "Group") {
			t.Errorf("can_group is %v, and there's a Group button", can)
		}
	}
	says(true, true)
	shown("the Group button alone", nil)
	if strings.Contains(s.calls(), " speaker group") {
		t.Errorf("the speaker was asked for its group before anyone pressed:\n%s", s.calls())
	}

	put("group-kitchen.json", denAlong)
	mark := len(s.calls())
	s.one("testPress", "remote", "Group")
	l := shown("who plays along", []string{"den"}, "guest room", takeOut)
	if !l.text("Play along with kitchen") || !l.text("Also playing along: Bath, Hall") || !slices.Contains(l.Chosen, "Group") {
		t.Errorf("the group says %q, chosen %q", l.Texts, l.Chosen)
	}
	since(mark, ask)

	// One joins: nothing else can be pressed until the speakers say how it went
	put("hold-change", "")
	put("group-after.json", allAlong)
	mark = len(s.calls())
	s.one("testPress", "remote", "guest room")
	s.sees("remote", "that it's on its way", func(l looked) bool {
		return l.text("Adding guest room to the group…") && slices.Contains(l.Off, "den") && slices.Contains(l.Off, "guest room") && slices.Contains(l.Off, takeOut)
	})
	s.remove("hold-change")
	if l := shown("both along", []string{"den", "guest room"}, takeOut); slices.ContainsFunc(l.Texts, func(w string) bool { return strings.HasPrefix(w, "Also playing") }) {
		t.Errorf("nobody else plays along, and it says %q", l.Texts)
	}
	since(mark, "beam -s =guest_room speaker join =kitchen", ask)

	// One leaves, then the speaker itself
	put("group-after.json", denAlong)
	mark = len(s.calls())
	s.one("testPress", "remote", "guest room")
	shown("den along", []string{"den"}, "guest room", takeOut)
	put("group-after.json", nobody)
	s.one("testPress", "remote", takeOut)
	shown("nobody along", nil, "den", "guest room")
	since(mark, "beam -s =guest_room speaker leave", ask, "beam -s =kitchen speaker leave", ask)

	// A change that fails has its own words shown, and the speakers are asked what came of it
	put("refuse-change", "")
	put("group-kitchen.json", denAlong)
	mark = len(s.calls())
	s.one("testPress", "remote", "den")
	s.sees("remote", "the refusal", func(l looked) bool { return l.text("beam: den said yes, and it still isn't done") })
	shown("what came of it", []string{"den"}, "guest room", takeOut)
	since(mark, "beam -s =den speaker join =kitchen", ask)
	s.remove("refuse-change")

	// Pressed again the list goes, and a late answer doesn't bring it back; nor does one for a speaker that
	// has stopped answering
	s.one("testPress", "remote", "Group")
	shown("the list closed", nil)
	for _, goes := range []func(){func() { s.one("testPress", "remote", "Group") }, func() { says(true, false); s.onSpeaker("kitchen", "Not answering"); says(true, true) }} {
		put("hold-group", "")
		mark = len(s.calls())
		s.one("testPress", "remote", "Group")
		since(mark, ask)
		goes()
		s.remove("hold-group")
		time.Sleep(400 * time.Millisecond)
		if l := shown("no late list", nil); slices.Contains(l.Chosen, "Group") {
			t.Error("the list is closed, and its button says it's open")
		}
	}

	// Nobody is there to play along, and the speaker that won't say
	put("group-kitchen.json", `{"speaker":"kitchen","kind":"sonos","speakers":[{"id":"den","with":false,"can_join":false}],"others":[]}`)
	s.one("testPress", "remote", "Group")
	s.sees("remote", "that nobody's there", func(l looked) bool { return l.text("No other speaker is there to play along") })
	shown("no list", nil)
	put("refuse-group", "")
	s.one("testPress", "remote", "Group")
	s.sees("remote", "its own words", func(l looked) bool { return l.text("beam: kitchen didn't say who plays along") })
	shown("no list", nil)
	s.nothingForATV()
	s.quit()
}

// Another speaker has its own group: the one before is gone at once, and so is an answer that's still on its way.
func TestRemoteGroupGoesWithTheSpeaker(t *testing.T) {
	s := newSpeakerRemote(t)
	s.write("status.json", grouping(t, true, true), 0600)
	s.write("speaker-kitchen.json", grouping(t, true, true), 0600)
	s.write("speaker-office.json", strings.Replace(speakerStatus("office", "", false, "kitchen", "office"), `"can_level":true`, `"can_group":true,"can_level":true`, 1), 0600)
	s.write("group-kitchen.json", denAlong, 0600)
	s.write("group-office.json", `{"speaker":"office","kind":"heos","speakers":[{"id":"study","with":true,"can_join":true}],"others":[]}`, 0600)
	s.start("remote", "BEAM_TV=")
	s.sees("remote", "the Group button", func(l looked) bool { return slices.Contains(l.Buttons, "Group") })
	s.one("testPress", "remote", "Group")
	s.sees("remote", "who plays along", func(l looked) bool { return slices.Contains(l.Chosen, "den") })
	change := func(to string) looked {
		t.Helper()
		s.one("testPress", "remote", to)
		s.sees("remote", "the question", func(l looked) bool { return slices.Contains(l.Buttons, "Switch to "+to) })
		s.one("testPress", "remote", "Switch to "+to)
		return s.sees("remote", to+" with its button", func(l looked) bool {
			return l.text(to) && slices.Contains(l.Buttons, "Group") && !l.text("Play along with "+to)
		})
	}
	if l := change("office"); slices.Contains(l.Buttons, "den") || slices.Contains(l.Chosen, "Group") || l.text("Play along with kitchen") {
		t.Errorf("on the office, the kitchen's group is still there: %q %q", l.Buttons, l.Texts)
	}
	change("kitchen")
	s.write("hold-group", "", 0600)
	s.one("testPress", "remote", "Group")
	s.until("the kitchen is asked", func() bool { return strings.Count(s.calls(), "-s =kitchen speaker group") == 2 })
	change("office")
	s.one("testPress", "remote", "Group")
	s.remove("hold-group")
	if l := s.sees("remote", "the office's group", func(l looked) bool { return slices.Contains(l.Chosen, "study") }); slices.Contains(l.Buttons, "den") {
		t.Errorf("the kitchen's late answer is there: %q", l.Buttons)
	}
	requireCalls(t, s.smoke, "beam -s =office speaker group --json")
	s.quit()
}

// The real program and two players.
func TestRemoteGroupsRealSpeakers(t *testing.T) {
	sim, err := heos.Start(heos.Options{Host: "127.0.0.1", Port: heos.FreePort, ControlPort: heos.FreePort})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sim.Close() })
	if err := sim.Set(map[string]any{"groups": []any{}}); err != nil {
		t.Fatal(err)
	}
	s := newSpeakerRemote(t)
	table := func(name, pid string) string {
		return fmt.Sprintf("[speaker.%s]\nkind = 'heos'\nhost = '127.0.0.1'\nport = %d\npid = '%s'\n", name, sim.Port(), pid)
	}
	s.write("config/beam/config.toml", table("den", "-1234")+table("kitchen", "77"), 0600)
	s.realBeam()
	s.start("remote", "BEAM_TV=")
	s.sees("remote", "the Group button", func(l looked) bool { return slices.Contains(l.Buttons, "Group") })
	s.one("testPress", "remote", "Group")
	// kitchen is in the picker above too: what can be pressed twice is found by what it does
	out := "Take den out of the group"
	s.sees("remote", "who could play along", func(l looked) bool { return l.text("Play along with den") && !slices.Contains(l.Buttons, out) })
	if got := s.pressAlong("kitchen"); got != "1" {
		t.Fatalf("%s buttons for the kitchen", got)
	}
	s.sees("remote", "the kitchen along", func(l looked) bool { return slices.Contains(l.Buttons, out) && slices.Contains(l.Chosen, "kitchen") })
	if got := fmt.Sprint(sim.State().Groups); got != "[[-1234 77]]" {
		t.Errorf("the groups are %s", got)
	}
	s.one("testPress", "remote", out)
	s.sees("remote", "nobody along", func(l looked) bool { return l.text("Play along with den") && !slices.Contains(l.Buttons, out) })
	if got := sim.State().Groups; len(got) != 0 {
		t.Errorf("the groups are %v", got)
	}
	s.nothingForATV()
	s.quit()
}

// pressAlong presses a speaker's button in the group, not the one in the picker above it.
func (s *controls) pressAlong(words string) string {
	s.t.Helper()
	out, err := s.ipc("testPressAlong", words)
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

// The bar's panel has the same code for it: what's tested here holds for both.
func TestTheGroupIsTheSameInTheBar(t *testing.T) {
	parts := func(src string) string {
		_, asks, _ := strings.Cut(src, "  readonly property bool canGroup:")
		var all strings.Builder
		for _, part := range []string{"  function closeGroup()", "  function toggleGroup()", "  function askGroup()", "  function playAlong("} {
			all.WriteString(qmlBlock(t, src, part, "  ") + "\n")
		}
		asks, _, _ = strings.Cut(asks, "  function closeGroup()")
		_, process, _ := strings.Cut(src, "    id: groupProcess\n")
		process, _, _ = strings.Cut(process, "\n  }\n")
		if asks == "" || process == "" {
			t.Fatal("no group in the Service")
		}
		// Whatever either calls the program
		return strings.ReplaceAll(asks+all.String()+process, `["beam", `, `["rimokon", `)
	}
	app, bar := parts(readSource(t, "apps", "linux", "Service.qml")), parts(barService(t))
	if app != bar {
		t.Errorf("the app has\n%s\nand the bar\n%s", app, bar)
	}
}
