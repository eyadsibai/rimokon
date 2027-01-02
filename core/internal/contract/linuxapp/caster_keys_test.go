//go:build linux

package linuxapp

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	noLibraries = `"library list --json") echo '[]' ;;`
	aLibrary    = `"library list --json") echo '[{"name":"nas","kind":"jellyfin","url":"http://nas.invalid"}]' ;;
  "library recent --json --begun-first --library nas") while [ ! -e "$HOME/recent.json" ]; do sleep 0.05; done; cat "$HOME/recent.json" ;;`
)

// recent is what was being watched in the library, and then what was added last.
func (s *person) recent(films string) {
	s.t.Helper()
	s.write("new", "["+films+"]", 0600)
	if err := os.Rename(filepath.Join(s.home, "new"), filepath.Join(s.home, "recent.json")); err != nil { // whole at once
		s.t.Fatal(err)
	}
}

func film(id, title string) string {
	return fmt.Sprintf(`{"type":"movie","id":%q,"src":"library:nas/%s","title":%q,"year":2016,"position":65,"duration":3600}`, id, id, title)
}

// plays sees that this command was given this, and ends it.
func (s *person) plays(what, command, given string) {
	s.t.Helper()
	j := s.job()
	if j.command != command || j.given != given+"\n" {
		s.t.Errorf("%s ran %q with %q, want %q with %q", what, j.command, j.given, command, given)
	}
	j.ends(0, "")
}

// hinted is the keys that the line at the caster's top names, like "/ search · ↑↓ ⏎ play · n/p next/prev".
func hinted(line string) []string {
	var keys []string
	for _, word := range strings.Fields(line) {
		switch {
		case word == "space" || word == "مسافة":
			keys = append(keys, "Space")
		case word != "·" && strings.Trim(word, "←↑→↓⏎") == "":
			keys = append(keys, strings.Split(word, "")...)
		case len(word) == 1:
			keys = append(keys, word)
		case len(word) == 3 && word[1] == '/':
			keys = append(keys, word[:1], word[2:])
		}
	}
	return keys
}

// What the caster says of its keys, in the line at its top and in the words that come up over its
// controls, is what they do, once its box is left: in the box they are a search.
func TestTheCastersKeysDoWhatItSaysOfThem(t *testing.T) {
	t.Parallel()
	const begun, fresh = "/videos/Arrival.mkv", "/videos/Ferry.mkv"
	for _, c := range []struct {
		name, lang string
		library    bool
	}{{"with a library", "en", true}, {"with a library, in Arabic", "ar", true}, {"without one", "en", false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			words := appWords(t, c.lang)
			word := func(id string) string { return words[id].(string) }
			s := newPerson(t, fakeStatus)
			s.withJobs(true)
			s.castIs(`{"path":"/videos/Holiday.mkv",`, `{"path":"`+begun+`","name":"Arrival.mkv","folder":"Videos","size":1048576,"position":65},`+
				`{"path":"`+fresh+`","name":"Ferry.mkv","folder":"Videos","size":1048576},{"path":"/videos/Holiday.mkv",`)
			hint := "cast.keysHint"
			if c.library {
				hint = "cast.keysHintLibrary"
				s.rimokonIs(noLibraries, aLibrary)
				s.recent(film("night", "Night train"))
			}
			s.at = "cast"
			s.opens("LANGUAGE=" + c.lang)
			s.says("cast", `{"state":"playing","title":"Two","queue":[{"title":"One"},{"title":"Two"},{"title":"Three"}],"index":1,"position":30,"duration":100}`)
			s.sees("cast", "what plays, and the keys", func(l looked) bool { return l.text("Three") && l.text("Arrival") && l.text(word(hint)) })

			// Out of the box the first video has the cursor, and its buttons
			s.types("↓")
			tips := s.tips()
			keys := []struct{ on, tip, runs, given string }{
				{"⏎", "cast.tip.resumeAt", "cast play --stdin", begun},
				{"0", "cast.tip.playFromStart", "cast play --from-start --stdin", begun},
				{"a", "cast.tip.addToQueue", "cast add --stdin", begun},
				{"f", "cast.tip.playFolder", "cast play --folder --stdin", begun},
				{"Space", "cast.tip.pause", "cast toggle", ""},
				{"←", "cast.tip.back10", "cast seek -10", ""},
				{"→", "cast.tip.forward10", "cast seek +10", ""},
				{"n", "cast.tip.next", "cast next", ""},
				{"p", "cast.tip.previous", "cast prev", ""},
				{"s", "cast.tip.stop", "cast stop", ""},
			}
			works := []string{"/", "↑", "↓"}
			for _, k := range keys {
				works = append(works, k.on)
				on := naming(k.on, tips)
				if says := strings.Replace(word(k.tip), "%1", "1:05", 1); len(on) != 1 || on[0].Words != says {
					t.Errorf("%d controls name the key %s, want %q: %v", len(on), k.on, says, on)
					continue
				}
				for _, how := range []string{k.on, "a click on " + on[0].Words} {
					if how == k.on {
						s.types(k.on)
					} else {
						s.clicks(on[0])
					}
					if k.given != "" {
						s.plays(how, k.runs, k.given)
					} else {
						s.does(how, deed{runs: regexp.QuoteMeta(k.runs)})
					}
				}
			}
			other := func(l looked) bool { return l.text("Night train") && !l.text("Arrival") }
			if on := naming("l", tips); c.library && len(on) != 2 || !c.library && len(on) != 0 {
				t.Errorf("%d controls name the key l: %v", len(on), on)
			}
			s.types("l")
			if c.library {
				works = append(works, "l")
				s.sees("cast", "the library's films", other)
				s.types("⏎")
				s.plays("⏎ on a film of the library", "cast play --stdin", "library:nas/night")
				s.types("l")
			}
			s.does("l", deed{shows: func(l looked) bool { return l.text("Arrival") && !l.text("Night train") }})
			for _, key := range hinted(word(hint)) {
				if !slices.Contains(works, key) {
					t.Errorf("the line of keys names %s, which isn't one", key)
				}
			}

			// The arrows, and j and k, go through the videos, and from the first one back into the box
			s.types("↓ ⏎")
			s.plays("⏎ on the second video", "cast play --stdin", fresh)
			s.types("0") // it wasn't begun
			s.does("0 on it", deed{})
			s.types("k ⏎")
			s.plays("⏎ after k", "cast play --stdin", begun)
			s.types("j ⏎")
			s.plays("⏎ after j", "cast play --stdin", fresh)
			s.types("↑")
			s.does("↑ to the first", deed{shows: func(l looked) bool { return !l.Typing }})
			s.types("↑")
			s.does("↑ from the first", deed{shows: func(l looked) bool { return l.Typing }})

			// There the letters are a search, whose first find Enter plays
			s.types("f e r")
			s.does("a search", deed{shows: func(l looked) bool { return l.text("Ferry") && !l.text("Arrival") }})
			s.types("⏎")
			s.plays("⏎ in the box", "cast play --stdin", fresh)

			// Esc ends one thing at a time: the search, the box, the window
			s.types("Esc")
			if s.does("Esc", deed{shows: func(l looked) bool { return l.text("Arrival") && l.Typing }}); s.box() != "" {
				t.Errorf("Esc leaves %q in the box", s.box())
			}
			s.types("Esc Space")
			s.does("a space after Esc", deed{runs: "cast toggle"})
			s.types("/")
			s.does("/", deed{shows: func(l looked) bool { return l.Typing }})
			s.types("Esc")
			s.closes("testType", "cast", "Esc")
		})
	}
}

