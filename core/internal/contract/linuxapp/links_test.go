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

// A link that's pasted into one of the boxes, of the remote or of the caster, plays. It isn't typed on the
// TV, nor searched for, and it's never on a command line, which every program here can read: it may
// carry a token.

const (
	aVideo    = "https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=90"
	aFilm     = "https://example.com/film.mp4?token=not-to-be-shown"
	aPlaylist = "https://www.youtube.com/playlist?list=PLnotToBeShown"
)

// onKind is fakeStatus with a TV of this kind, which can do what the program says of that kind.
func onKind(t *testing.T, kind string) string {
	t.Helper()
	for _, line := range strings.Split(strings.TrimSpace(readSource(t, "core", "internal", "cli", "testdata", "kinds", "abilities.jsonl")), "\n") {
		var says struct{ TV map[string]any }
		var status map[string]any
		if err := json.Unmarshal([]byte(line), &says); err != nil {
			t.Fatal(err)
		}
		if says.TV["backend"] != kind {
			continue
		}
		if err := json.Unmarshal([]byte(fakeStatus), &status); err != nil {
			t.Fatal(err)
		}
		for name, v := range says.TV {
			status["tv"].(map[string]any)[name] = v
		}
		status["tvs"].([]any)[0].(map[string]any)["kind"] = kind
		text, err := json.Marshal(status)
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	t.Fatalf("no kind %q", kind)
	return ""
}

// hints is what a box says of a link: the lines under it with a link's or YouTube's sign.
func (l looked) hints() []string {
	return slices.DeleteFunc(slices.Clone(l.Texts), func(text string) bool {
		return !strings.HasPrefix(text, "󰌹  ") && !strings.HasPrefix(text, "󰗃  ")
	})
}

// box is what stands in the window's box.
func (s *person) box() string {
	s.t.Helper()
	out, err := s.ipc("testBox", s.at)
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

// Every box tells the same links apart, by the program's own table, and says what each is.
func TestEveryBoxKnowsALink(t *testing.T) {
	t.Parallel()
	var cases []struct{ Link, Kind, Reason string }
	if err := json.Unmarshal([]byte(readSource(t, "tests", "link_cases.json")), &cases); err != nil || len(cases) == 0 {
		t.Fatalf("no links (%v)", err)
	}
	for _, box := range []struct {
		name, at, keys string // the window, and the keys that lead to the box
		web, video     string // the ids of what it says of a link, and of one to a video
		play, queue    string
		queuesVideos   bool
		lists          string // what it has under it for other words
	}{
		{"the remote", "remote", "/", "remote.link.other", "remote.link.youtube", "remote.link.play", "remote.link.queue", false, ""},
		{"its Cast tab", "remote", "Tab /", "remote.link.other", "remote.link.youtube", "remote.link.play", "remote.link.queue", false, "Holiday.mkv"},
		{"the caster", "cast", "", "cast.link.hint", "cast.link.youtubeHint", "cast.play", "cast.addToQueue", true, "Holiday"},
	} {
		for _, lang := range []string{"en", "ar"} {
			t.Run(box.name+" in "+lang, func(t *testing.T) {
				t.Parallel()
				words := appWords(t, lang)
				word := func(id string) string {
					text, _ := words[id].(string)
					if text == "" {
						t.Fatalf("no words for %s", id)
					}
					return text
				}
				s := newPerson(t, fakeStatus)
				s.at = box.at
				s.opens("LANGUAGE=" + lang)
				if box.keys != "" {
					s.types(box.keys)
				}
				s.sees(s.at, "its box and its videos", func(l looked) bool { return l.Typing && (box.lists == "" || l.text(box.lists)) })
				var links []string
				for _, c := range cases {
					links = append(links, c.Link)
				}
				looks := s.looksWith(links)
				for i, c := range cases {
					var want []string
					plays, queues := true, true
					switch c.Kind {
					case "web":
						want = []string{"󰌹  " + word(box.web)}
					case "youtube":
						want, queues = []string{"󰗃  " + word(box.video)}, box.queuesVideos
					case "youtubeNoVideo":
						want, plays, queues = []string{"󰗃  " + word("remote.link.noVideo."+c.Reason)}, false, false
					case "":
						plays, queues = false, false
					default:
						t.Fatalf("a kind that isn't known here: %q", c.Kind)
					}
					l := looks[i]
					if got := l.hints(); !slices.Equal(got, want) {
						t.Errorf("of %q it says %q, want %q", c.Link, got, want)
					}
					if got := slices.Contains(l.Buttons, word(box.play)); got != plays {
						t.Errorf("for %q it has a button to play it: %t", c.Link, got)
					}
					if got := slices.Contains(l.Buttons, word(box.queue)); got != queues {
						t.Errorf("for %q it has a button to queue it: %t", c.Link, got)
					}
					if box.lists != "" && l.text(box.lists) != (c.Link == "") {
						t.Errorf("under %q it has the videos: %q", c.Link, l.Texts)
					}
				}
				s.quit()
			})
		}
	}
}

func TestAPastedLinkPlays(t *testing.T) {
	t.Parallel()
	en := appWords(t, "en")
	word := func(id string) string { return en[id].(string) }
	type step struct {
		link, press string // its button, or Enter
		runs        string // "" for nothing
	}
	for _, c := range []struct {
		name, kind, at, keys string
		steps                []step
	}{
		{"in the remote", "lg", "remote", "/", []step{
			{aVideo, "", "tv youtube --stdin"}, {aVideo, "remote.link.play", "tv youtube --stdin"},
			{aFilm, "", "cast play --stdin"}, {aFilm, "remote.link.play", "cast play --stdin"}, {aFilm, "remote.link.queue", "cast add --stdin"},
			{aPlaylist, "", ""}}},
		{"in its Cast tab", "lg", "remote", "Tab /", []step{
			{aVideo, "", "tv youtube --stdin"}, {aVideo, "remote.link.play", "tv youtube --stdin"},
			{aFilm, "", "cast play --stdin"}, {aFilm, "remote.link.play", "cast play --stdin"}, {aFilm, "remote.link.queue", "cast add --stdin"},
			{aPlaylist, "", ""}}},
		{"in the caster", "lg", "cast", "", []step{
			{aVideo, "", "tv youtube --stdin"}, {aVideo, "cast.play", "tv youtube --stdin"}, {aVideo, "cast.addToQueue", "cast add --stdin"},
			{aFilm, "", "cast play --stdin"}, {aFilm, "cast.play", "cast play --stdin"}, {aFilm, "cast.addToQueue", "cast add --stdin"},
			{aPlaylist, "", ""}}},
		// One with no YouTube app gets the video cast
		{"in the remote of a DLNA TV", "dlna", "remote", "/", []step{{aVideo, "", "cast play --stdin"}, {aVideo, "remote.link.queue", "cast add --stdin"}}},
		{"in the Cast tab of a DLNA TV", "dlna", "remote", "Tab /", []step{{aVideo, "", "cast play --stdin"}, {aVideo, "remote.link.queue", "cast add --stdin"}}},
		{"in the caster of a DLNA TV", "dlna", "cast", "", []step{{aVideo, "", "cast play --stdin"}, {aVideo, "cast.addToQueue", "cast add --stdin"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := newPerson(t, onKind(t, c.kind))
			s.withJobs(false)
			s.at = c.at
			s.opens()
			if c.keys != "" {
				s.types(c.keys)
			}
			s.sees(s.at, "its box", func(l looked) bool { return l.Typing })
			for _, step := range c.steps {
				how := "Enter"
				if step.press != "" {
					how = word(step.press)
				}
				what := fmt.Sprintf("%s with %s", how, step.link)
				if s.pastes(step.link); s.box() != step.link {
					t.Fatalf("the box has %q, not the link", s.box())
				}
				if step.press == "" {
					s.types("⏎")
				} else {
					s.one("testPress", s.at, how)
				}
				if step.runs == "" {
					why := "󰗃  " + word("remote.link.noVideo.playlist")
					s.sees(s.at, "why it doesn't play", func(l looked) bool { return l.text(why) })
				} else if j := s.job(); j.command != step.runs || j.given != step.link+"\n" {
					t.Errorf("%s ran %q with %q, want %q with the link", what, j.command, j.given, step.runs)
				} else if got := s.box(); got != "" {
					t.Errorf("%s: the box still has %q", what, got)
				}
				if c.keys == "/" && step.press == "" {
					s.told() // in the remote's own box Enter presses OK on the TV too, which isn't looked at here
				}
				s.does(what, deed{})
			}
			for _, secret := range []string{"dQw4w9WgXcQ", "not-to-be-shown", "PLnotToBeShown"} {
				if strings.Contains(s.calls(), secret) {
					t.Errorf("part of a link is on a command line, or in the log: %s", s.calls())
				}
			}
			s.quit()
		})
	}
}

// What was typed on the TV is taken back when a link takes its place.
func TestALinkIsNotLeftOnTheTV(t *testing.T) {
	t.Parallel()
	s := newPerson(t, fakeStatus)
	s.withJobs(false)
	s.opens()
	s.types("/ c a t")
	s.does("typing", deed{sends: "text c, text a, text t", shows: func(l looked) bool { return l.Typing }})
	s.pastes(aFilm)
	s.does("a link in its place", deed{sends: "del 3", shows: func(l looked) bool { return len(l.hints()) == 1 }})
	s.pastes("dogs")
	s.does("words in its place", deed{sends: "text dogs", shows: func(l looked) bool { return len(l.hints()) == 0 }})
	s.pastes(aVideo)
	s.does("a video in its place", deed{sends: "del 4", shows: func(l looked) bool { return len(l.hints()) == 1 }})
	s.one("testPress", "remote", appWords(t, "en")["remote.link.play"].(string))
	s.job()
	s.does("playing it", deed{})
	s.quit()
}

// A name with a line break in it would be two on the command's stdin: it isn't cast, and that's said.
func TestANameOfTwoLinesIsNotCast(t *testing.T) {
	t.Parallel()
	why := appWords(t, "en")["service.castLineBreak"].(string)
	for _, at := range []string{"remote", "cast"} {
		t.Run(at, func(t *testing.T) {
			t.Parallel()
			s := newPerson(t, fakeStatus)
			s.withJobs(false)
			s.at = at
			cast, err := os.ReadFile(filepath.Join(s.home, "bin/cast"))
			const one = `echo '[{"path":"/videos/Holiday.mkv","name":"Holiday.mkv",`
			if err != nil || strings.Count(string(cast), one) != 1 {
				t.Fatalf("the fixture's videos are others (%v)", err)
			}
			s.write("bin/cast", strings.Replace(string(cast), one, `printf '%s\n' '[{"path":"/videos/Two\nlines.mkv","name":"Two lines.mkv",`, 1), 0755)
			s.opens()
			if at == "remote" {
				s.types("Tab /")
			}
			s.sees(at, "its video", func(l looked) bool { return l.Typing && (l.text("Two lines") || l.text("Two lines.mkv")) })
			s.types("t w o ⏎")
			s.sees(at, "why it isn't cast", func(l looked) bool {
				return slices.ContainsFunc(l.Texts, func(text string) bool { return strings.Contains(text, why) })
			})
			s.does("Enter", deed{})
			s.quit()
		})
	}
}

// With no TV to play on, nothing is run.
func TestNothingIsCastWithoutATV(t *testing.T) {
	t.Parallel()
	s := newPerson(t, speakerStatus("kitchen", "", false, "kitchen"))
	s.withJobs(false)
	s.at = "cast"
	s.opens("BEAM_TV=")
	for _, link := range []string{aVideo, aFilm} {
		s.pastes(link)
		s.types("⏎")
		s.does("Enter with "+link, deed{})
	}
	s.pastes("holiday")
	s.sees("cast", "its video", func(l looked) bool { return l.text("Holiday") })
	s.types("⏎")
	s.does("Enter with a video", deed{})
	s.quit()
}
