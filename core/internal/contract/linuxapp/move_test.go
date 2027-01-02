//go:build linux

package linuxapp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The remote moves what's on its TV to another one: which TVs there are, that this one goes on
// meanwhile, and all that the move said, which is more than the header has room for.
func TestRemoteMovesToAnotherTV(t *testing.T) {
	s := &controls{newSmoke(t), map[string]int{}}
	s.copyApp()
	s.withLook()
	s.aTheme()
	var status map[string]any
	if err := json.Unmarshal([]byte(fakeStatus), &status); err != nil {
		t.Fatal(err)
	}
	set := func(tvs ...string) {
		t.Helper()
		rows := []any{}
		for _, name := range tvs {
			rows = append(rows, map[string]any{"id": name, "kind": "lg"})
		}
		status["tvs"] = rows
		text, err := json.Marshal(status)
		if err != nil {
			t.Fatal(err)
		}
		s.write("new", string(text), 0600)
		if err := os.Rename(filepath.Join(s.home, "new"), filepath.Join(s.home, "status-living_room.json")); err != nil {
			t.Fatal(err)
		}
	}
	const move = "Go on watching on another TV"
	set("living_room")
	s.start("remote")
	s.waitFor("connection", func(state appState) bool { return state.Connected })
	s.sees("remote", "no move with one TV", func(l looked) bool { return slices.Contains(l.Buttons, "Netflix") && !slices.Contains(l.Tips, move) })

	set("living_room", "den", "guest_room")
	s.call("testAsk")
	before := s.sees("remote", "the move's button alone", func(l looked) bool {
		return slices.Contains(l.Tips, move) && !slices.Contains(l.Buttons, "Move to den")
	})
	s.one("testPress", "remote", move)
	choices := s.sees("remote", "the other TVs", func(l looked) bool {
		return slices.Contains(l.Buttons, "Move to den") && slices.Contains(l.Buttons, "Move to guest room") && !slices.Contains(l.Buttons, "Move to living room")
	})
	s.write("hold-move", "", 0600)
	s.one("testPress", "remote", "Move to guest room")
	going := s.sees("remote", "the move going on", func(l looked) bool {
		return l.text("Moving to guest room…") && l.text("living room goes on until it plays there") && !slices.Contains(l.Buttons, "Move to den")
	})
	for what, now := range map[string]looked{"the other TVs": choices, "the move going on": going} {
		if !reflect.DeepEqual(now.Keys, before.Keys) {
			t.Errorf("%s: the keys moved from\n%v to\n%v", what, before.Keys, now.Keys)
		}
	}
	requireCalls(t, s.smoke, "rimokon -t =living_room move =guest_room")
	if err := os.Remove(filepath.Join(s.home, "hold-move")); err != nil {
		t.Fatal(err)
	}
	s.sees("remote", "how it went", func(l looked) bool {
		return l.text("Netflix is open there. living_room is paused.") && !strings.Contains(strings.Join(l.Texts, "\n"), "goes on until")
	})
	const unset = "opened Netflix, but couldn't set its startup volume (20): the TV doesn't say its volume"
	s.write("warns", unset+"\n", 0600)
	s.one("testPress", "remote", move)
	s.one("testPress", "remote", "Move to den")
	if l := s.sees("remote", "what it warns of", func(l looked) bool { return l.text("Netflix is open there. living_room is paused.\n" + unset) }); len(l.Alarming) > 0 {
		t.Errorf("as if it had failed: %q", l.Alarming)
	}
	s.write("refuse-move", "", 0600)
	s.one("testPress", "remote", move)
	s.one("testPress", "remote", "Move to den")
	s.sees("remote", "why it wasn't moved", func(l looked) bool {
		return slices.Contains(l.Alarming, "living_room shows HDMI 1, which can't be moved")
	})
	s.quit()
}

// A film that Rimokon casts has gone to the other TV: the remote says so in its own words, in both languages, and not
// in the command's, which are for a terminal.
func TestTheRemoteSaysWhereACastWent(t *testing.T) {
	t.Parallel()
	two := replaceOne(t, fakeStatus, `"host":"127.250.250.250"}]`, `"host":"127.250.250.250"},{"id":"guest_room","kind":"lg","can_cast":true}]`)
	for _, lang := range []string{"en", "ar"} {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()
			words := appWords(t, lang)
			said := func(key string) string { return strings.Replace(words[key].(string), "%1", "guest room", 1) }
			s := controlsOn(t, two, "LANGUAGE="+lang)
			s.says("cast", `{"state":"playing","tv":"living_room","title":"film.mkv","queue":[{"title":"film.mkv"}],"index":0,"position":3,"duration":60}`)
			s.sees("remote", "the film", func(l looked) bool { return strings.Contains(strings.Join(l.Texts, "\n"), "film.mkv") })
			s.one("testPress", "remote", words["remote.move"].(string))
			s.sees("remote", "the other TV", func(l looked) bool { return slices.Contains(l.Buttons, said("remote.moveTo")) })
			s.one("testPress", "remote", said("remote.moveTo"))
			s.sees("remote", "where it went", func(l looked) bool { return l.text(said("service.moved")) })
			s.quit()
		})
	}
}

// A live stream stays where it is: `rimokon move` refuses it, so the remote of its TV offers no other one. What plays
// on another TV takes nothing away here.
func TestTheRemoteOffersNoMoveOfALiveStream(t *testing.T) {
	t.Parallel()
	const move = "Go on watching on another TV"
	s := controlsOn(t, replaceOne(t, fakeStatus, `"host":"127.250.250.250"}]`, `"host":"127.250.250.250"},{"id":"guest_room","kind":"lg","can_cast":true}]`))
	for _, c := range []struct {
		title, on string
		moves     bool
	}{
		{"film.mkv", `"tv":"living_room"`, true},
		{"A radio station", `"tv":"living_room","live":true`, false},
		{"Another film", `"tv":"living_room"`, true},
		{"This computer's sound", `"tv":"living_room","live":true,"stop_only":true,"bluetooth":{"name":"living_room"}`, false},
		{"A station in the guest room", `"tv":"guest_room","live":true`, true},
	} {
		s.says("cast", fmt.Sprintf(`{"state":"playing",%s,"title":%q,"queue":[{"title":%q}],"index":0,"position":3,"duration":0}`, c.on, c.title, c.title))
		s.sees("remote", fmt.Sprintf("%s, which moves: %v", c.title, c.moves), func(l looked) bool {
			return strings.Contains(strings.Join(l.Texts, "\n"), c.title) && slices.Contains(l.Tips, move) == c.moves
		})
	}
	s.quit()
}