// A library answers after a while. Until then the list isn't what was asked for, and no key plays what's in it.
func TestNothingPlaysFromAListThatsOld(t *testing.T) {
	t.Parallel()
	en := appWords(t, "en")
	s := newPerson(t, fakeStatus)
	s.withJobs(true)
	s.rimokonIs(noLibraries, strings.Replace(aLibrary, `"}]' ;;`, `"},{"name":"attic","kind":"plex","url":"http://attic.invalid"}]' ;;
  "library recent --json --begun-first --library attic") exec sleep 60 ;;`, 1))
	s.rimokonIs("tv=default\n", "case \"$*\" in log*) cat >> \"$HOME/logged\"; exit 0 ;; esac\ntv=default\n")
	s.at = "cast"
	s.opens()
	search := func(keys, all string) *job {
		t.Helper()
		s.types(keys)
		j := s.job()
		if j.command != "library search --json --library nas --stdin" || j.given != all+"\n" {
			t.Errorf("the search ran %q with %q", j.command, j.given)
		}
		return j
	}
	nothing := func(when string) {
		t.Helper()
		s.types("⏎ a f 0")
		s.does("⏎ a f 0 "+when, deed{})
	}
	// Another library is asked what it has, and nothing of the list before is under its name
	asks := func(library, before string) {
		t.Helper()
		asking := strings.Replace(en["cast.library.searching"].(string), "%1", library, 1)
		s.types("↓ l")
		s.does("l", deed{runs: "library recent --json --begun-first --library " + library, shows: func(l looked) bool { return l.text(asking) && !l.text(before) }})
		nothing("before the answer of " + library)
	}
	asks("nas", "Holiday")
	s.recent(film("arrival", "Arrival"))
	s.sees("cast", "the last one that was added", func(l looked) bool { return l.text("Arrival") })
	s.types("⏎")
	s.plays("⏎ on it", "cast play --stdin", "library:nas/arrival")

	j := search("/ b", "b")
	s.types("⏎")
	s.does("⏎ in the box, before the answer", deed{shows: func(l looked) bool { return l.text("Arrival") }})
	s.types("↓")
	nothing("on what was there before the search")
	j.says("[" + film("boats", "Boats") + "]")
	j.ends(0, "")
	s.sees("cast", "what it found", func(l looked) bool { return l.text("Boats") && !l.text("Arrival") })
	s.types("⏎")
	s.plays("⏎ on that", "cast play --stdin", "library:nas/boats")

	// A newer search takes the place of one that's still going
	search("/ o", "bo")
	j = search("x", "box")
	j.ends(1, "rimokon: nas doesn't answer")
	s.sees("cast", "why there's nothing", func(l looked) bool { return l.text("nas doesn't answer") && !l.text("Boats") })
	s.until("the failure in the log", func() bool {
		logged, _ := os.ReadFile(filepath.Join(s.home, "logged"))
		return string(logged) == "rimokon library search: exit 1: rimokon: nas doesn't answer\n"
	})
	s.types("↓")
	nothing("on nothing")
	s.types("/ Esc")
	s.sees("cast", "what was added last, again", func(l looked) bool { return l.text("Arrival") })
	s.types("⏎")
	s.plays("⏎ in the box", "cast play --stdin", "library:nas/arrival")
	asks("attic", "Arrival")
	s.quit()
}
