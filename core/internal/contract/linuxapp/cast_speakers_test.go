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
)

// The Cast window on speakers (#139): one or several are picked, and the sound goes to them together. What
// would change for them is asked first.

// castingHome is what rimokon says of a home with two Sonos rooms that take a cast and a HEOS that doesn't,
// on the kitchen, and with a TV in the living room if there's one.
func castingHome(t *testing.T, tv bool) string {
	t.Helper()
	var status map[string]any
	if err := json.Unmarshal([]byte(speakerStatus("kitchen", "STOPPED", tv, "kitchen", "office")), &status); err != nil {
		t.Fatal(err)
	}
	status["speakers"] = []map[string]any{
		{"id": "kitchen", "kind": "sonos", "kind_name": "Sonos", "host": "127.250.250.250", "can_cast": true, "current": true},
		{"id": "guest_bath", "kind": "sonos", "kind_name": "Sonos", "host": "127.250.250.251", "can_cast": true, "current": false},
		{"id": "office", "kind": "heos", "kind_name": "HEOS", "host": "127.250.250.252", "can_cast": false, "current": false}}
	text, err := json.Marshal(status)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(text), `"den"`, `"living_room"`)
}

// onSpeakers is a cast as the caster tells of it, on these speakers.
func onSpeakers(state, more string, speakers ...string) string {
	names, err := json.Marshal(speakers)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf(`{"state":%q,"title":"Holiday","src":"/v/a.mp3","index":0,"position":30,"duration":600,"queue":[{"title":"Holiday","src":"/v/a.mp3"}],"speakers":%s%s}`, state, names, more)
}

func TestTheCastWindowPlaysOnSpeakers(t *testing.T) {
	en := appWords(t, "en")
	word := func(key string, with ...string) string {
		text := en["cast."+key].(string)
		for i, w := range with {
			text = strings.Replace(text, fmt.Sprintf("%%%d", i+1), w, 1)
		}
		return text
	}
	s := controlsOn(t, castingHome(t, true))
	ran := func(words string) bool {
		return strings.Contains(s.calls(), "rimokon -t =living_room cast "+words+"\n")
	}
	l := s.sees("cast", "the speakers", func(l looked) bool {
		return slices.Contains(l.Buttons, "kitchen") && slices.Contains(l.Buttons, "guest bath")
	})
	if slices.Contains(l.Buttons, "office") || !slices.Contains(l.Buttons, word("speakers.all")) || !slices.Equal(l.Chosen, []string{word("to.thisTv")}) {
		t.Errorf("it offers %q, with %q chosen", l.Buttons, l.Chosen)
	}
	play := func() {
		t.Helper()
		s.one("testLeaveBox", "cast")
		s.sees("cast", "the video's button", func(l looked) bool { return slices.Contains(l.Tips, word("tip.play")) })
		s.one("testPress", "cast", word("tip.play"))
	}

	// Two of them: what changes is asked, and played only after a yes, which is to just that
	s.write("ask-speakers", `{"key":"k1","rooms":["kitchen","guest_bath"],"groups":true,"leaves":[{"rooms":["guest_bath"],"from":["office"]}],"stops":["kitchen"],"lines":["…"]}`, 0600)
	s.one("testPress", "cast", "kitchen")
	s.one("testPress", "cast", "guest bath")
	s.sees("cast", "what's picked", func(l looked) bool {
		return l.text("kitchen, guest bath") && !slices.Contains(l.Chosen, word("to.thisTv")) && slices.Contains(l.Chosen, word("speakers.all"))
	})
	play()
	question := word("speakers.together", "kitchen, guest bath") + " " +
		strings.NewReplacer("%1", "guest bath", "%2", "office").Replace(en["cast.speakers.leaves"].(map[string]any)["one"].(string)) + " " + word("speakers.stops", "kitchen")
	s.sees("cast", "the question", func(l looked) bool { return l.text(question) })
	if !ran("play --speakers =kitchen,=guest_bath --stdin --json") {
		t.Errorf("it ran:\n%s", s.calls())
	}
	s.one("testPress", "cast", word("speakers.decline"))
	s.sees("cast", "no question", func(l looked) bool { return !l.text(question) })
	if strings.Contains(s.calls(), "--yes") {
		t.Fatalf("declined, and it went on:\n%s", s.calls())
	}
	play()
	s.sees("cast", "the question", func(l looked) bool { return l.text(question) })
	s.one("testPress", "cast", word("speakers.accept"))
	s.until("the yes", func() bool { return ran("play --speakers =kitchen,=guest_bath --stdin --json --yes=k1") })
	s.sees("cast", "no question", func(l looked) bool { return !l.text(question) })
	input, err := os.ReadFile(filepath.Join(s.home, "cast-stdin"))
	if err != nil || string(input) != strings.Repeat("/videos/Holiday.mkv\n", 3) {
		t.Errorf("the commands were given %q (%v)", input, err)
	}

	// What plays on them, in both windows, with their volume
	s.says("cast", onSpeakers("playing", "", "kitchen", "guest_bath"))
	s.sees("cast", "where it plays", func(l looked) bool { return l.text(word("state.playingOn", "kitchen, guest bath")) })
	s.one("testPress", "remote", "Cast")
	s.sees("remote", "where it plays", func(l looked) bool { return l.text("Casting on kitchen, guest bath") })
	s.one("testPress", "cast", "Volume up")
	s.one("testPress", "cast", "Volume down")
	s.until("the volume", func() bool { return ran("vol up") && ran("vol down") })
	s.says("cast", onSpeakers("idle", `,"regrouping":true`, "kitchen", "guest_bath"))
	s.sees("cast", "that the groups go back", func(l looked) bool { return l.text(word("state.regrouping")) })
	const stays = "Finished. guest_bath stays as it is, as somebody has changed its group since."
	s.says("cast", onSpeakers("idle", fmt.Sprintf(`,"message":%q`, stays), "kitchen", "guest_bath"))
	s.sees("cast", "what didn't go back", func(l looked) bool { return l.text(stays) })

	// A queue that rests goes on there, which is asked as well; one of them alone is named
	s.says("cast", onSpeakers("stopped", "", "kitchen"))
	s.sees("cast", "the end", func(l looked) bool { return l.text(word("state.stopped")) })
	s.one("testPress", "cast", word("tip.resume"))
	s.until("the queue goes on", func() bool { return ran("toggle --json") })
	s.sees("cast", "the question", func(l looked) bool { return l.text(question) })
	s.one("testPress", "cast", word("speakers.decline"))
	s.one("testPress", "cast", "kitchen")
	play()
	s.until("one speaker", func() bool { return ran("play --speakers =guest_bath --stdin --json") })

	// Back on the TV; what a speaker refuses is said
	s.write("refuse-cast", "rimokon: can't reach guest_bath\n", 0600)
	play()
	s.sees("cast", "what went wrong", func(l looked) bool { return l.text("can't reach guest_bath") })
	s.one("testPress", "cast", word("to.thisTv"))
	play()
	s.until("the TV", func() bool { return ran("play --stdin") })
	s.quit()
}

