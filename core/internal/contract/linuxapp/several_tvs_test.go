//go:build linux

package linuxapp

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// threeTVs is a home with two TVs that take a video, and one whose YouTube app opens a link that goes to several.
const threeTVs = `{"tv":{"id":"living_room","backend":"lg","reachable":true,"on":true,"volume":12,"can_cast":true,"can_youtube":true},"speaker":{},"screen":{},
	"setup":{"configured":true},"scenes":[],"tvs":[{"id":"living_room","kind":"lg","host":"127.250.250.250","can_cast":true},
	{"id":"den","kind":"dlna","host":"127.250.250.251","can_cast":true},
	{"id":"kitchen","kind":"roku","host":"127.250.250.252","can_cast":false,"can_cast_youtube":true}]}`

// The Cast window's own buttons send a link to several TVs, each by its whole name. It names them, and says that they won't
// be in step. A TV that takes no video is offered for a YouTube link alone. What's picked follows what's typed.
func TestTheCastWindowPlaysOnSeveralTVs(t *testing.T) {
	for _, lang := range []string{"en", "ar"} {
		t.Run(lang, func(t *testing.T) {
			words := appWords(t, lang)
			word := func(key string) string { return words[key].(string) }
			s := newPerson(t, threeTVs)
			s.withJobs(false)
			s.at = "cast"
			s.opens("LANGUAGE=" + lang)
			s.waitFor("the TV", func(state appState) bool { return state.TV == "living_room" })
			// offers waits until these TVs are there to pick, and until it says that they aren't in step, or doesn't
			offers := func(apart bool, tvs ...string) {
				t.Helper()
				want := append(append([]string{word("cast.to.thisTv")}, tvs...), word("cast.to.all"))
				s.sees("cast", fmt.Sprintf("%q, and that they're not in step: %t", want, apart), func(l looked) bool {
					return len(l.Buttons) >= len(want) && slices.Equal(l.Buttons[:len(want)], want) && l.text(word("cast.to.apart")) == apart
				})
			}
			press := func(button string) { t.Helper(); s.one("testPress", "cast", button) }
			names := func(tvs ...string) {
				t.Helper()
				want := strings.Join(tvs, ", ")
				if lang == "ar" {
					want = "\u2068" + strings.Join(tvs, "\u2069، \u2068") + "\u2069"
				}
				s.sees("cast", "the names "+want, func(l looked) bool { return l.text(want) })
			}
			played := func(link string, args ...string) {
				t.Helper()
				press(word("cast.play"))
				want := strings.Join(append(append([]string{"cast", "play"}, args...), "--stdin"), " ")
				if j := s.job(); j.command != want || j.given != link+"\n" {
					t.Errorf("it ran %q with %q, want %q with %q", j.command, j.given, want, link)
				}
			}
			offers(false, "living room", "den")
			press(word("cast.to.all"))
			offers(true, "living room", "den")
			names("living room", "den")
			s.pastes(aFilm)
			played(aFilm, "--to", "=living_room,=den")
			// All TVs are one more for a YouTube link, and they're two again for what comes after it
			s.pastes(aVideo)
			offers(true, "living room", "den", "kitchen")
			played(aVideo, "--to", "=living_room,=den,=kitchen")
			offers(true, "living room", "den")
			s.pastes(aFilm)
			played(aFilm, "--to", "=living_room,=den")
			// Two of the three, and only the one of them that takes a video too
			s.pastes(aVideo)
			offers(true, "living room", "den", "kitchen")
			press("den")
			names("living room", "kitchen")
			s.pastes(aFilm)
			offers(false, "living room", "den")
			played(aFilm, "--to", "=living_room")
			press(word("cast.to.thisTv"))
			s.pastes(aFilm)
			s.sees("cast", "the queue's button, which a broadcast has none of", func(l looked) bool { return slices.Contains(l.Buttons, word("cast.addToQueue")) })
			played(aFilm)
			s.quit()
		})
	}
}

// A library's films play on one TV. With a library chosen, "This TV" is marked, also when several were picked before it, in
// a home whose speakers keep these buttons there. They're picked again for what isn't from a library.
func TestALibrarysFilmPlaysOnThisTV(t *testing.T) {
	en := appWords(t, "en")
	word := func(key string) string { return en[key].(string) }
	home := strings.Replace(threeTVs, `"speaker":{}`, `"speaker":{},"speakers":[{"id":"bath","kind":"sonos","kind_name":"Sonos","host":"127.250.250.253","can_cast":true}]`, 1)
	s := newPerson(t, home)
	s.at = "cast"
	s.rimokonIs(`"library list --json") echo '[]'`, `"library list --json") echo '[{"name":"films","kind":"jellyfin"}]'`)
	s.opens()
	s.sees("cast", "the library", func(l looked) bool { return slices.Contains(l.Buttons, "films") })
	chosen := func(pressed string, want ...string) {
		t.Helper()
		s.one("testPress", "cast", pressed)
		s.sees("cast", fmt.Sprintf("%q chosen", want), func(l looked) bool { return slices.Equal(l.Chosen, want) })
	}
	files, all := word("cast.source.files"), word("cast.to.all")
	chosen(all, files, "living room", "den", all)
	chosen("films", "films", word("cast.to.thisTv"))
	chosen(files, files, "living room", "den", all)
	s.quit()
}

// Re-sync asks the caster to line the TVs up. It's there while a broadcast goes on, and only then.
func TestTheCastWindowLinesTheTVsUpAgain(t *testing.T) {
	s := newControls(t)
	resync := appWords(t, "en")["cast.resync"].(string)
	for _, c := range []struct {
		title, state string
		tvs          []string // what each TV of the broadcast does
		has          bool
	}{
		{"one", "playing", nil, false},
		{"two", "playing", []string{"playing", "playing"}, true},
		{"three", "paused", []string{"paused", "paused"}, true},
		{"four", "error", []string{"error", "error"}, false},
	} {
		var rows []string
		for i, state := range c.tvs {
			rows = append(rows, fmt.Sprintf(`{"name":"tv_%d","kind":"dlna","state":%q,"message":""}`, i, state))
		}
		group := ""
		if rows != nil {
			group = `,"group":[` + strings.Join(rows, ",") + "]"
		}
		s.says("cast", fmt.Sprintf(`{"state":%q,"message":"","title":%q,"src":"/v/a.mp4","index":0,"position":30,"duration":600,"queue":[{"title":"a","src":"/v/a.mp4"}]%s}`, c.state, c.title, group))
		l := s.sees("cast", c.title, func(l looked) bool { return l.text(c.title) })
		if slices.Contains(l.Buttons, resync) != c.has {
			t.Errorf("%s: a broadcast that's %s has these buttons: %q", c.title, c.state, l.Buttons)
		}
		if c.has {
			mark := len(s.calls())
			s.one("testPress", "cast", resync)
			for end := time.Now().Add(20 * time.Second); !slices.ContainsFunc(s.callsSince(mark), func(line string) bool { return strings.HasSuffix(line, "cast resync") }); time.Sleep(50 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatalf("it didn't ask for it: %q", s.callsSince(mark))
				}
			}
		}
	}
	s.quit()
}