// In a home that has only speakers, the remote opens the Cast window, and that's on the remote's speaker.
func TestTheCastWindowInAHomeWithOnlySpeakers(t *testing.T) {
	for _, lang := range []string{"en", "ar"} {
		t.Run(lang, func(t *testing.T) {
			words := appWords(t, lang)
			s := newSpeakerRemote(t)
			s.write("status.json", castingHome(t, false), 0600)
			s.start("remote", "RIMOKON_TV=", "LANGUAGE="+lang)
			caster := words["remote.cast.caster"].(string)
			s.sees("remote", "the caster's button", func(l looked) bool { return slices.Contains(l.Buttons, caster) })
			s.one("testPress", "remote", caster)
			title := map[string]string{"en": "kitchen", "ar": "\u2068kitchen\u2069"}[lang]
			s.sees("cast", "the remote's speaker", func(l looked) bool {
				return l.text(title) && slices.Equal(l.Chosen, []string{"kitchen"}) && !slices.Contains(l.Buttons, words["cast.to.thisTv"].(string))
			})
			s.one("testLeaveBox", "cast")
			s.one("testPress", "cast", "kitchen")
			play := words["cast.tip.play"].(string)
			s.sees("cast", "the video's button", func(l looked) bool { return len(l.Chosen) == 0 && slices.Contains(l.Tips, play) })
			s.one("testPress", "cast", play)
			s.sees("cast", "that one has to be picked", func(l looked) bool { return l.text(words["cast.speakers.pick"].(string)) })
			if strings.Contains(s.calls(), "cast play") {
				t.Fatalf("with none picked it played:\n%s", s.calls())
			}
			s.one("testPress", "cast", "guest bath")
			s.one("testPress", "cast", play)
			s.until("the sound goes to the speaker", func() bool {
				return strings.Contains(s.calls(), "rimokon cast play --speakers =guest_bath --stdin --json\n")
			})
			s.nothingForATV()
			s.quit()
		})
	}
}
